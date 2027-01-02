package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// cleaned is the test world with a cleaner. text answers one value.
func cleaned(t *testing.T, name string) (c *cleaner, exec func(string), text func(string) string, log *safeBuffer) {
	d, admin := dbtest.Open(t, name)
	dbtest.Fill(t, admin)
	conn, log := dbtest.Connect(t, admin), &safeBuffer{}
	exec = func(sql string) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	text = func(sql string) (value string) {
		t.Helper()
		if err := conn.QueryRow(t.Context(), "select coalesce(("+sql+")::text, '')").Scan(&value); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return value
	}
	return &cleaner{database: d, contents: storage.NewFolder(t.TempDir()), log: slog.New(slog.NewJSONHandler(log, nil)), limit: time.Minute}, exec, text, log
}

// Each line of the plan's table: still there a day before its time, and gone a minute after it.
func TestEverythingIsKeptForItsTime(t *testing.T) {
	c, exec, text, _ := cleaned(t, "clean_times")
	const day = 24 * time.Hour
	from := time.Now().AddDate(0, 0, -400) // everything ends before today, so the rest of the test world stays out of it
	id := func(name string) string { return "'" + dbtest.ID(name) + "'" }
	owner, one := id("owner"), "'"+dbtest.One+"'"
	exec("update auth.instance_settings set security_log_days = 100")
	fill := strings.NewReplacer("$from", "'"+from.Format(time.RFC3339Nano)+"'::timestamptz", "$later", "now() + interval '9 years'", "$owner", owner, "$one", one, "$open", id("open"))
	session := func(values string) string {
		return "insert into auth.sessions (id, user_id, kind, token_hash, token_expires_at, expires_at, ended_at) values (" + values + ")"
	}
	for _, line := range []struct {
		what   string
		kept   time.Duration
		insert string
		left   string // counts what is left
	}{
		{"counter", day, "insert into auth.throttles (key, window_start, blocked_until) values ('here', $from - interval '1 hour', $from)", "auth.throttles where key = 'here'"},
		{"sign-in code", day, "insert into auth.auth_codes (code_hash, user_id, client_id, redirect_uri, code_challenge, through_sso, expires_at) values ('x', $owner, 'app', 'x', 'x', false, $from)", "auth.auth_codes"},
		{"stored answer", day, "insert into idempotency_keys (user_id, key, request_hash, created_at) values ($owner, 'old-12345678', 'x', $from)", "idempotency_keys where key = 'old-12345678'"},
		{"loose upload", day, "insert into files (workspace_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key, created_at) values ($one, $owner, 'c', 'text/plain', 1, sha256('c'), 'old upload', $from)", "files where storage_key = 'old upload' and deleted_at is null"},
		{"removed file", 7 * day, "insert into files (workspace_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key, created_at, deleted_at) values ($one, $owner, 'c', 'text/plain', 1, sha256('c'), 'removed', $from, $from)", "files where storage_key = 'removed'"},
		{"export", 0, "insert into exports (workspace_id, user_id, kind, state, expires_at) values ($one, $owner, 'audit', 'finished', $from)", "exports where kind = 'audit' and state = 'finished'"},
		{"used link", 7 * day, "insert into auth.email_tokens (user_id, purpose, used_at, expires_at) values ($owner, 'reset_password', $from, $later)", "auth.email_tokens where purpose = 'reset_password'"},
		{"link that ended", 7 * day, "insert into auth.email_tokens (user_id, purpose, expires_at) values ($owner, 'change_email', $from)", "auth.email_tokens where purpose = 'change_email'"},
		{"ended session", 30 * day, session(id("s1") + ", $owner, 'web', '1', $later, $later, $from"), "auth.sessions where token_hash = '1'"},
		{"session that ran out", 30 * day, session(id("s2") + ", $owner, 'app', '2', $later, $from, null"), "auth.sessions where token_hash = '2'"},
		{"unused session", 30 * day, session(id("s3") + ", $owner, 'web', '3', $from, $later, null"), "auth.sessions where token_hash = '3'"},
		{"webhook attempt", 30 * day, "insert into webhook_deliveries (workspace_id, webhook_id, event_seq, state, created_at) values ($one, " + id("hopen") + ", 9, 'sent', $from)", "webhook_deliveries where event_seq = 9"},
		{"task in the bin", 30 * day, "insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, deleted_at) values ($one, $open, 9, " + id("type one") + ", " + id("sopen") + ", 'x', 'V', $owner, $from)", "tasks where number = 9"},
		{"deleted project", 30 * day, "insert into projects (workspace_id, key, name, created_by, deleted_at) values ($one, 'OLD', 'Old', $owner, $from)", "projects where key = 'OLD'"},
		{"deleted workspace", 30 * day, "insert into workspaces (name, slug, deleted_at) values ('Old', 'old', $from)", "workspaces where slug = 'old'"},
		// The access token of an app ended long ago, but not its refresh token. That one and the device go along.
		{"unused app", 90 * day, session(id("s4")+", $owner, 'app', '4', $from, $later, null") + `;
			insert into auth.refresh_tokens (token_hash, session_id, expires_at) values ('4', ` + id("s4") + `, $from + interval '60 days');
			insert into auth.devices (user_id, session_id, platform, push_handle, read_key_hash) values ($owner, ` + id("s4") + `, 'ios', 'x', 'x')`,
			"(select id from auth.sessions where token_hash = '4' union all select session_id from auth.refresh_tokens union all select id from auth.devices) x having count(*) > 0"},
		{"invitation that ended", 90 * day, "insert into invitations (workspace_id, email, role, invited_by, expires_at) values ($one, 'a@x.test', 'member', $owner, $from)", "invitations where email = 'a@x.test'"},
		{"cancelled invitation", 90 * day, "insert into invitations (workspace_id, email, role, invited_by, expires_at, cancelled_at) values ($one, 'b@x.test', 'member', $owner, $later, $from)", "invitations where email = 'b@x.test'"},
		{"read notification", 90 * day, "insert into notifications (workspace_id, user_id, kind, dedupe_key, created_at, read_at) values ($one, $owner, 'assigned', 'read', $from - interval '1 day', $from)", "notifications where dedupe_key = 'read'"},
		{"security event", 100 * day, "insert into auth.security_events (kind, created_at) values ('old', $from)", "auth.security_events where kind = 'old'"},
		{"address in the audit log", 100 * day, "insert into events (workspace_id, seq, kind, audience, is_audit, via, ip, created_at) values ($one, 99, 'old', 'admins', true, 'web', '192.0.2.1', $from)", "events where kind = 'old' and ip is not null"},
		{"unread notification", from.AddDate(1, 0, 0).Sub(from), "insert into notifications (workspace_id, user_id, kind, dedupe_key, created_at) values ($one, $owner, 'assigned', 'unread', $from)", "notifications where dedupe_key = 'unread'"},
	} {
		exec(fill.Replace(line.insert))
		for _, moment := range []struct {
			after time.Duration
			gone  bool
		}{{line.kept - day, false}, {line.kept + time.Minute, true}} {
			if err := c.clean(t.Context(), from.Add(moment.after)); err != nil {
				t.Fatal(err)
			}
			if left := text("select count(*) from " + line.left); (left == "0" || left == "") != moment.gone {
				t.Errorf("%s: %s left after %v", line.what, left, moment.after)
			}
		}
	}
	exec(fill.Replace("insert into invitations (workspace_id, email, role, invited_by, expires_at, accepted_at) values ($one, 'c@x.test', 'member', $owner, $from, $from)"))
	// Without this entry the account would look like one that never had a password, and a provider could open it.
	exec(fill.Replace("insert into auth.security_events (kind, user_id, created_at) values ('password_stopped', $owner, $from), ('password_stopped', null, $from), ('password_stopped', " + id("guest") + ", $from), ('password_reset', " + id("guest") + ", $from + interval '1 hour'), ('password_stopped', " + id("other") + ", $from)"))
	exec("update auth.users set deleted_at = now() where id = " + id("other")) // nobody can take over an account that is gone
	if err := c.clean(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := text("select concat_ws(' ', (select count(*) from invitations where email = 'c@x.test'), (select count(*) from events where kind = 'old'), (select count(*) from files where storage_key = 'old upload'))"); got != "1 1 1" {
		t.Errorf("an accepted invitation, an audit entry and an upload that is only marked must stay: %s", got)
	}
	if got := text("select string_agg(kind || ' ' || (user_id = '" + dbtest.ID("owner") + "'), ', ') from auth.security_events where kind like 'password%'"); got != "password_stopped true" {
		t.Errorf("a password that is still stopped must stay so: %s", got)
	}
}

// More than one batch. A stop must not stay because the new password after it was deleted first.
func TestStoppedPasswordsAreForgotten(t *testing.T) {
	c, exec, text, _ := cleaned(t, "clean_stopped")
	exec("insert into auth.users (email, name) select 's' || n || '@x.test', 'stopped' from generate_series(1, 1500) n")
	exec(`insert into auth.security_events (kind, user_id, created_at) select kind, u.id, now() - case kind when 'password_stopped' then interval '401 days' else interval '400 days' end
		from auth.users u, unnest(array['password_reset', 'password_stopped']) with ordinality k(kind, n) where u.name = 'stopped' order by k.n`)
	if err := c.clean(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if left := text("select count(*) from auth.security_events where kind like 'password%'"); left != "0" {
		t.Errorf("%s are left", left)
	}
}

// Subtasks, more than one batch, a deleted project, and what stays of all of them.
func TestTasksArePurged(t *testing.T) {
	c, exec, text, _ := cleaned(t, "clean_tasks")
	topen, one := "'"+dbtest.ID("topen")+"'", "'"+dbtest.One+"'"
	exec(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, parent_id)
		select workspace_id, project_id, 100 + n, type_id, status_id, 'part', 'V', created_by, id from tasks, generate_series(1, 1500) n where id = ` + topen)
	exec("update tasks set deleted_at = now() where id = " + topen + " or parent_id = " + topen)
	key := text("select p.key || '-1' from projects p where id = '" + dbtest.ID("open") + "'")
	if err := c.clean(t.Context(), time.Now().AddDate(0, 0, 30).Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for sql, want := range map[string]string{
		"select count(*) from tasks where id = " + topen + " or parent_id = " + topen:                                                "0",
		"select count(*) from comments where task_id = " + topen:                                                                     "0",
		"select string_agg(concat_ws(' ', kind, audience, is_audit, via, actor_id, data), ',') from events where task_id = " + topen: `task.purged project t system {"key": "` + key + `"}`,
		"select concat_ws(' ', count(*), count(distinct seq), max(seq)) from events where kind = 'task.purged'":                      "1503 1503 1603", // with the two of the deleted project
		"select last_seq from workspace_counters where workspace_id = " + one:                                                        "1603",
		"select count(*) from projects where id = '" + dbtest.ID("dele") + "'":                                                       "0",
		"select count(*) from events where project_id = '" + dbtest.ID("dele") + "' and not is_audit":                                "0",
		"select string_agg(storage_key, ',' order by storage_key) from files where storage_key in ('fdele', 'fopen', 'fpriv')":       "fpriv",
		"select count(*) from projects where workspace_id = " + one:                                                                  "5",
		"select count(*) from tasks where workspace_id = " + one:                                                                     "9",
	} {
		if got := text(sql); got != want {
			t.Errorf("%s: got %s, want %s", sql, got, want)
		}
	}
}

func TestWorkspaceIsPurged(t *testing.T) {
	c, exec, text, _ := cleaned(t, "clean_workspace")
	one := "'" + dbtest.One + "'"
	exec("insert into auth.api_tokens (user_id, workspace_id, name, token_hash, scopes, expires_at) select user_id, workspace_id, 'x', (user_id::text || workspace_id)::bytea, '{read}', now() + interval '9 years' from workspace_members where role = 'owner'")
	exec("update events set ip = '192.0.2.1' where is_audit")
	count := func(which string) map[string]string {
		rows := map[string]string{}
		for _, table := range strings.Fields(text(`select string_agg(table_schema || '.' || table_name, ' ') from information_schema.columns join information_schema.tables using (table_schema, table_name)
			where column_name = 'workspace_id' and table_type = 'BASE TABLE' and table_schema in ('public', 'auth')`)) {
			rows[table] = text("select count(*) from " + table + " where workspace_id " + which + " " + one)
		}
		return rows
	}
	for table, n := range count("=") {
		if n == "0" {
			t.Errorf("%s has no row, so this test proves nothing about it", table)
		}
	}
	exec("update exports set expires_at = now() + interval '9 years' where workspace_id <> " + one)
	others := count("<>")
	exec("update workspaces set deleted_at = now() where id = " + one)
	for i, days := range []int{29, 30, 30} {
		working := c.contents
		if i == 1 { // the workspace waits for its files, and these wait for the storage
			c.contents = broken{working}
		}
		if err := c.clean(t.Context(), time.Now().AddDate(0, 0, days).Add(time.Minute)); (err != nil) != (i == 1) {
			t.Fatal(err)
		}
		c.contents = working
		left := text("select concat_ws(' ', count(*), (select count(*) > 0 from tasks where workspace_id = " + one + "), (select count(*) > 0 from files where workspace_id = " + one + ")) from workspaces where id = " + one)
		if want := []string{"1 t t", "1 f t", "0 f f"}[i]; left != want {
			t.Errorf("after %d days (%d): workspace, tasks, files: %s, want %s", days, i, left, want)
		}
	}
	for table, n := range count("=") {
		if n != "0" {
			t.Errorf("%s still has %s rows of the workspace", table, n)
		}
	}
	for table, n := range count("<>") {
		if n != others[table] && table != "public.webhook_deliveries" && table != "public.files" { // of these some are 30 days old too
			t.Errorf("%s has %s rows of the other workspaces, before it were %s", table, n, others[table])
		}
	}
}

// binned makes something look as if it had been deleted some days ago, which the triggers let nobody do.
func binned(table, id string, days int) string {
	return fmt.Sprintf("alter table %[1]s disable trigger user; update %[1]s set deleted_at = now() - interval '%[3]d days' where id = '%[2]s'; alter table %[1]s enable trigger user", table, id, days)
}

// slowly makes every delete in a table last.
func slowly(table, seconds string) string {
	return fmt.Sprintf(`create function public.slowly() returns trigger language plpgsql as $$ begin perform pg_sleep(%s); return null; end $$;
		grant execute on function public.slowly() to public;
		create trigger slowly before delete on %s for each statement execute function public.slowly()`, seconds, table)
}

// Two servers at three o'clock, or a start shortly before.
func TestTwoCleanersAtOnce(t *testing.T) {
	c, exec, text, log := cleaned(t, "clean_twice")
	exec(slowly("projects", "0.3"))
	for round := range 3 {
		exec(`insert into projects (workspace_id, key, name, created_by, deleted_at) select w.id, 'R' || n, 'Old', m.user_id, now() - interval '40 days'
			from workspaces w join workspace_members m on m.workspace_id = w.id and m.user_id in ('` + dbtest.ID("owner") + `', '` + dbtest.ID("other") + `') and m.role = 'owner', generate_series(1, 9) n`)
		exec(`insert into statuses (workspace_id, project_id, name, category, color, position) select workspace_id, id, 'x', 'todo', 'gray', 1 from projects where key ~ '^R[0-9]'`)
		exec(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by) select p.workspace_id, p.id, n, y.id, s.id, 'x', 'V', p.created_by
			from projects p join statuses s on s.project_id = p.id join task_types y on y.workspace_id = p.workspace_id and y.is_default, generate_series(1, 100) n where p.key ~ '^R[0-9]'`)
		var both sync.WaitGroup
		for i := range 2 {
			both.Go(func() {
				if err := c.clean(t.Context(), time.Now()); err != nil {
					t.Errorf("round %d, cleaner %d: %v", round, i, err)
				}
			})
		}
		both.Wait()
		if left := text("select count(*) from projects where key ~ '^R[0-9]'"); left != "0" {
			t.Errorf("round %d: %s projects left", round, left)
		}
	}
	if log.String() != "" {
		t.Error(log)
	}
}

