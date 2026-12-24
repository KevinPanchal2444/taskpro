package db_test

import (
	"context"
	"crypto/md5"
	_ "embed"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

var (
	//go:embed testdata/probe.sql
	probeSQL string
	//go:embed testdata/rights.sql
	rightsSQL string
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// The database allows each kind of person exactly what access/permissions.json says.
func TestRights(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "rights", db.Migrations())
	fillRights(t, url)
	questions := rightsQuestions()
	allowed, differences := askRights(t, url, questions)
	t.Logf("%d questions, %d allowed", len(questions), allowed)
	if len(questions) < 12000 || allowed < 2500 {
		t.Errorf("only %d questions and %d allowed: the test has lost a part", len(questions), allowed)
	}
	for i, d := range differences {
		if i == 40 {
			t.Errorf("and %d more", len(differences)-i)
			break
		}
		t.Error(d)
	}
}

type permissions map[string]bool

func grants(names ...string) permissions {
	p := permissions{}
	for _, n := range names {
		p[n] = true
	}
	return p
}

func (p permissions) within(all permissions) bool {
	for n := range p {
		if !all[n] {
			return false
		}
	}
	return true
}

func (p permissions) sql() string {
	return "array['" + strings.Join(slices.Sorted(maps.Keys(p)), "','") + "']::text[]"
}

type person struct{ role, own string } // own: name of an own role that replaces what a member may do

type project struct {
	visibility, defaultRole string
	archived, deleted       bool
	members                 map[string]string // person → fixed or own role
}

// Everything the expected answers are worked out from.
var (
	workspaceRoles, projectRoles = fixedRoles()

	ownWorkspaceRoles = map[string]permissions{
		"personnel": grants("workspace.read", "members.read", "members.manage", "invitations.manage"),
		"auditor":   grants("workspace.read", "members.read", "audit.read"),
		"rolemaker": grants("workspace.read", "members.read", "members.manage", "roles.manage", "labels.create"),
		"newcomer":  grants("workspace.read"),
	}
	ownProjectRoles = map[string]permissions{
		"requester": grants("project.read", "comments.write", "tasks.create"),
		"people":    grants("project.read", "comments.write", "project.members"),
		"editor":    grants("project.read", "tasks.edit"),
		"settings":  grants("project.read", "tasks.edit", "project.manage"),
	}
	people = map[string]person{
		"owner": {role: "owner"}, "owner2": {role: "owner"}, "admin": {role: "admin"}, "admin2": {role: "admin"},
		"member": {role: "member"}, "member2": {role: "member"}, "guest": {role: "guest"}, "guest2": {role: "guest"},
		"pman": {role: "member"}, "pcon": {role: "member"}, "pcom": {role: "member"}, "pview": {role: "member"}, "gman": {role: "guest"},
		"personnel": {"member", "personnel"}, "auditor": {"member", "auditor"}, "rolemaker": {"member", "rolemaker"}, "newcomer": {"member", "newcomer"},
		"xrequester": {role: "member"}, "xpeople": {role: "member"}, "xeditor": {role: "member"}, "xsettings": {role: "member"},
	}
	projects = map[string]project{
		"open": {visibility: "workspace", defaultRole: "contributor", members: map[string]string{"pman": "manager", "guest": "contributor", "xrequester": "requester"}},
		"look": {visibility: "workspace", defaultRole: "viewer", members: map[string]string{"guest": "viewer", "xpeople": "people", "pcon": "contributor", "xsettings": "settings"}},
		"priv": {visibility: "private", defaultRole: "contributor", members: map[string]string{"pman": "manager", "pcon": "contributor", "pcom": "commenter",
			"pview": "viewer", "gman": "manager", "guest": "commenter", "xrequester": "requester", "xpeople": "people", "xeditor": "editor"}},
		"arch": {visibility: "workspace", defaultRole: "contributor", archived: true, members: map[string]string{"pman": "manager", "guest": "contributor"}},
		"dele": {visibility: "workspace", defaultRole: "contributor", deleted: true, members: map[string]string{"pman": "manager", "guest": "contributor"}},
	}
	one, two = id("one"), id("two") // the workspace of these people, and a foreign one
)

func fixedRoles() (workspace, project map[string]permissions) {
	workspace, project = map[string]permissions{}, map[string]permissions{}
	fixed := access.Fixed()
	for role, names := range fixed.Workspace {
		workspace[role] = grants(append(names, fixed.WorkspaceIfAllowed[role]...)...)
	}
	for role, names := range fixed.Project {
		project[role] = grants(names...)
	}
	return workspace, project
}

func id(name string) string { return uuid.UUID(md5.Sum([]byte(name))).String() }

func inWorkspace(who string) permissions {
	if p := people[who]; p.own != "" {
		return ownWorkspaceRoles[p.own]
	}
	return workspaceRoles[people[who].role]
}

func projectRole(name string) permissions {
	if p, ok := ownProjectRoles[name]; ok {
		return p
	}
	return projectRoles[name]
}

func inProject(who, name string) permissions {
	p, all := projects[name], permissions{}
	if role := p.members[who]; role != "" {
		maps.Copy(all, projectRole(role))
	}
	if p.visibility == "workspace" && people[who].role != "guest" {
		role := p.defaultRole
		if inWorkspace(who)["projects.manage_open"] {
			role = "manager"
		}
		maps.Copy(all, projectRoles[role])
	}
	return all
}

// roleColumns turns the name of a role into the columns role and role_id. Own roles stand on the base role.
func roleColumns(name, base string, own map[string]permissions) (role, roleID string) {
	if _, ok := own[name]; ok {
		return base, "'" + id("role "+name) + "'"
	}
	return name, "null"
}

func fillRights(t *testing.T, url string) {
	t.Helper()
	var s strings.Builder
	add := func(format string, args ...any) { fmt.Fprintf(&s, format+";\n", args...) }
	for _, who := range append(slices.Sorted(maps.Keys(people)), "gone", "other", "mixed") {
		add("insert into auth.users (id, email, name, is_instance_admin) values ('%s', '%s@x.test', '%[2]s', %t)", id(who), who, who == "other")
	}
	add("insert into auth.instance_settings default values")
	add("insert into workspaces (id, name, slug) values ('%s', 'One', 'one'), ('%s', 'Two', 'two')", one, two)
	add("insert into workspace_counters (workspace_id, last_seq) select id, 100 from workspaces")
	role := func(workspace, scope, name string, p permissions) {
		add("insert into roles (id, workspace_id, scope, name, permissions) values ('%s', '%s', '%s', '%s', %s)", id("role "+name), workspace, scope, name, p.sql())
	}
	for name, p := range ownWorkspaceRoles {
		role(one, "workspace", name, p)
	}
	for name, p := range ownProjectRoles {
		role(one, "project", name, p)
	}
	role(two, "workspace", "theirs", workspaceRoles["admin"])
	member := "insert into workspace_members (workspace_id, user_id, role, role_id, removed_at) values ('%s', '%s', '%s', %s, %s)"
	for who, p := range people {
		roleID := "null"
		if p.own != "" {
			_, roleID = roleColumns(p.own, "member", ownWorkspaceRoles)
		}
		add(member, one, id(who), p.role, roleID, "null")
	}
	add(member, one, id("mixed"), "member", "'"+id("role requester")+"'", "null") // a role for projects, given in the workspace
	add(member, one, id("gone"), "admin", "null", "now()")
	add(member, two, id("other"), "owner", "null", "null")
	for i, name := range slices.Sorted(maps.Keys(projects)) {
		p := projects[name]
		add(`insert into projects (id, workspace_id, key, name, visibility, default_role, created_by, next_number, archived_at, deleted_at)
			values ('%s', '%s', 'PR%c', '%s', '%s', '%s', '%s', 3, case when %t then now() end, case when %t then now() end)`,
			id(name), one, 'A'+i, name, p.visibility, p.defaultRole, id("owner"), p.archived, p.deleted)
		for who, r := range p.members {
			role, roleID := roleColumns(r, "viewer", ownProjectRoles)
			add("insert into project_members (workspace_id, project_id, user_id, role, role_id) values ('%s', '%s', '%s', '%s', %s)", one, id(name), id(who), role, roleID)
		}
	}
	add("insert into projects (id, workspace_id, key, name, visibility, default_role, created_by, next_number) values ('%s', '%s', 'PRA', 'theirs', 'workspace', 'contributor', '%s', 3)",
		id("theirs"), two, id("other"))
	conn := dbtest.Connect(t, url)
	for _, sql := range []string{probeSQL, s.String(), rightsSQL} {
		if _, err := conn.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
}

type question struct {
	what, who, workspace, sql string
	want                      string // "ok", "no", or the exact number of rows
	counted                   bool   // sql is a query whose rows are counted
	role                      string
}

func askRights(t *testing.T, url string, questions []question) (allowed int, differences []string) {
	t.Helper()
	const workers, step = 8, 250
	answers := make([]string, len(questions))
	var group errgroup.Group
	for w := range workers {
		group.Go(func() error {
			ctx := context.Background()
			conn, err := pgx.Connect(ctx, url)
			if err != nil {
				return err
			}
			defer conn.Close(ctx)
			for from := w * step; from < len(questions); from += workers * step {
				var batch pgx.Batch
				part := questions[from:min(from+step, len(questions))]
				for _, q := range part {
					var who, workspace *string
					if q.who != "" {
						v := id(q.who)
						who = &v
					}
					if q.workspace != "" {
						workspace = &q.workspace
					}
					batch.Queue("select t.probe($1, $2, $3, $4, $5)", who, workspace, q.sql, q.counted, q.role)
				}
				results := conn.SendBatch(ctx, &batch)
				for i := range part {
					if err := results.QueryRow().Scan(&answers[from+i]); err != nil {
						_ = results.Close()
						return fmt.Errorf("%s as %s: %w", part[i].what, part[i].who, err)
					}
				}
				if err := results.Close(); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		t.Fatal(err)
	}
	for i, q := range questions {
		got := "ok"
		if answers[i] == "0" || strings.HasPrefix(answers[i], "E") {
			got = "no"
		} else {
			allowed++
		}
		if got != q.want && answers[i] != q.want {
			differences = append(differences, fmt.Sprintf("%s, as %s: want %s, got %s", q.what, q.who, q.want, answers[i]))
		}
	}
	return allowed, differences
}

// asker collects the questions for one person in one workspace.
type asker struct {
	all            *[]question
	who, workspace string
}

func (a asker) can(what string, want bool, format string, args ...any) {
	a.add(what, want, false, format, args...)
}

func (a asker) sees(what string, want bool, format string, args ...any) {
	a.add(what, want, true, format, args...)
}

func (a asker) add(what string, want, counted bool, format string, args ...any) {
	answer := "no"
	if want {
		answer = "ok"
	}
	*a.all = append(*a.all, question{what, a.who, a.workspace, fmt.Sprintf(format, args...), answer, counted, "taskpro_app"})
}

func (a asker) counts(what string, want int, sql string) {
	*a.all = append(*a.all, question{what, a.who, a.workspace, sql, fmt.Sprint(want), true, "taskpro_app"})
}

func rightsQuestions() []question {
	var all []question
	for _, who := range slices.Sorted(maps.Keys(people)) {
		a := asker{&all, who, one}
		for _, name := range slices.Sorted(maps.Keys(projects)) {
			askAboutProject(a, name)
		}
		askAboutWorkspace(a)
		askAboutRoles(a)
	}
	askOutsiders(&all)
	askOtherRoles(&all)
	return all
}

func askAboutProject(a asker, name string) {
	p, may, pid, me := projects[name], inProject(a.who, name), id(name), id(a.who)
	// Reading ends with deletion, changing already with archiving.
	read := func(permission string) bool { return may[permission] && !p.deleted }
	change := func(permission string) bool { return read(permission) && !p.archived }
	task, other, status := id("t"+name), id("u"+name), id("s"+name)
	isOwner := a.who == "owner" // wrote the comment, the file and the view
	restores := p.deleted && may["project.delete"]
	see := func(what string, want bool, format string, args ...any) {
		a.sees(what+" in "+name, want, format, args...)
	}
	do := func(what string, want bool, format string, args ...any) {
		a.can(what+" in "+name, want, format, args...)
	}

	for _, table := range []string{"tasks", "comments", "files", "statuses", "project_members", "task_labels", "task_watchers", "task_aliases", "project_fields", "events"} {
		see("read "+table, read("project.read"), "select 1 from %s where project_id = '%s'", table, pid)
	}
	see("read links", read("project.read"), "select 1 from task_links where from_project_id = '%s'", pid)
	see("read a shared view", read("project.read") || isOwner, "select 1 from views where project_id = '%s'", pid)
	see("read a private view", isOwner, "select 1 from views where project_id = '%s' and not shared", pid)
	see("read the project", read("project.read") || restores, "select 1 from projects where id = '%s'", pid)
	see("read a webhook", change("project.manage"), "select id from webhooks where project_id = '%s'", pid)
	see("read a delivery", change("project.manage"), "select 1 from webhook_deliveries where webhook_id = '%s'", id("h"+name))

	do("create a task", change("tasks.create"), `with n as (select app.take_task_numbers('%[1]s', 1) as n)
		insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by)
		select '%[2]s', '%[1]s', n, '%[3]s', '%[4]s', 'x', 'X', app.user_id() from n returning id`, pid, one, id("type one"), status)
	do("create a task as another person", false, `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by)
		values ('%s', '%s', 98, '%s', '%s', 'x', 'X', '%s')`, one, pid, id("type one"), status, id("gone"))
	do("change who wrote a task", false, "update tasks set created_by = '%s' where id = '%s'", me, task)
	do("change when a task was written", false, "update tasks set created_at = now() where id = '%s'", task)
	do("change whose file it is", false, "update files set uploaded_by = '%s' where id = '%s'", me, id("f"+name))
	do("change what a file contains", false, "update files set storage_key = 'other' where id = '%s'", id("f"+name))
	for _, target := range slices.Sorted(maps.Keys(projects)) {
		if there := projects[target]; target != name {
			do("move a task to "+target, change("tasks.edit") && inProject(a.who, target)["tasks.create"] && !there.archived && !there.deleted,
				"update tasks set project_id = '%s', number = 99, status_id = '%s', parent_id = null where id = '%s'", id(target), id("s"+target), task)
		}
	}
	do("leave the old key behind", change("tasks.edit") || change("tasks.create"),
		"insert into task_aliases (workspace_id, alias, project_id, task_id) values ('%s', 'OLD-99', '%s', '%s')", one, pid, task)
	do("edit a task", change("tasks.edit"), "update tasks set title = 'y' where id = '%s'", task)
	do("put a task in the bin", change("tasks.delete"), "update tasks set deleted_at = now(), deleted_by = app.user_id() where id = '%s'", task)
	do("delete a task for good", false, "delete from tasks where id = '%s'", task)
	do("label a task", change("tasks.edit") || change("tasks.create"),
		"insert into task_labels (workspace_id, project_id, task_id, label_id) values ('%s', '%s', '%s', '%s')", one, pid, task, id("unused one"))
	do("link tasks", change("tasks.edit"), `insert into task_links (workspace_id, from_project_id, from_task_id, to_project_id, to_task_id, kind, created_by)
		values ('%s', '%s', '%s', '%[2]s', '%[4]s', 'relates', '%[5]s')`, one, pid, task, other, me)
	do("watch a task", read("project.read"), "insert into task_watchers (workspace_id, project_id, task_id, user_id) values ('%s', '%s', '%s', '%s')", one, pid, other, me)

	comment := "insert into comments (workspace_id, project_id, task_id, author_id, body) values ('%s', '%s', '%s', '%s', 'hi') returning id"
	do("comment", change("comments.write"), comment, one, pid, task, me)
	do("comment as another person", false, comment, one, pid, task, id("gone"))
	do("delete the owner's comment", change("comments.moderate") || isOwner && change("comments.write"), "delete from comments where id = '%s'", id("c"+name))
	do("change the owner's comment", isOwner && change("comments.write"), "update comments set body = 'z' where id = '%s'", id("c"+name))
	do("attach a file", change("files.write"), `insert into files (workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key)
		values ('%s', '%s', '%s', '%s', 'b', 'text/plain', 1, sha256('b'), 'k')`, one, pid, task, me)
	do("remove the owner's file", change("comments.moderate") || isOwner && change("files.write"), "update files set deleted_at = now() where id = '%s'", id("f"+name))

	do("rename", read("project.manage"), "update projects set name = 'q' where id = '%s'", pid)
	do("describe", read("project.manage"), "update projects set description = 'q' where id = '%s'", pid)
	do("archive or not", read("project.manage"), "update projects set archived_at = case when archived_at is null then now() end where id = '%s'", pid)
	do("change who sees it", read("project.members"), "update projects set visibility = case visibility when 'private' then 'workspace' else 'private' end where id = '%s'", pid)
	do("change what everybody may do", read("project.members"), "update projects set default_role = case default_role when 'viewer' then 'commenter' else 'viewer' end where id = '%s'", pid)
	do("delete the project", may["project.delete"], "update projects set deleted_at = now() where id = '%s'", pid)
	do("change the key", false, "update projects set key = 'ZZ' where id = '%s'", pid)
	if p.deleted {
		do("restore", restores, "update projects set deleted_at = null where id = '%s'", pid)
	}
	if p.archived {
		do("take out of the archive", read("project.manage"), "update projects set archived_at = null where id = '%s'", pid)
	}
	do("add a status", change("project.manage"), "insert into statuses (workspace_id, project_id, name, category, color, position) values ('%s', '%s', 'N', 'todo', 'red', 9)", one, pid)
	do("add a webhook", change("project.manage"), `insert into webhooks (workspace_id, project_id, url, secret_sealed, event_kinds, created_by)
		values ('%s', '%s', 'https://y.test', 'x', array['a'], '%s')`, one, pid, me)
	do("export", read("project.export"), "insert into exports (workspace_id, user_id, kind, project_id, state, expires_at) values ('%s', '%s', 'project', '%s', 'waiting', now())", one, me, pid)

	roles := append(slices.Sorted(maps.Keys(projectRoles)), slices.Sorted(maps.Keys(ownProjectRoles))...)
	for _, role := range roles {
		gives := change("project.members") && projectRole(role).within(may)
		column, roleID := roleColumns(role, "viewer", ownProjectRoles)
		do("add somebody as "+role, gives, "insert into project_members (workspace_id, project_id, user_id, role, role_id) values ('%s', '%s', '%s', '%s', %s)",
			one, pid, id("member2"), column, roleID)
		for target, now := range p.members {
			do("change "+target+" to "+role, gives && projectRole(now).within(may),
				"update project_members set role = '%s', role_id = %s where project_id = '%s' and user_id = '%s'", column, roleID, pid, id(target))
		}
	}
	for target, now := range p.members {
		do("take out "+target, target == a.who && read("project.read") || change("project.members") && projectRole(now).within(may),
			"delete from project_members where project_id = '%s' and user_id = '%s'", pid, id(target))
	}
}

func askAboutWorkspace(a asker) {
	may, me := inWorkspace(a.who), id(a.who)
	full, isOwner := people[a.who].role != "guest", a.who == "owner"

	a.can("rename the workspace", may["workspace.manage"], "update workspaces set name = 'n' where id = '%s'", one)
	a.can("delete the workspace", may["workspace.delete"], "update workspaces set deleted_at = now() where id = '%s'", one)
	a.can("rename a foreign workspace", false, "update workspaces set name = 'n' where id = '%s'", two)
	a.can("leave", true, "select app.leave_workspace()")
	a.sees("see others", may["members.read"] || a.who == "owner2", "select 1 from workspace_members where user_id = '%s'", id("owner2"))
	a.sees("see addresses", may["members.read"], "select 1 from people where email is not null")
	a.sees("see a removed person", full, "select 1 from people where id = '%s'", id("gone"))
	a.sees("see invitations", may["invitations.manage"], "select 1 from invitations")

	a.can("add a label", may["labels.create"], "insert into labels (workspace_id, name, color) values ('%s', 'l', 'red')", one)
	a.can("rename a label", may["labels.manage"], "update labels set name = 'k' where id = '%s'", id("used one"))
	a.can("delete a label", may["labels.manage"], "delete from labels where id = '%s'", id("used one"))
	a.sees("see a label not used in one's projects", full, "select 1 from labels where id = '%s'", id("unused one"))
	a.can("add a type", may["types.manage"], "insert into task_types (workspace_id, name, icon, color, position) values ('%s', 'l', 'i', 'red', 3)", one)
	a.can("add a field", may["fields.manage"], "insert into custom_fields (workspace_id, name, kind) values ('%s', 'l', 'text')", one)
	a.can("create a project", may["projects.create"], "select app.create_project('NEW', 'n', 'private', 'viewer', array['a', 'b', 'c'])")
	a.sees("list private projects", may["projects.join"], "select 1 from app.private_projects()")
	a.can("join a private project", may["projects.join"], "select app.join_project('%s')", id("priv"))
	a.can("add a webhook", may["webhooks.manage"], "insert into webhooks (workspace_id, url, secret_sealed, event_kinds, created_by) values ('%s', 'https://y.test', 'x', array['a'], '%s')", one, me)
	a.sees("read the secret of a webhook", false, "select secret_sealed from webhooks")

	a.can("import", may["imports.run"], "insert into imports (workspace_id, source, state, created_by) values ('%s', 'csv', 'draft', '%s')", one, me)
	a.sees("see imports", may["imports.run"], "select id from imports")
	a.sees("see what was imported", may["imports.run"], "select 1 from import_items")
	export := "insert into exports (workspace_id, user_id, kind, state, expires_at) values (%s, '%s', '%s', 'waiting', now())"
	a.can("export the workspace", may["workspace.export"], export, "'"+one+"'", me, "workspace")
	a.can("export the audit log", may["audit.read"], export, "'"+one+"'", me, "audit")
	a.can("export one's own data", true, export, "null", me, "personal")

	a.sees("read an entry of the audit log", may["audit.read"], "select 1 from events where seq = 50")
	a.sees("read news about members", full, "select 1 from events where seq = 51")
	a.sees("read news for another person", isOwner, "select 1 from events where seq = 52")
	a.sees("read news of the workspace", true, "select 1 from events where seq = 53")
	event := "insert into events (workspace_id, seq, kind, audience, actor_id, via) values ('%s', 900, 'x', 'workspace', '%s', 'web')"
	a.can("write an event", true, event, one, me)
	a.can("write an event as another person", false, event, one, id("gone"))
	a.can("change the history", false, "update events set kind = 'x'")
	a.can("delete the history", false, "delete from events")
	a.can("take the next number", true, "update workspace_counters set last_seq = last_seq + 1")
	view := "insert into views (workspace_id, owner_id, name, layout, query) values ('%s', '%s', 'n', 'list', '{}')"
	a.can("save a view", may["views.own"], view, one, me)
	a.can("delete one's own view", isOwner, "delete from views where owner_id = '%s'", me) // nobody else has one, or may no longer change it
	a.can("say that an export is finished", false, "update exports set state = 'finished', storage_key = 'other'")
	a.can("put back somebody who left", false, "update workspace_members set removed_at = null where user_id = '%s'", id("gone"))
	a.can("change the role of somebody who left", false, "update workspace_members set role = 'guest' where user_id = '%s'", id("gone"))
	a.can("save a view as another person", false, view, one, id("gone"))
	a.sees("read a private view of the workspace", isOwner, "select 1 from views where project_id is null and owner_id = '%s'", id("owner"))
	a.sees("read passwords", false, "select 1 from auth.users")
	a.sees("read another person's inbox", isOwner, "select 1 from notifications")

	readable, listed := 0, 0
	for name, p := range projects {
		if e := inProject(a.who, name); e["project.read"] && !p.deleted {
			readable++
			listed++
		} else if e["project.delete"] && p.deleted {
			listed++
		}
	}
	a.counts("search", readable, "select 1 from app.search_tasks('secret'::tsquery, 100)")
	a.counts("list projects", listed, "select 1 from projects")

	for _, table := range []string{"roles", "workspace_members", "invitations", "projects", "project_members", "statuses", "task_types", "tasks", "task_aliases", "labels", "task_labels",
		"task_watchers", "comments", "task_links", "files", "custom_fields", "project_fields", "views", "events", "notifications", "notification_settings", "import_items",
		"webhook_deliveries", "workspace_counters"} {
		a.sees("read foreign "+table, false, "select 1 from %s where workspace_id = '%s'", table, two)
		asker{a.all, a.who, two}.sees("read "+table+" with the foreign workspace chosen", false, "select 1 from %s", table)
	}
}

func askAboutRoles(a asker) {
	may, me := inWorkspace(a.who), id(a.who)
	// Everybody who manages people may handle plain members and guests; for the rest one needs all that it contains.
	handles := func(role string, p permissions) bool { return role == "member" || role == "guest" || p.within(may) }
	byName := func(name string) (string, permissions) {
		if p, ok := ownWorkspaceRoles[name]; ok {
			return "", p
		}
		return name, workspaceRoles[name]
	}
	targets := slices.Sorted(maps.Keys(people))
	handlesPerson := func(target string) bool {
		if own := people[target].own; own != "" {
			return ownWorkspaceRoles[own].within(may)
		}
		return handles(people[target].role, inWorkspace(target))
	}
	for _, name := range append(slices.Sorted(maps.Keys(workspaceRoles)), slices.Sorted(maps.Keys(ownWorkspaceRoles))...) {
		gives := handles(byName(name))
		role, roleID := roleColumns(name, "member", ownWorkspaceRoles)
		for _, target := range targets {
			a.can("make "+target+" "+name, may["members.manage"] && gives && handlesPerson(target),
				"update workspace_members set role = '%s', role_id = %s where workspace_id = '%s' and user_id = '%s'", role, roleID, one, id(target))
		}
		if name == "admin" || name == "member" {
			a.can("invite as "+name, may["invitations.manage"] && gives,
				"insert into invitations (workspace_id, email, role, invited_by, expires_at) values ('%s', 'a@x.test', '%s', '%s', now())", one, name, me)
		}
	}
	a.can("prolong the invitation of an admin", may["invitations.manage"] && handles("admin", workspaceRoles["admin"]), "update invitations set expires_at = now() where id = '%s'", id("invitation one"))
	a.can("cancel the invitation of an admin", may["invitations.manage"], "update invitations set cancelled_at = now() where id = '%s'", id("invitation one"))
	for _, target := range targets {
		a.can("remove "+target, may["members.manage"] && handlesPerson(target),
			"update workspace_members set removed_at = now() where workspace_id = '%s' and user_id = '%s'", one, id(target))
	}
	for _, name := range []string{"open", "priv"} {
		e := inProject(a.who, name)
		a.can("prolong the invitation of a manager to "+name, may["invitations.manage"] && e["project.members"] && projectRoles["manager"].within(e),
			"update invitations set expires_at = now() where id = '%s'", id("invitation "+name))
		for _, role := range slices.Sorted(maps.Keys(projectRoles)) {
			a.can("invite a guest to "+name+" as "+role, may["invitations.manage"] && e["project.members"] && projectRoles[role].within(e),
				`insert into invitations (workspace_id, email, role, project_id, project_role, invited_by, expires_at)
				values ('%s', 'a@x.test', 'guest', '%s', '%s', '%s', now())`, one, id(name), role, me)
		}
	}

	add := "insert into roles (workspace_id, scope, name, permissions) values ('%s', '%s', 'n', %s)"
	pool := slices.Sorted(maps.Keys(workspaceRoles["admin"]))
	random := rand.New(rand.NewPCG(7, uint64(len(a.who)))) // the same choice in every run
	for range 12 {
		p := grants("workspace.read", "members.read")
		for range random.IntN(7) {
			p[pool[random.IntN(len(pool))]] = true
		}
		a.can("make a role with "+p.sql(), may["roles.manage"] && p.within(may), add, one, "workspace", p.sql())
		for _, name := range []string{"personnel", "rolemaker"} {
			a.can("turn "+name+" into "+p.sql(), may["roles.manage"] && p.within(may) && ownWorkspaceRoles[name].within(may),
				"update roles set permissions = %s where id = '%s'", p.sql(), id("role "+name))
		}
	}
	a.can("make a role with a right of owners", false, add, one, "workspace", grants("workspace.read", "owners.manage").sql())
	a.can("make a role for projects", may["roles.manage"] && may["projects.manage_open"] && may["projects.join"], add, one, "project", grants("project.read").sql())
	a.can("delete a role in use", false, "delete from roles where id = '%s'", id("role auditor"))
	a.can("give a project's role in the workspace", false, "update workspace_members set role = 'member', role_id = '%s' where user_id = '%s'", id("role requester"), id("member"))
}

// askOutsiders asks for people who do not belong to the workspace, and for a request without person or workspace.
func askOutsiders(all *[]question) {
	for _, a := range []asker{{all, "gone", one}, {all, "other", one}, {all, "", one}, {all, "owner", ""}} {
		for _, table := range []string{"roles", "workspace_members", "projects", "tasks", "comments", "files", "events", "labels", "views", "webhook_deliveries", "workspace_counters", "people"} {
			a.sees("read "+table+" from outside", false, "select 1 from %s", table)
		}
	}
	asker{all, "gone", one}.sees("see the workspace after removal", false, "select 1 from workspaces")
	asker{all, "other", one}.counts("see workspaces", 1, "select 1 from workspaces")
	asker{all, "mixed", one}.sees("have rights through a role of the wrong kind", false, "select 1 where cardinality(app.my_permissions()) > 0")
}

// askOtherRoles tries what the three roles of the server itself must not do.
func askOtherRoles(all *[]question) {
	ask := func(role, want string, statements ...string) {
		for _, sql := range statements {
			q := question{what: role + ": " + sql, sql: sql, want: want, role: role}
			if role == "taskpro_app" {
				q.who, q.workspace = "owner", one
			}
			*all = append(*all, q)
		}
	}
	ask("taskpro_auth", "no", "update tasks set title = 'x'", "select 1 from tasks", "select 1 from comments", "delete from events", "create table x (i int)")
	ask("taskpro_auth", "ok", fmt.Sprintf("update workspace_members set role = 'owner' where workspace_id = '%s' and user_id = '%s'", one, id("member")))
	ask("taskpro_worker", "no", "select password_hash from auth.users", "delete from events where is_audit", "update events set kind = 'x'",
		"select secret_sealed from auth.totp", "update auth.users set name = 'x'", "create table x (i int)")
	ask("taskpro_worker", "ok", "update events set ip = null", "delete from events where not is_audit")
	ask("taskpro_app", "no", "create table x (i int)", "create function x() returns int language sql as 'select 1'", "alter table tasks disable row level security",
		"truncate events", "copy (select 1) to program 'id'", "set role taskpro_auth", "drop policy app_read on tasks", "select app.workspace_sizes()")
}
