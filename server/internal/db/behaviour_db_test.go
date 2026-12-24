package db_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// as chooses a person and a workspace for the rest of the transaction.
func as(who, workspace string) string {
	return fmt.Sprintf("reset role; select set_config('app.user_id', '%s', true), set_config('app.workspace_id', '%s', true); set local role taskpro_app;\n", id(who), workspace)
}

func remove(who string) string {
	return fmt.Sprintf("update workspace_members set removed_at = now() where workspace_id = '%s' and user_id = '%s';\n", one, id(who))
}

// What triggers and references do, beyond who may do what. Each case runs alone and is taken back.
func TestBehaviour(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "behaviour", db.Migrations())
	dbtest.Fill(t, url)
	conn := dbtest.Connect(t, url)

	for _, c := range []struct {
		name, sql string
		want      string // the last value, or "fault: " and a part of the message
	}{
		{"the last owner cannot be removed", as("owner", one) + remove("owner2") + remove("owner"), "fault: needs an owner"},
		{"the last owner cannot leave", as("owner", one) + remove("owner2") + "select app.leave_workspace()", "fault: needs an owner"},
		{"invitations end with the person who made them", as("owner", one) + remove("admin2") + "reset role;" +
			"select cancelled_at is not null from invitations where id = '" + id("invitation one") + "'", "t"},
		{"also those of an owner who leaves", fmt.Sprintf("insert into invitations (workspace_id, email, role, invited_by, expires_at) values ('%s', 'second@x.test', 'admin', '%s', now());", one, id("owner2")) +
			as("owner2", one) + "select app.leave_workspace(); reset role; select count(*) from invitations where email = 'second@x.test' and cancelled_at is null", "0"},
		{"invitations stay when somebody becomes an owner", as("owner", one) + fmt.Sprintf("update workspace_members set role = 'owner' where workspace_id = '%s' and user_id = '%s';", one, id("admin2")) +
			"reset role; select cancelled_at is null from invitations where id = '" + id("invitation one") + "'", "t"},
		{"roles in projects of another workspace stay", fmt.Sprintf(`insert into workspace_members (workspace_id, user_id, role) values ('%[1]s', '%[2]s', 'member');
			insert into project_members (workspace_id, project_id, user_id, role) values ('%[1]s', '%[3]s', '%[2]s', 'viewer');`, two, id("pcon"), id("theirs")) +
			as("owner", one) + remove("pcon") + "reset role; select count(*) from project_members where user_id = '" + id("pcon") + "'", "1"},
		{"roles in projects end with the membership", as("owner", one) + remove("pcon") + "reset role;" +
			"select count(*) from project_members where user_id = '" + id("pcon") + "'", "0"},
		{"invitations into a project end with the role there", fmt.Sprintf("insert into invitations (workspace_id, email, role, project_id, project_role, invited_by, expires_at) values ('%s', 'back@x.test', 'guest', '%s', 'viewer', '%s', now());", one, id("priv"), id("pman")) +
			as("owner", one) + "select app.join_project('" + id("priv") + "'); delete from project_members where project_id = '" + id("priv") + "' and user_id = '" + id("pman") + "';" +
			"reset role; select count(*) from invitations where email = 'back@x.test' and cancelled_at is null", "0"},
		{"and with a lower role there", fmt.Sprintf("insert into invitations (workspace_id, email, role, project_id, project_role, invited_by, expires_at) values ('%s', 'back@x.test', 'guest', '%s', 'viewer', '%s', now());", one, id("priv"), id("pman")) +
			as("owner", one) + "select app.join_project('" + id("priv") + "'); update project_members set role = 'viewer' where project_id = '" + id("priv") + "' and user_id = '" + id("pman") + "';" +
			"reset role; select count(*) from invitations where email = 'back@x.test' and cancelled_at is null", "0"},
		{"but not with a higher one", fmt.Sprintf("insert into invitations (workspace_id, email, role, project_id, project_role, invited_by, expires_at) values ('%s', 'back@x.test', 'guest', '%s', 'viewer', '%s', now());", one, id("priv"), id("xpeople")) +
			as("owner", one) + "select app.join_project('" + id("priv") + "'); update project_members set role = 'manager', role_id = null where project_id = '" + id("priv") + "' and user_id = '" + id("xpeople") + "';" +
			"reset role; select count(*) from invitations where email = 'back@x.test' and cancelled_at is null", "1"},
		{"joining is for private projects", "update roles set permissions = permissions || array['projects.join'] where id = '" + id("role newcomer") + "';" +
			as("newcomer", one) + "select app.join_project('" + id("open") + "'), app.join_project('" + id("priv") + "'); reset role;" +
			"select string_agg(p.name, ' ') from project_members m join projects p on p.id = m.project_id where m.user_id = '" + id("newcomer") + "'", "priv"},
		{"an instance administrator sees sizes", as("other", "") + "set local role taskpro_auth; select count(*) from app.workspace_sizes()", "2"},
		{"but not when switched off", "update auth.users set deactivated_at = now() where id = '" + id("other") + "';" + as("other", "") + "set local role taskpro_auth; select count(*) from app.workspace_sizes()", "0"},
		{"a file hangs on a comment of its own task", "update files set comment_id = '" + id("clook") + "' where id = '" + id("fopen") + "'", "fault: foreign key"},
		{"without the comment the file stays with the task", "update files set comment_id = '" + id("copen") + "' where id = '" + id("fopen") + "'; delete from comments where id = '" + id("copen") + "';" +
			"select (comment_id is null and task_id is not null) from files where id = '" + id("fopen") + "'", "t"},
		{"references stay in the workspace", `select coalesce(string_agg(c.conrelid::regclass || ' to ' || c.confrelid::regclass, ', '), 'all') from pg_constraint c
			where c.contype = 'f' and cardinality(c.conkey) = 1 and c.connamespace = 'public'::regnamespace and c.confrelid not in ('workspaces'::regclass, 'auth.users'::regclass)`, "all"},
		{"done sets the time", as("pcon", one) + "update tasks set status_id = '" + id("dpriv") + "' where id = '" + id("tpriv") + "' returning version || ' ' || (completed_at is not null)", "2 true"},
		{"open again clears the time", as("pcon", one) + "update tasks set status_id = '" + id("dpriv") + "' where id = '" + id("tpriv") + "';" +
			"update tasks set status_id = '" + id("spriv") + "' where id = '" + id("tpriv") + "' returning version || ' ' || (completed_at is null)", "3 true"},
		{"no status of another project", as("owner", one) + "update tasks set status_id = '" + id("sopen") + "' where id = '" + id("tlook") + "'", "fault: foreign key"},
		{"nobody from outside is assigned", as("owner", one) + "update tasks set assignee_id = '" + id("other") + "' where id = '" + id("tlook") + "'", "fault: foreign key"},
		{"no start after the end", as("owner", one) + "update tasks set start_date = '2027-02-02', due_date = '2027-01-01' where id = '" + id("tlook") + "'", "fault: check constraint"},
		{"moving a task takes everything along", as("owner", one) + fmt.Sprintf("update tasks set project_id = '%s', number = 99, status_id = '%s', parent_id = null where id = '%s';", id("look"), id("slook"), id("topen")) +
			fmt.Sprintf(`select (select count(*) from comments where project_id = '%[1]s' and task_id = '%[2]s') || ' ' || (select count(*) from task_labels where project_id = '%[1]s' and task_id = '%[2]s')
				|| ' ' || (select count(*) from task_links where from_project_id = '%[1]s' and from_task_id = '%[2]s') || ' ' || (select count(*) from files where project_id = '%[1]s' and task_id = '%[2]s')`, id("look"), id("topen")), "1 1 1 1"},
		{"anybody creates a workspace if allowed", "update auth.instance_settings set who_creates_workspaces = 'everyone';" + as("member", "") +
			"select app.create_workspace('N', 'nnn', array['Task', 'Bug']) is not null", "t"},
		{"nobody creates a workspace otherwise", as("member", "") + "select app.create_workspace('N', 'nnn', array['Task', 'Bug'])", "fault: not allowed"},
		{"a new project takes tasks at once", as("member", one) + "select app.create_project('NEW', 'n', 'private', 'viewer', array['a', 'b', 'c']);" +
			`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by)
			select p.workspace_id, p.id, app.take_task_numbers(p.id, 1), (select id from task_types limit 1), s.id, 't', 'V', app.user_id()
			from projects p join statuses s on s.project_id = p.id and s.position = 1 where p.key = 'NEW' returning number`, "1"},
		{"a workspace is deleted after its event", as("owner", one) + fmt.Sprintf(`update workspace_counters set last_seq = last_seq + 1;
			insert into events (workspace_id, seq, kind, audience, is_audit, actor_id, via) values ('%[1]s', 101, 'workspace.deleted', 'members', true, '%s', 'web');
			update workspaces set deleted_at = now() where id = '%[1]s' returning 'gone'`, one, id("owner")), "gone"},
		{"into the bin and back", as("pcon", one) + "update tasks set deleted_at = now() where id = '" + id("tpriv") + "'; update tasks set deleted_at = null where id = '" + id("tpriv") + "' returning version", "3"},
		{"the old secret of a webhook stays valid for a day", as("pman", one) + "select app.replace_webhook_secret('" + id("hopen") + "', 'new'); reset role;" +
			"select encode(old_secret_sealed, 'escape') || ' ' || encode(secret_sealed, 'escape') || ' ' || (old_secret_until = now() + interval '24 hours') from webhooks where id = '" + id("hopen") + "'", "old new true"},
		{"nobody replaces the secret of a foreign webhook", fmt.Sprintf("insert into webhooks (id, workspace_id, url, secret_sealed, event_kinds, created_by) values ('%s', '%s', 'https://x.test', 'old', array['a'], '%s');", id("hone"), one, id("owner")) +
			as("other", two) + "select app.replace_webhook_secret('" + id("hone") + "', 'new'); reset role; select encode(secret_sealed, 'escape') from webhooks where id = '" + id("hone") + "'", "old"},
		{"requests read nothing that is sealed", `select coalesce(string_agg(table_name || '.' || column_name, ', '), 'nothing') from information_schema.columns
			where table_schema in ('public', 'auth') and column_name ~ '_sealed$|password' and has_column_privilege('taskpro_app', format('%I.%I', table_schema, table_name), column_name, 'select')`, "nothing"},
		{"the server only reads the version of the database", `select string_agg(r || ' ' || p, ', ' order by r, p) from unnest(array['taskpro_app', 'taskpro_auth', 'taskpro_worker']) r,
			unnest(array['select', 'insert', 'update', 'delete', 'truncate', 'trigger', 'references', 'maintain']) p where has_table_privilege(r, 'goose_db_version', p)`, "taskpro_worker select"},
		{"the server's roles have no special rights", `select count(*) || ' ' || count(*) filter (where rolsuper or rolbypassrls or rolcreaterole or rolcreatedb or rolreplication or rolinherit and exists
			(select from pg_auth_members m where m.member = r.oid) or has_database_privilege(oid, current_database(), 'temporary, create')) from pg_roles r where rolname in ('taskpro_app', 'taskpro_auth', 'taskpro_worker')`, "3 0"},
		{"a changed role counts at once", as("admin", one) + "update roles set permissions = permissions || array['audit.read'] where id = '" + id("role personnel") + "';" +
			as("personnel", one) + "select app.can('audit.read')", "t"},
		{"one default type", as("admin", one) + "insert into task_types (workspace_id, name, icon, color, position, is_default) values ('" + one + "', 'X', 'i', 'red', 2, true)", "fault: duplicate key"},
		{"a workspace is never deleted in one go", "set local role taskpro_worker; delete from workspaces where id = '" + one + "'", "fault: foreign key"},
		{"purging in the planned order leaves nothing", purge(one), "0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := lastValue(t, conn, c.sql)
			part, wantsFault := strings.CutPrefix(c.want, "fault: ")
			switch {
			case wantsFault && (err == nil || !strings.Contains(err.Error(), part)):
				t.Errorf("want a fault with %q, got %q, %v", part, got, err)
			case !wantsFault && (err != nil || got != c.want):
				t.Errorf("want %q, got %q, %v", c.want, got, err)
			}
		})
	}
}