// Somebody deletes or leaves a workspace while an old project in it is purged. Neither of the two fails.
func TestWorkspaceChangesDuringAPurge(t *testing.T) {
	owner := db.Who{User: uuid.MustParse(dbtest.ID("owner")), Workspace: uuid.MustParse(dbtest.One)}
	by := workspaces.Actor{User: owner.User, Origin: feed.Origin{Workspace: owner.Workspace, Via: "web"}}
	for name, do := range map[string]func(context.Context, *db.Tx) error{
		"delete": func(ctx context.Context, tx *db.Tx) error { return workspaces.Delete(ctx, tx, by, "One") },
		"leave":  func(ctx context.Context, tx *db.Tx) error { return workspaces.Leave(ctx, tx, by) },
	} {
		t.Run(name, func(t *testing.T) {
			c, exec, text, _ := cleaned(t, "clean_during_"+name)
			exec(binned("projects", dbtest.ID("dele"), 31))
			exec(slowly("tasks", "2"))
			done := make(chan error, 1)
			go func() { done <- c.clean(t.Context(), time.Now()) }()
			for end := time.Now().Add(20 * time.Second); text("select count(*) from pg_stat_activity where datname = current_database() and wait_event = 'PgSleep'") == "0"; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("the purge never came to the tasks")
				}
			}
			if err := c.database.Change(t.Context(), owner, func(tx *db.Tx) error { return do(t.Context(), tx) }); err != nil {
				t.Errorf("the owner: %v", err)
			}
			if err := <-done; err != nil {
				t.Errorf("the purge: %v", err)
			}
			if left := text("select count(*) from projects where id = '" + dbtest.ID("dele") + "'"); left != "0" {
				t.Error("the project is still there")
			}
		})
	}
}

