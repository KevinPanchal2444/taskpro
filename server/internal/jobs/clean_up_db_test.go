package jobs

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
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
	return &cleaner{database: d, log: slog.New(slog.NewJSONHandler(log, nil)), limit: time.Minute}, exec, text, log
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
		{"loose upload", day, "insert into files (workspace_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key, created_at) values ($one, $owner, 'c', 'text/plain', 1, sha256('c'), 'old', $from)", "files where storage_key = 'old' and deleted_at is null"},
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
	if err := c.clean(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := text("select concat_ws(' ', (select count(*) from invitations where email = 'c@x.test'), (select count(*) from events where kind = 'old'), (select count(*) from files where storage_key = 'old'))"); got != "1 1 1" {
		t.Errorf("an accepted invitation, an audit entry and an upload that is only marked must stay: %s", got)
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
		"select count(*) from tasks where id = " + topen + " or parent_id = " + topen:                                                                                     "0",
		"select count(*) from comments where task_id = " + topen:                                                                                                          "0",
		"select string_agg(concat_ws(' ', kind, audience, is_audit, via, actor_id, data), ',') from events where task_id = " + topen:                                      `task.purged project t system {"key": "` + key + `"}`,
		"select concat_ws(' ', count(*), count(distinct seq), max(seq)) from events where kind = 'task.purged'":                                                           "1503 1503 1603", // with the two of the deleted project
		"select last_seq from workspace_counters where workspace_id = " + one:                                                                                             "1603",
		"select count(*) from projects where id = '" + dbtest.ID("dele") + "'":                                                                                            "0",
		"select count(*) from events where project_id = '" + dbtest.ID("dele") + "' and not is_audit":                                                                     "0",
		"select string_agg(concat_ws(' ', storage_key, project_id, task_id), ',' order by storage_key) from files where deleted_at is not null and storage_key like 'f%'": "fdele,fopen",
		"select count(*) from projects where workspace_id = " + one:                                                                                                       "5",
		"select count(*) from tasks where workspace_id = " + one:                                                                                                          "9",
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
	others := count("<>")
	exec("update workspaces set deleted_at = now() where id = " + one)
	for i, days := range []int{29, 30, 30} {
		if err := c.clean(t.Context(), time.Now().AddDate(0, 0, days).Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		left := text("select concat_ws(' ', count(*), (select count(*) > 0 from tasks where workspace_id = " + one + "), (select count(*) > 0 from files where workspace_id = " + one + ")) from workspaces where id = " + one)
		if want := []string{"1 t t", "1 f t", "0 f f"}[i]; left != want {
			t.Errorf("after %d days (%d): workspace, tasks, files: %s, want %s", days, i, left, want)
		}
		if i == 1 { // files leave the disk and then the table; this part of the job comes with the uploads
			exec("delete from files where workspace_id = " + one)
		}
	}
	for table, n := range count("=") {
		if n != "0" {
			t.Errorf("%s still has %s rows of the workspace", table, n)
		}
	}
	for table, n := range count("<>") {
		if n != others[table] && table != "public.webhook_deliveries" { // these are 30 days old too
			t.Errorf("%s has %s rows of the other workspaces, before it were %s", table, n, others[table])
		}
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
		return w.text("select coalesce(string_agg(concat_ws(' ', queue, max_attempts, state), ','), '') from river.river_job where kind = 'clean_up'") == "slow 3 completed"
	})
	if left := w.text("select count(*)::text from auth.throttles"); left != "0" {
		t.Errorf("%s left", left)
	}
	if n := fmt.Sprint((&cleaner{limit: cleanTime}).Timeout(nil)); n != "1h1m0s" {
		t.Errorf("River ends the job after %s", n)
	}
}