func purge(workspace string) string {
	sql := "update workspaces set deleted_at = now() where id = $w; set local role taskpro_worker;" +
		"update files set project_id = null, task_id = null, comment_id = null, deleted_at = now() where workspace_id = $w;" +
		"delete from events where workspace_id = $w and not is_audit;"
	for _, table := range []string{"tasks", "projects", "files", "views", "imports", "webhooks", "notifications", "notification_settings", "invitations", "exports", "workspace_members", "roles"} {
		sql += "delete from " + table + " where workspace_id = $w;"
	}
	sql += "delete from workspaces where id = $w; reset role;" +
		"select (select count(*) from tasks where workspace_id = $w) + (select count(*) from events where workspace_id = $w) + (select count(*) from comments where workspace_id = $w)"
	return strings.ReplaceAll(sql, "$w", "'"+workspace+"'")
}

// lastValue runs statements in a transaction that is taken back, and answers the last value.
func lastValue(t *testing.T, conn *pgx.Conn, sql string) (string, error) {
	t.Helper()
	ctx := context.Background()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	results, err := conn.PgConn().Exec(ctx, sql).ReadAll()
	if err != nil {
		return "", err
	}
	last := results[len(results)-1]
	if len(last.Rows) == 0 {
		return "", errors.New("no row")
	}
	return string(last.Rows[0][0]), nil
}

// Two owners who leave at the same moment must not both succeed.
func TestLastTwoOwnersLeaveAtOnce(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "owners", db.Migrations())
	dbtest.Fill(t, url)
	ctx := context.Background()
	first, second := dbtest.Connect(t, url), dbtest.Connect(t, url)
	watcher := dbtest.Connect(t, url)

	leave := func(conn *pgx.Conn, who string) error {
		_, err := conn.PgConn().Exec(ctx, as(who, one)+"select app.leave_workspace()").ReadAll()
		return err
	}
	for _, conn := range []*pgx.Conn{first, second} {
		if _, err := conn.Exec(ctx, "begin"); err != nil {
			t.Fatal(err)
		}
	}
	if err := leave(first, "owner"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- leave(second, "owner2") }()
	// Go on only when the second one waits for the first, so that they really overlap.
	for waiting := false; !waiting; {
		if err := watcher.QueryRow(ctx, "select exists (select 1 from pg_stat_activity where pid = $1 and wait_event_type = 'Lock')", second.PgConn().PID()).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			t.Fatalf("the second did not wait: %v", err)
		default:
		}
	}
	if _, err := first.Exec(ctx, "commit"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "needs an owner") {
		t.Errorf("the second owner left too: %v", err)
	}
}