// Somebody restores a project and a task in the last minute, and the purge comes before their commit.
func TestPurgeLeavesWhatIsBeingRestored(t *testing.T) {
	c, exec, text, log := cleaned(t, "clean_restoring")
	c.limit = 5 * time.Second
	project, task := dbtest.ID("dele"), dbtest.ID("topen")
	exec(binned("projects", project, 29))
	exec(binned("tasks", task, 29))
	count := "select concat_ws(' ', (select count(*) from tasks where project_id = '" + project + "'), (select count(*) from tasks where id = '" + task + "'))"
	before := text(count)
	exec("begin; update projects set deleted_at = null where id = '" + project + "'; update tasks set deleted_at = null where id = '" + task + "'")
	if err := c.clean(t.Context(), time.Now().AddDate(0, 0, 2)); err != nil {
		t.Error(err)
	}
	exec("commit")
	if after := text(count); after != before || log.String() != "" {
		t.Errorf("tasks before %s, after %s %s", before, after, log)
	}

	exec(binned("workspaces", dbtest.One, 29))
	count = "select concat_ws(' ', (select count(*) from projects where workspace_id = '" + dbtest.One + "'), (select count(*) from tasks where workspace_id = '" + dbtest.One + "'))"
	before = text(count)
	exec("begin; update workspaces set deleted_at = null where id = '" + dbtest.One + "'")
	if err := c.clean(t.Context(), time.Now().AddDate(0, 0, 2)); err != nil {
		t.Error(err)
	}
	exec("commit")
	if after := text(count); after != before {
		t.Errorf("projects and tasks of the workspace before %s, after %s", before, after)
	}
}

