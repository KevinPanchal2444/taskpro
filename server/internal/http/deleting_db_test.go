package http

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

const deleting = "/api/v1/me/delete"

// everywhere gives one row of each table as text, for all rows that fulfil the condition.
func everywhere(t *testing.T, conn *pgx.Conn, condition string, args ...any) map[string][]string {
	t.Helper()
	rows, err := conn.Query(t.Context(), `select format('%I.%I', n.nspname, c.relname) from pg_class c join pg_namespace n on n.oid = c.relnamespace
		where c.relkind in ('r', 'p') and n.nspname not in ('information_schema', 'pg_catalog', 'pg_toast')`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) < 40 {
		t.Fatal(tables, err)
	}
	found := map[string][]string{}
	for _, table := range tables {
		rows, err := conn.Query(t.Context(), "select x::text from "+table+" x where "+condition, args...)
		if err != nil {
			t.Fatal(err)
		}
		if found[table], err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			t.Fatal(err)
		}
		if len(found[table]) == 0 {
			delete(found, table)
		}
	}
	return found
}

// quark gives "member" a name and an address that appear nowhere else, and something in every table that can hold a person.
func quark(t *testing.T, exec func(string, ...any)) {
	t.Helper()
	exec(`update auth.users set name = 'Zyx Quark', email = 'quark@zyx.test', locale = 'de', timezone = 'Europe/Berlin', avatar_key = 'quark face', avatar_sha256 = sha256('x') where id = t.id('member')`)
	for _, sql := range []string{
		"insert into auth.totp (user_id, secret_sealed, activated_at) values (t.id('member'), 'x', now())",
		"insert into auth.recovery_codes (user_id, code_hash) values (t.id('member'), 'x')",
		"insert into auth.identity_providers (id, name, issuer, client_id, client_secret_sealed) values (t.id('provider'), 'P', 'https://p.test', 'x', 'x')",
		"insert into auth.user_identities (provider_id, subject, user_id) values (t.id('provider'), 'quark@zyx.test', t.id('member'))",
		"insert into auth.api_tokens (user_id, workspace_id, name, token_hash, scopes, expires_at) values (t.id('member'), t.id('one'), 'Of Quark', 'x', '{read}', now() + interval '1 day')",
		"insert into auth.auth_codes (code_hash, user_id, client_id, redirect_uri, code_challenge, device_name, through_sso, expires_at) values ('x', t.id('member'), 'x', 'x', 'x', 'Phone of Quark', false, now() + interval '1 minute')",
		"insert into auth.sessions (id, user_id, kind, token_hash, token_expires_at, expires_at, device_name) values (t.id('phone'), t.id('member'), 'app', 'x', now() + interval '1 day', now() + interval '1 day', 'Phone of Quark')",
		"insert into auth.refresh_tokens (token_hash, session_id, expires_at) values ('x', t.id('phone'), now() + interval '1 day')",
		"insert into auth.devices (user_id, session_id, platform, push_handle, read_key_hash) values (t.id('member'), t.id('phone'), 'ios', 'x', 'x')",
		"insert into auth.email_tokens (user_id, purpose, new_email, expires_at) values (t.id('member'), 'change_email', 'new-quark@zyx.test', now() + interval '1 day')",
		"insert into invitations (workspace_id, email, role, invited_by, expires_at, accepted_at, accepted_by) values (t.id('one'), 'old-quark@zyx.test', 'member', t.id('owner'), now(), now(), t.id('member'))",
		"insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values (t.id('into two'), t.id('two'), 'quark@zyx.test', 'member', t.id('other'), now() + interval '1 day')",
		"insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values (t.id('from quark'), t.id('one'), 'friend@x.test', 'member', t.id('member'), now() + interval '1 day')",
		"insert into notifications (workspace_id, user_id, kind, project_id, task_id, dedupe_key) values (t.id('one'), t.id('member'), 'assigned', t.id('open'), t.id('topen'), 'quark')",
		"insert into notification_settings (workspace_id, user_id, settings) values (t.id('one'), t.id('member'), '{}') on conflict do nothing",
		"insert into task_watchers (workspace_id, project_id, task_id, user_id) values (t.id('one'), t.id('open'), t.id('topen'), t.id('member')) on conflict do nothing",
		"insert into idempotency_keys (user_id, key, request_hash, response_body) values (t.id('member'), 'of quark', 'x', '{\"name\":\"Quark\"}')",
		"insert into views (workspace_id, owner_id, name, layout, query) values (t.id('one'), t.id('member'), 'Only for Quark', 'list', '{}')",
		"insert into views (workspace_id, owner_id, name, layout, query, shared) values (t.id('one'), t.id('member'), 'For all', 'list', '{}', true)",
		`insert into imports (workspace_id, source, credentials_sealed, created_by, mapping) values (t.id('one'), 'jira', 'x', t.id('member'), jsonb_build_object('people', jsonb_build_array(
			jsonb_build_object('from', 'quark@zyx.test', 'name', 'Zyx Quark', 'user_id', t.id('member')), jsonb_build_object('from', 'ann', 'user_id', t.id('owner')), jsonb_build_object('from', 'bob', 'user_id', null))))`,
		"insert into exports (workspace_id, user_id, kind, state, storage_key) values (t.id('one'), t.id('member'), 'workspace', 'finished', 'copied')",
		"insert into exports (user_id, kind) values (t.id('member'), 'personal')",
		"insert into comments (id, workspace_id, project_id, task_id, author_id, body) values (t.id('said'), t.id('one'), t.id('open'), t.id('topen'), t.id('member'), 'I said so')",
		"update tasks set assignee_id = t.id('member') where id = t.id('topen')",
	} {
		exec(sql)
	}
}