func TestLimitsOfCleaning(t *testing.T) {
	c, exec, text, log := cleaned(t, "clean_limits")
	exec("insert into auth.throttles (key, window_start) select n::text, now() - interval '2 days' from generate_series(1, 2500) n")
	exec("insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at) select id, 'web', 'x', now(), now() - interval '31 days' from auth.users limit 1")
	c.limit = 0
	if err := c.clean(t.Context(), time.Now()); err != nil || !strings.Contains(log.String(), "the next night goes on") {
		t.Errorf("without time: %v %s", err, log)
	}
	if left := text("select count(*) from auth.throttles"); left != "2500" {
		t.Errorf("without time %s of 2500 are left", left)
	}
	c.limit = time.Minute
	exec("revoke delete on auth.sessions from taskpro_worker")
	if err := c.clean(t.Context(), time.Now()); err == nil || err.Error() != "sessions: the database refused, code 42501" {
		t.Errorf("without a right: %v", err)
	}
	if left := text("select count(*) from auth.throttles"); left != "0" {
		t.Errorf("one line failed, and of the others %s rows are left", left)
	}
}

func TestEveryNight(t *testing.T) {
	for now, want := range map[string]string{"2027-03-01 02:59:59": "2027-03-01 03:00:00", "2027-03-01 03:00:00": "2027-03-02 03:00:00", "2027-12-31 12:00:00": "2028-01-01 03:00:00"} {
		at, err := time.ParseInLocation(time.DateTime, now, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		if got := (nightly{}).Next(at.UTC()).Format(time.DateTime); got != want {
			t.Errorf("after %s comes %s, want %s", now, got, want)
		}
	}
	w := newWorld(t, "clean_night")
	w.exec("insert into auth.throttles (key, window_start) values ('old', now() - interval '2 days')")
	w.start(nil)
	w.until("the job at the start", func() bool {
		return w.text("select coalesce(string_agg(concat_ws(' ', queue, max_attempts, state), ','), '') from river.river_job where kind = 'clean_up'") == "default 3 completed"
	})
	if left := w.text("select count(*)::text from auth.throttles"); left != "0" {
		t.Errorf("%s left", left)
	}
	if n := fmt.Sprint((&cleaner{limit: cleanTime}).Timeout(nil)); n != "1h1m0s" {
		t.Errorf("River ends the job after %s", n)
	}
}

// Contents and rows together: what nobody knows any more goes from the storage, and nothing else does.
func TestContentsAreForgotten(t *testing.T) {
	folder := t.TempDir()
	c, exec, text, _ := cleaned(t, "clean_contents")
	c.contents = storage.NewFolder(folder)
	now := time.Now()
	put := func(key string, age time.Duration) {
		t.Helper()
		if err := files.Store(t.Context(), c.contents, key, []byte(key)); err != nil {
			t.Fatal(err)
		}
		path, err := storage.Place(key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(folder, path), now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	const day = 24 * time.Hour
	for _, key := range []string{"fopen", "fpriv", "avatar of owner"} {
		put(key, 100*day)
		put(files.ThumbnailKey(key), 100*day)
	}
	put("nobody's", 8*day)
	put(files.ThumbnailKey("nobody's"), 8*day)
	put("nobody's yet", 6*time.Hour)
	exec("update files set deleted_at = now() where storage_key = 'fpriv'")
	exec("update auth.users set avatar_key = 'avatar of owner', avatar_sha256 = sha256('x') where id = '" + dbtest.ID("owner") + "'")
	left := func() string {
		var keys []string
		if err := c.contents.List(t.Context(), func(i storage.Info) error { keys = append(keys, i.Key); return nil }); err != nil {
			t.Fatal(err)
		}
		slices.Sort(keys)
		return strings.Join(keys, ",")
	}
	if err := c.clean(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if got := left(); got != "avatar of owner,avatar of owner-preview,fopen,fopen-preview,fpriv,fpriv-preview,nobody's,nobody's yet,nobody's-preview" {
		t.Errorf("after the first night: %s", got)
	}
	if err := c.clean(t.Context(), now.Add(7*day+time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := left(); got != "avatar of owner,avatar of owner-preview,fopen,fopen-preview,nobody's yet" {
		t.Errorf("a week later: %s", got)
	}
	// Seven days count from when nobody has a content any more, however old it is. Until then a backup may name it.
	exec("update auth.users set avatar_key = null, avatar_sha256 = null where id = '" + dbtest.ID("owner") + "'")
	for _, night := range []struct {
		after time.Duration
		want  string
	}{{8 * day, "avatar of owner,avatar of owner-preview,fopen,fopen-preview,nobody's yet"}, {15*day + time.Minute, "fopen,fopen-preview"}} {
		if err := c.clean(t.Context(), now.Add(night.after)); err != nil {
			t.Fatal(err)
		}
		if got := left(); got != night.want {
			t.Errorf("%v later: %s", night.after, got)
		}
	}
	if got := text("select count(*) from files where storage_key = 'fpriv'"); got != "0" {
		t.Error("the row of the removed file is still there")
	}
	// If the storage does not answer, the row stays, so that the next night can try again.
	exec("update files set deleted_at = now() where storage_key = 'fopen'")
	c.contents = broken{c.contents}
	if err := c.clean(t.Context(), now.Add(7*day+time.Minute)); err == nil || !strings.Contains(err.Error(), "removed files") {
		t.Errorf("a storage that is out of order: %v", err)
	}
	if got := text("select count(*) from files where storage_key = 'fopen'"); got != "1" {
		t.Error("the row went although its content is still there")
	}
}

type broken struct{ storage.Store }

func (broken) Delete(context.Context, string) error { return errors.New("out of order") }