// What stays of somebody is their id in the work of others, and what others typed.
func TestNothingStaysOfAPerson(t *testing.T) {
	for _, by := range []string{"themselves", "an administrator"} {
		t.Run(by, func(t *testing.T) {
			name := map[bool]string{true: "http_deleted_self", false: "http_deleted_admin"}[by == "themselves"]
			ann, as, exec := administrators(t, name)
			conn := dbtest.Look(t, name)
			exec("insert into comments (workspace_id, project_id, task_id, author_id, body) values (t.id('one'), t.id('open'), t.id('topen'), t.id('owner'), 'Ask Quark')")
			member := as("member")
			quark(t, exec)
			before := everywhere(t, conn, "x::text ilike '%quark%'")
			if len(before) < 11 {
				t.Fatalf("the test looks in too few tables: %v", slices.Collect(maps.Keys(before)))
			}
			if by == "themselves" {
				if a := member.want("POST", deleting, `{"workspaces":[]}`, 204, ""); !strings.Contains(a.Header().Get("Set-Cookie"), "__Host-taskpro=; Path=/; Max-Age=0") {
					t.Errorf("the cookie stays: %s", a.Header())
				}
			} else {
				ann.want("DELETE", accountOf("member"), "", 204, "")
				ann.want("DELETE", accountOf("member"), "", 404, "not_found")
			}
			member.want("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
			left := everywhere(t, conn, "x::text ilike '%quark%'")
			if len(left) != 1 || len(left["public.comments"]) != 1 {
				t.Errorf("the name or the address stays in %v", left)
			}
			ids := everywhere(t, conn, "x::text like '%' || $1::uuid || '%'", dbtest.ID("member"))
			allowed := []string{"auth.security_events", "auth.users", "public.comments", "public.events", "public.exports", "public.imports", "public.invitations", "public.tasks", "public.views", "public.workspace_members", "river.river_job"}
			for table := range ids {
				if !slices.Contains(allowed, table) {
					t.Errorf("%s still has %v", table, ids[table])
				}
			}
			row := value[string](t, conn, `select concat_ws(' ', name, email, locale, timezone, coalesce(password_hash, avatar_key, avatar_sha256::text, '-'), is_instance_admin, deactivated_at is null, deleted_at is null) from auth.users where id = $1`, dbtest.ID("member"))
			if want := "Deleted person " + dbtest.ID("member") + "@deleted.invalid en UTC - f f f"; row != want {
				t.Errorf("%s, want %s", row, want)
			}
			if got := value[string](t, conn, `select concat_ws(' ', (select (credentials_sealed is null) || (select string_agg(p->>'from', ',') from jsonb_array_elements(mapping->'people') p) from imports where created_by = $1), (select string_agg(name, ',') from views where owner_id = $1 and name like '%r%l%'),
				(select string_agg(state || (expires_at <= now()), ',') from exports where user_id = $1))`, dbtest.ID("member")); got != "trueann,bob For all finishedtrue" {
				t.Errorf("the secret and the people of an import, a shared filter and a finished export: %s", got)
			}

			// The work of others goes on.
			owner := as("owner")
			owner.want("GET", inside+dbtest.One+"/tasks/"+dbtest.ID("topen"), "", 200, dbtest.ID("member"))
			owner.want("GET", inside+dbtest.One+"/people", "", 200, `"name":"Deleted person"`)
			owner.want("GET", inside+dbtest.One+"/members", "", 200, "")
			log := owner.audit(dbtest.One, "person="+dbtest.ID("member"))
			kinds := map[string]string{}
			for _, e := range log.Items {
				kinds[e.Kind] = string(e.Data)
			}
			if got := kinds["member.removed"]; got != fmt.Sprintf(`{"left": %t}`, by == "themselves") && got != fmt.Sprintf(`{"left":%t}`, by == "themselves") {
				t.Errorf("the audit log: %v", kinds)
			}
			for workspace, kind := range map[string]string{dbtest.One: "token.revoked", dbtest.Two: "invitation.cancelled"} {
				if n := value[int](t, conn, "select count(*) from events where workspace_id = $1 and kind = $2 and created_at > now() - interval '1 minute'", workspace, kind); n != 1 {
					t.Errorf("%d events %s", n, kind)
				}
			}
			ann.want("GET", administration+"/security-events?person="+dbtest.ID("member"), "", 200, `"kind":"account_deleted"`)
			if all := getting[accountsPage](ann, administration+"/people?q=deleted"); len(all.Items) != 0 {
				t.Errorf("the list of the accounts still has %+v", all.Items)
			}

			// Whoever comes back is somebody new.
			exec("insert into auth.users (email, name) values ('quark@zyx.test', 'Zyx Quark')")
		})
	}
}

func TestWhatHasToBeSettledBeforeDeleting(t *testing.T) {
	ann, as, exec := administrators(t, "http_deleting_first")
	type stands struct {
		OnlyOwnerOf []ownedItem `json:"only_owner_of"`
		LastAdmin   bool        `json:"is_last_admin"`
	}
	other := as("other")
	// "other" is the only owner of Two and Three, where others are too, and of one that is deleted.
	alone := dbtest.ID("alone")
	exec("insert into workspaces (id, name, slug) values (t.id('alone'), 'Alone', 'alone'), (t.id('binned'), 'Binned', 'binned')")
	exec("insert into workspace_counters (workspace_id) values (t.id('alone')), (t.id('binned'))")
	exec("insert into workspace_members (workspace_id, user_id, role) values (t.id('alone'), t.id('other'), 'owner'), (t.id('binned'), t.id('other'), 'owner')")
	exec("update workspaces set deleted_at = now() where id = t.id('binned')")
	if s := getting[stands](other, deleting); len(s.OnlyOwnerOf) != 3 || s.LastAdmin || s.OnlyOwnerOf[slices.IndexFunc(s.OnlyOwnerOf, func(o ownedItem) bool { return o.Name == "Two" })].Alone {
		t.Errorf("%+v", s)
	}
	other.want("POST", deleting, `{"workspaces":["`+alone+`","`+dbtest.Two+`","`+dbtest.Three+`"]}`, 409, `"last_owner"`)
	ann.want("DELETE", accountOf("other")+"?workspaces="+alone+","+dbtest.Two, "", 409, `"last_owner"`)
	ann.want("DELETE", accountOf("other")+"?workspaces=x", "", 422, `"workspaces"`)
	ann.want("DELETE", accountOf("both"), "", 422, `"self"`)

	// Ann takes over both. Somebody who is deactivated is still somebody, who could come back.
	exec("update workspace_members set role = 'owner' where user_id = t.id('both')")
	exec("insert into workspace_members (workspace_id, user_id, role) values (t.id('alone'), t.id('guest'), 'member')")
	exec("update auth.users set deactivated_at = now() where id = t.id('guest')")
	other.want("POST", deleting, `{"workspaces":["`+alone+`"]}`, 409, `"last_owner"`)
	exec("update workspace_members set removed_at = now() where workspace_id = t.id('alone') and user_id = t.id('guest')")
	other.want("POST", deleting, `{"workspaces":[]}`, 422, `"field":"workspaces","code":"required"`)
	other.want("POST", deleting, `{}`, 422, `"workspaces"`)
	exec("update auth.sessions set confirmed_at = now() - interval '11 minutes' where user_id = t.id('other')")
	other.want("POST", deleting, `{"workspaces":["`+alone+`"]}`, 403, `"confirmation_required"`)
	exec("update auth.sessions set confirmed_at = now() where user_id = t.id('other')")
	if !has[bool](ann, "select deleted_at is null from auth.users where id = $1", dbtest.ID("other")) {
		t.Fatal("deleted although something was missing")
	}
	other.want("POST", deleting, `{"workspaces":["`+alone+`"]}`, 204, "")
	if got := has[string](ann, "select string_agg(w.name || ' ' || (w.deleted_at is not null) || ' ' || (m.removed_at is not null), ', ' order by w.name) from workspace_members m join workspaces w on w.id = m.workspace_id where m.user_id = $1", dbtest.ID("other")); got != "Alone true true, Binned true true, Three false true, Two false true" {
		t.Errorf("the workspaces: %s", got)
	}
	// Nobody could use it or delete it again.
	ann.want("POST", administration+"/workspaces/"+alone+"/restore", "", 422, `"field":"id","code":"nobody_left"`)
	ann.want("GET", administration+"/workspaces?q=alone", "", 200, `"restorable_until":null`)

	// Now Ann is the last administrator.
	exec("update auth.users set is_instance_admin = id = t.id('both')")
	exec("insert into workspace_members (workspace_id, user_id, role) values (t.id('two'), t.id('owner'), 'owner'), (t.id('three'), t.id('owner'), 'owner')")
	if s := getting[stands](ann, deleting); !s.LastAdmin {
		t.Errorf("%+v", s)
	}
	ann.want("POST", deleting, `{"workspaces":[]}`, 422, `"field":"is_instance_admin","code":"last"`)
}

// Two go at the same moment. An administrator and an owner must be left.
func TestTwoDeleteTheirAccounts(t *testing.T) {
	_, as, exec := administrators(t, "http_deleting_duel")
	refused := map[string]int{}
	for n := range 20 {
		for _, who := range []string{"first", "second"} {
			exec("insert into auth.users (id, email, name, is_instance_admin) values (t.id($1), $1 || '@x.test', $1, true)", fmt.Sprint(who, n))
			exec("insert into workspace_members (workspace_id, user_id, role) values (t.id('one'), t.id($1), 'owner')", fmt.Sprint(who, n))
		}
		first, second := as(fmt.Sprint("first", n)), as(fmt.Sprint("second", n))
		exec("update workspace_members set role = 'admin' where workspace_id = t.id('one') and role = 'owner' and user_id not in (t.id($1), t.id($2))", fmt.Sprint("first", n), fmt.Sprint("second", n))
		if n%2 == 0 { // either the last administrators or the last owners
			exec("update auth.users set is_instance_admin = id in (t.id($1), t.id($2))", fmt.Sprint("first", n), fmt.Sprint("second", n))
			exec("update workspace_members set role = 'owner' where workspace_id = t.id('one') and user_id = t.id('owner')")
		}
		var a, b string
		together(func() { a = first.send("POST", deleting, `{"workspaces":[]}`).Body.String() }, func() {
			if n%4 == 1 { // leaving, instead of deleting
				b = second.send("POST", inside+dbtest.One+"/leave", "").Body.String()
				return
			}
			b = second.send("POST", deleting, `{"workspaces":[]}`).Body.String()
		})
		if (a == "") == (b == "") {
			t.Fatalf("round %d: %q and %q", n, a, b)
		}
		for _, code := range []string{"last_owner", `"last"`} {
			if strings.Contains(a+b, code) {
				refused[code]++
			}
		}
		exec("update auth.users set is_instance_admin = true where id = t.id('both')")
	}
	if refused["last_owner"] != 10 || refused[`"last"`] != 10 {
		t.Error(refused)
	}
}

// The copy has everything that the guide promises. Each column of the tables is in it, or stands here with a reason.
func TestCopyOfOnesData(t *testing.T) {
	ann, as, exec := administrators(t, "http_copy")
	ann.s.Files = storage.NewFolder(t.TempDir())
	conn := dbtest.Look(t, "http_copy")
	member, other := as("member"), as("other")
	quark(t, exec)
	exec("delete from exports")
	exec(`insert into comments (workspace_id, project_id, task_id, author_id, body) select t.id('one'), t.id('open'), t.id('topen'), t.id('member'), 'Said ' || n || ' "<b>"' from generate_series(1, 450) n`)
	exec("insert into comments (workspace_id, project_id, task_id, author_id, external_author, body) values (t.id('one'), t.id('open'), t.id('topen'), t.id('member'), 'Zoë', 'By Zoë')")
	exec("insert into comments (workspace_id, project_id, task_id, author_id, body) values (t.id('one'), t.id('priv'), t.id('tpriv'), t.id('member'), 'In a project I cannot see any more')")
	exec("delete from project_members where project_id = t.id('priv') and user_id = t.id('member')")
	exec("delete from files")
	exec(`insert into files (id, workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key) values
		(t.id('mine'), t.id('one'), t.id('open'), t.id('topen'), t.id('member'), 'mine.txt', 'text/plain', 5, sha256('x'), 'mine'), (t.id('theirs'), t.id('one'), t.id('open'), t.id('topen'), t.id('owner'), 'theirs.txt', 'text/plain', 5, sha256('x'), 'theirs')`)
	exec("insert into workspace_members (workspace_id, user_id, role, removed_at) values (t.id('two'), t.id('member'), 'guest', now())")
	exec("insert into auth.security_events (kind, user_id, actor_id, ip, user_agent) values ('signed_out_by_admin', t.id('member'), t.id('both'), '203.0.113.77', 'Browser of Both')")

	const path = "/api/v1/me/exports"
	type page struct{ Items []CopyState }
	exec("update auth.sessions set confirmed_at = now() - interval '11 minutes' where user_id = t.id('member')")
	member.want("POST", path, "", 403, `"confirmation_required"`)
	exec("update auth.sessions set confirmed_at = now() where user_id = t.id('member')")
	member.want("POST", path, "", 204, "")
	member.want("POST", path, "", 422, `"underway"`)
	waiting := getting[page](member, path).Items
	if len(waiting) != 1 || waiting[0].State != "waiting" {
		t.Fatalf("%+v", waiting)
	}
	content := path + "/" + waiting[0].ID.String() + "/content"
	member.want("GET", content, "", 404, "not_found")
	take := &exports.Service{DB: ann.s.DB, Files: ann.s.Files, Log: slog.New(slog.DiscardHandler)}
	if err := take.Work(t.Context(), waiting[0].ID); err != nil {
		t.Fatal(err)
	}
	a := member.want("GET", content, "", 200, "")
	if h := a.Header(); !strings.HasPrefix(h.Get("Content-Disposition"), "attachment; filename=my-data-") || h.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("%v", h)
	}
	for _, b := range []*browser{other, ann} {
		b.want("GET", content, "", 404, "not_found")
		if all := getting[page](b, path).Items; len(all) != 0 {
			t.Errorf("somebody else sees %+v", all)
		}
	}
	var got map[string]any
	if err := json.Unmarshal(a.Body.Bytes(), &got); err != nil {
		t.Fatalf("%v in %s", err, a.Body)
	}

	// Field by field: the name in the copy for each column. "-" leaves one out on purpose.
	entries := func(name string) []any { return got[name].([]any) }
	for _, c := range []struct {
		table, where string
		copied       []any
		columns      map[string]string
	}{
		{"auth.users", "id = $1", []any{got["profile"]}, map[string]string{"id": "id", "name": "name", "email": "email", "locale": "language", "timezone": "time_zone", "created_at": "created_at", "is_instance_admin": "is_instance_admin",
			"password_hash": "-", "avatar_key": "-", "avatar_sha256": "-", "updated_at": "-", "deactivated_at": "-", "deleted_at": "-"}}, // has_password and has_picture stand for them
		{"auth.user_identities", "user_id = $1", got["profile"].(map[string]any)["providers"].([]any), map[string]string{"subject": "id_there", "created_at": "connected_at", "last_used_at": "last_used_at", "user_id": "-", "provider_id": "-"}},
		{"auth.sessions", "user_id = $1", entries("sessions"), map[string]string{"id": "id", "kind": "kind", "ip": "ip", "user_agent": "user_agent", "device_name": "device", "created_at": "created_at", "last_seen_at": "last_seen_at", "confirmed_at": "confirmed_at",
			"expires_at": "expires_at", "ended_at": "ended_at", "user_id": "-", "token_hash": "-", "token_expires_at": "-", "needs_totp": "-", "through_sso": "-"}},
		{"auth.api_tokens", "user_id = $1", entries("api_tokens"), map[string]string{"id": "id", "workspace_id": "workspace_id", "name": "name", "scopes": "scopes", "created_at": "created_at", "expires_at": "expires_at", "last_used_at": "last_used_at", "revoked_at": "revoked_at",
			"user_id": "-", "token_hash": "-"}},
		{"(select id, created_at, kind, user_id, case when actor_id = user_id then ip end as ip, case when actor_id = user_id then user_agent end as user_agent from auth.security_events)", "user_id = $1", // where an administrator sits is not for the person
			entries("security_events"), map[string]string{"id": "id", "created_at": "at", "kind": "kind", "ip": "ip", "user_agent": "user_agent", "user_id": "-"}},
		{"workspace_members", "user_id = $1", entries("workspaces"), map[string]string{"workspace_id": "workspace_id", "role": "role", "joined_at": "joined_at", "removed_at": "left_at", "user_id": "-", "role_id": "-"}},
		{"comments", "author_id = $1 and external_author is null and project_id = t.id('open')", entries("comments"), map[string]string{"id": "id", "workspace_id": "workspace_id", "body": "body", "created_at": "created_at", "edited_at": "edited_at",
			"project_id": "-", "task_id": "-", "author_id": "-", "external_author": "-", "search": "-", "version": "-"}},
		{"files", "uploaded_by = $1", entries("files"), map[string]string{"id": "id", "workspace_id": "workspace_id", "name": "name", "content_type": "content_type", "size_bytes": "size_bytes", "created_at": "created_at"}},
	} {
		rows, err := conn.Query(t.Context(), "select to_jsonb(x) from "+c.table+" x where "+c.where, dbtest.ID("member"))
		if err != nil {
			t.Fatal(err)
		}
		stored, err := pgx.CollectRows(rows, pgx.RowTo[map[string]any])
		if err != nil || len(stored) == 0 || len(stored) != len(c.copied) {
			t.Errorf("%s: %d rows and %d in the copy, %v", c.table, len(stored), len(c.copied), err)
			continue
		}
		key := "id"
		if c.columns[key] == "" {
			key = map[string]string{"workspace_members": "workspace_id", "auth.user_identities": "subject"}[c.table]
		}
		for _, row := range stored {
			i := slices.IndexFunc(c.copied, func(one any) bool { return one.(map[string]any)[c.columns[key]] == row[key] })
			if i < 0 {
				t.Errorf("%s: %v is missing", c.table, row[key])
				continue
			}
			for column, value := range row {
				name := c.columns[column]
				if name == "" && c.table != "files" { // a file is only named in a list
					t.Errorf("%s.%s is new. Put it into the copy, or write down why not", c.table, column)
				}
				if name == "" || name == "-" {
					continue
				}
				if copied := c.copied[i].(map[string]any)[name]; !alike(value, copied) {
					t.Errorf("%s.%s is %v, in the copy %v", c.table, column, value, copied)
				}
			}
		}
	}
	profile := got["profile"].(map[string]any)
	if profile["has_password"] != true || profile["has_picture"] != true || profile["second_step_since"] == nil {
		t.Errorf("%v", profile)
	}
	for _, w := range entries("workspaces") {
		if m := w.(map[string]any); (m["workspace"] == nil) == (m["workspace_id"] == dbtest.One) {
			t.Errorf("only the name of a workspace where the person is: %v", m)
		}
	}
	tasks := entries("tasks")
	if i := slices.IndexFunc(tasks, func(one any) bool { return one.(map[string]any)["id"] == dbtest.ID("topen") }); i < 0 || tasks[i].(map[string]any)["assigned_to_me"] != true || tasks[i].(map[string]any)["key"] == "" {
		t.Errorf("the tasks: %v", tasks)
	}
	for _, secret := range []string{"argon2", "By Zoë", "cannot see", "theirs.txt"} {
		if strings.Contains(a.Body.String(), secret) {
			t.Errorf("the copy contains %q", secret)
		}
	}

	// The next one takes the place of this one. Without the account nothing is written any more.
	member.want("POST", path, "", 204, "")
	next := getting[page](member, path).Items[0].ID
	if err := take.Work(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	if all := getting[page](member, path).Items; len(all) != 1 || all[0].ID != next {
		t.Errorf("%+v", all)
	}
	member.want("POST", path, "", 204, "")
	late := getting[page](member, path).Items[0].ID
	member.want("POST", deleting, `{"workspaces":[]}`, 204, "")
	if err := take.Work(t.Context(), late); err == nil {
		t.Error("a copy was written for somebody who is gone")
	}
}

// alike compares a value of the database with one of the copy. Times are written in another way there.
func alike(stored, copied any) bool {
	a, isText := stored.(string)
	b, alsoText := copied.(string)
	if isText && alsoText {
		x, errX := time.Parse(time.RFC3339, a)
		y, errY := time.Parse(time.RFC3339, b)
		return a == b || errX == nil && errY == nil && x.Equal(y)
	}
	return fmt.Sprint(stored) == fmt.Sprint(copied)
}
