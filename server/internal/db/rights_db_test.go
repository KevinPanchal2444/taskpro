package db_test

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// Short names for the test world, because the questions use them in every line.
var (
	id, one, two                      = dbtest.ID, dbtest.One, dbtest.Two
	people, projects                  = dbtest.People, dbtest.Projects
	workspaceRoles, ownWorkspaceRoles = dbtest.WorkspaceRoles, dbtest.OwnWorkspaceRoles
	projectRoles, ownProjectRoles     = dbtest.ProjectRoles, dbtest.OwnProjectRoles
	inWorkspace, inProject            = dbtest.InWorkspace, dbtest.InProject
	grants, projectRole, roleColumns  = dbtest.Grants, dbtest.ProjectRole, dbtest.RoleColumns
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// Search goes around the rules, so it is asked by itself: everybody finds exactly the tasks that they can open, also with a
// filter, and neither tasks in the bin nor their comments.
func TestRightsOfSearch(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "rights_search", db.Migrations())
	dbtest.Fill(t, url)
	if _, err := dbtest.Connect(t, url).Exec(t.Context(), `insert into comments (workspace_id, project_id, task_id, author_id, body) select workspace_id, project_id, id, created_by, 'secret' from tasks where title = 'second';
		update tasks set description = 'secret', deleted_at = now() where title = 'second'`); err != nil {
		t.Fatal(err)
	}
	const secret, word = "select 1 from app.search_tasks('secret', 100, null, null, null) f", "select 1 from app.search_tasks('word', 100, null, null, null) f" // in titles, and in comments
	var all []question
	for _, who := range slices.Sorted(maps.Keys(people)) {
		a, readable := asker{&all, who, one}, 0
		for _, name := range slices.Sorted(maps.Keys(projects)) {
			reads := inProject(who, name)["project.read"] && !projects[name].Deleted
			if reads {
				readable++
			}
			a.sees("find a title in "+name, reads, secret+" where task_id = '%s' and comment_id is null", id("t"+name))
			a.sees("find a comment in "+name, reads, word+" where task_id = '%s' and comment_id = '%s'", id("t"+name), id("c"+name))
			a.sees("find by project in "+name, reads, "select 1 from app.search_tasks('secret', 100, '%s', 'todo', null)", id(name))
		}
		a.counts("titles", readable, secret)
		a.counts("comments", readable, word)
	}
	for _, a := range []asker{{&all, "gone", one}, {&all, "other", one}, {&all, "", one}, {&all, "owner", ""}, {&all, "owner", two}} {
		a.sees("search from outside", false, secret)
	}
	asker{&all, "both", two}.counts("search in the other workspace", 1, secret)
	_, differences := askRights(t, url, all)
	for _, d := range differences {
		t.Error(d)
	}
}

// The database allows each kind of person exactly what access/permissions.json says.
func TestRights(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "rights", db.Migrations())
	dbtest.Fill(t, url)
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
		switch {
		case answers[i] == "0", strings.HasPrefix(answers[i], "E42501 "), answers[i] == "E23514 a workspace needs an owner":
			got = "no"
		case strings.HasPrefix(answers[i], "E"):
			got = "a mistake in the question" // or a rule that let something through which then failed for another reason
		default:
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

// touches asks for the exact number of rows that a statement changes.
func (a asker) touches(what string, want int, sql string) {
	*a.all = append(*a.all, question{what, a.who, a.workspace, sql, fmt.Sprint(want), false, "taskpro_app"})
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
	read := func(permission string) bool { return may[permission] && !p.Deleted }
	change := func(permission string) bool { return read(permission) && !p.Archived }
	task, other, status := id("t"+name), id("u"+name), id("s"+name)
	isOwner := a.who == "owner" // wrote the comment, the file and the view
	restores := p.Deleted && may["project.delete"]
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
			do("move a task to "+target, change("tasks.edit") && inProject(a.who, target)["tasks.create"] && !there.Archived && !there.Deleted,
				"update tasks set project_id = '%s', number = 99, status_id = '%s', parent_id = null where id = '%s'", id(target), id("s"+target), task)
			do("move a task to "+target+" and into the bin", change("tasks.delete") && grants("tasks.create", "tasks.delete").Within(inProject(a.who, target)) && !there.Archived && !there.Deleted,
				"update tasks set project_id = '%s', number = 99, status_id = '%s', parent_id = null, deleted_at = now() where id = '%s'", id(target), id("s"+target), task)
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
	do("remove a link", change("tasks.edit"), "delete from task_links where from_project_id = '%s' and to_project_id = '%[1]s'", pid)
	do("take a label off", change("tasks.edit"), "delete from task_labels where task_id = '%s'", task)
	watches := isOwner || a.who == "both" && (name == "open" || name == "arch")
	do("stop watching", watches && change("project.read"), "update task_watchers set stopped = true where task_id = '%s' and user_id = '%s'", task, me)
	do("watch a task", change("project.read"), "insert into task_watchers (workspace_id, project_id, task_id, user_id) values ('%s', '%s', '%s', '%s')", one, pid, other, me)

	comment := "insert into comments (workspace_id, project_id, task_id, author_id, body) values ('%s', '%s', '%s', '%s', 'hi') returning id"
	do("comment", change("comments.write"), comment, one, pid, task, me)
	do("comment as another person", false, comment, one, pid, task, id("gone"))
	do("delete the owner's comment", change("comments.moderate") || isOwner && change("comments.write"), "delete from comments where id = '%s'", id("c"+name))
	do("change the owner's comment", isOwner && change("comments.write"), "update comments set body = 'z' where id = '%s'", id("c"+name))
	do("attach a file", change("files.write"), `insert into files (workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key)
		values ('%s', '%s', '%s', '%s', 'b', 'text/plain', 1, sha256('b'), 'k')`, one, pid, task, me)
	do("remove the owner's file", change("comments.moderate") || isOwner && change("files.write"), "update files set deleted_at = now() where id = '%s'", id("f"+name))

	do("rename", change("project.manage"), "update projects set name = 'q' where id = '%s'", pid)
	do("describe", change("project.manage"), "update projects set description = 'q' where id = '%s'", pid)
	do("archive or not", read("project.manage"), "update projects set archived_at = case when archived_at is null then now() end where id = '%s'", pid)
	// Opening a project gives its default role to everybody, so also to the one who opens it.
	opens := func(role string) bool { return change("project.members") && projectRoles[role].Within(may) }
	// Closing it takes from the administrators what a manager has, opening it gives them that, and a smaller default role takes
	// from everybody.
	takes := func() bool { return p.Visibility == "private" || opens(p.DefaultRole) }
	do("change who sees it", change("project.members") && opens("manager"), "update projects set visibility = case visibility when 'private' then 'workspace' else 'private' end where id = '%s'", pid)
	becomes := "viewer"
	if p.DefaultRole == "viewer" {
		becomes = "commenter"
	}
	if !p.Deleted { // the deleted one is open to contributors, so that nothing would change
		do("open it to contributors", opens("contributor") && (p.Visibility == "private" && opens("manager") || p.Visibility == "workspace" && takes()), "update projects set visibility = 'workspace', default_role = 'contributor' where id = '%s'", pid)
	}
	do("change what everybody may do", change("project.members") && (p.Visibility == "private" || opens(becomes) && takes()), "update projects set default_role = case default_role when 'viewer' then 'commenter' else 'viewer' end where id = '%s'", pid)
	do("delete the project", may["project.delete"], "update projects set deleted_at = now() where id = '%s'", pid)
	do("change the key", false, "update projects set key = 'ZZ' where id = '%s'", pid)
	if p.Deleted {
		do("restore", restores, "update projects set deleted_at = null where id = '%s'", pid)
	}
	if p.Archived {
		do("take out of the archive and rename", false, "update projects set archived_at = null, name = 'q' where id = '%s'", pid)
		do("delete the project and rename", false, "update projects set deleted_at = now(), name = 'q' where id = '%s'", pid)
		do("archive again", false, "update projects set archived_at = now() - interval '1 day' where id = '%s'", pid)
		do("take out of the archive", read("project.manage"), "update projects set archived_at = null where id = '%s'", pid)
	}
	do("add a status", change("project.manage"), "insert into statuses (workspace_id, project_id, name, category, color, position) values ('%s', '%s', 'N', 'todo', 'red', 9)", one, pid)
	do("rename a status", change("project.manage"), "update statuses set name = 'N' where id = '%s'", status)
	do("delete a status", change("project.manage"), "delete from statuses where id = '%s'", id("d"+name))
	do("use a field", change("project.manage"), "insert into project_fields (workspace_id, project_id, field_id, position) values ('%s', '%s', '%s', 2)", one, pid, id("spare field one"))
	do("require a field", change("project.manage"), "update project_fields set required = true where project_id = '%s'", pid)
	do("stop using a field", change("project.manage"), "delete from project_fields where project_id = '%s'", pid)
	do("change a webhook", change("project.manage"), "update webhooks set enabled = false where project_id = '%s'", pid)
	do("delete a webhook", change("project.manage"), "delete from webhooks where project_id = '%s'", pid)
	do("send a delivery again", change("project.manage"), "update webhook_deliveries set state = 'waiting' where webhook_id = '%s'", id("h"+name))
	do("change a view", isOwner && change("project.read"), "update views set name = 'z' where project_id = '%s' and owner_id = '%s'", pid, me)
	do("save a view", may["project.read"] && !p.Archived && !p.Deleted && inWorkspace(a.who)["views.own"],
		"insert into views (workspace_id, project_id, owner_id, name, layout, query) values ('%s', '%s', '%s', 'n', 'list', '{}')", one, pid, me)
	do("write an event", read("project.read") || restores, `insert into events (workspace_id, seq, kind, audience, project_id, actor_id, via)
		values ('%s', 900, 'x', 'project', '%s', '%s', 'web')`, one, pid, me)
	do("take a task number", change("tasks.create"), "select app.take_task_numbers('%s', 1)", pid)
	do("take no task number", false, "select app.take_task_numbers('%s', 0)", pid)
	do("take very many task numbers", false, "select app.take_task_numbers('%s', 1001)", pid)
	do("add a webhook as another person", false, `insert into webhooks (workspace_id, project_id, url, secret_sealed, event_kinds, created_by)
		values ('%s', '%s', 'https://y.test', 'x', array['a'], '%s')`, one, pid, id("gone"))
	do("add a webhook", change("project.manage"), `insert into webhooks (workspace_id, project_id, url, secret_sealed, event_kinds, created_by)
		values ('%s', '%s', 'https://y.test', 'x', array['a'], '%s')`, one, pid, me)
	do("export", read("project.export"), "insert into exports (workspace_id, user_id, kind, project_id) values ('%s', '%s', 'project', '%s')", one, me, pid)
	do("add somebody who left the workspace", false, "insert into project_members (workspace_id, project_id, user_id, role) values ('%s', '%s', '%s', 'viewer')", one, pid, id("gone"))

	roles := append(slices.Sorted(maps.Keys(projectRoles)), slices.Sorted(maps.Keys(ownProjectRoles))...)
	for _, role := range roles {
		gives := change("project.members") && projectRole(role).Within(may)
		column, roleID := roleColumns(role, "viewer", ownProjectRoles)
		do("add somebody as "+role, gives, "insert into project_members (workspace_id, project_id, user_id, role, role_id) values ('%s', '%s', '%s', '%s', %s)",
			one, pid, id("member2"), column, roleID)
		for target, now := range p.Members {
			do("change "+target+" to "+role, gives && projectRole(now).Within(may),
				"update project_members set role = '%s', role_id = %s where project_id = '%s' and user_id = '%s'", column, roleID, pid, id(target))
		}
	}
	for target, now := range p.Members {
		do("take out "+target, target == a.who && read("project.read") || change("project.members") && projectRole(now).Within(may),
			"delete from project_members where project_id = '%s' and user_id = '%s'", pid, id(target))
	}
}

func askAboutWorkspace(a asker) {
	may, me := inWorkspace(a.who), id(a.who)
	full, isOwner := people[a.who].Role != "guest", a.who == "owner"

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
	private := 0
	if may["projects.join"] {
		private = 2 // priv and attic
	}
	a.counts("list private projects", private, "select 1 from app.private_projects()")
	a.can("join a private project", may["projects.join"], "select app.join_project('%s')", id("priv"))
	a.can("add a webhook", may["webhooks.manage"], "insert into webhooks (workspace_id, url, secret_sealed, event_kinds, created_by) values ('%s', 'https://y.test', 'x', array['a'], '%s')", one, me)
	a.sees("read the secret of a webhook", false, "select secret_sealed from webhooks")

	a.sees("read a webhook of the workspace", may["webhooks.manage"], "select id from webhooks where project_id is null")
	a.can("change a webhook of the workspace", may["webhooks.manage"], "update webhooks set enabled = false where project_id is null")
	a.can("delete a webhook of the workspace", may["webhooks.manage"], "delete from webhooks where project_id is null")
	a.sees("see a file without a task", isOwner, "select 1 from files where project_id is null")
	a.can("remove a file without a task", isOwner, "update files set deleted_at = now() where project_id is null")
	a.can("rename a field", may["fields.manage"], "update custom_fields set name = 'k' where id = '%s'", id("field one"))
	a.can("rename a type", may["types.manage"], "update task_types set name = 'k' where id = '%s'", id("type one"))
	a.can("delete a role", may["roles.manage"], "delete from roles where id = '%s'", id("role spare"))

	projectRoles := may["roles.manage"] && may["projects.manage_open"] && may["projects.join"]
	a.can("replace a role in projects", projectRoles, "select app.replace_project_role('%s', 'viewer', null)", id("role requester"))
	a.can("replace it with a role for the workspace", false, "select app.replace_project_role('%s', 'viewer', '%s')", id("role requester"), id("role auditor"))
	a.can("replace a role of another workspace", false, "select app.replace_project_role('%s', 'viewer', null)", id("role theirs"))
	a.sees("learn who has a role", may["roles.manage"], "select 1 from app.role_holders('%s')", id("role auditor"))
	a.sees("learn who has a role in projects", projectRoles, "select 1 from app.role_holders('%s')", id("role people"))
	a.sees("learn how often a role is used", may["roles.manage"], "select 1 from app.role_use() where role_id = '%s'", id("role auditor"))
	a.sees("learn how often a role is used in projects", projectRoles, "select 1 from app.role_use() where role_id = '%s'", id("role people"))

	a.can("import", may["imports.run"], "insert into imports (workspace_id, source, created_by) values ('%s', 'csv', '%s')", one, me)
	a.can("import as another person", false, "insert into imports (workspace_id, source, created_by) values ('%s', 'csv', '%s')", one, id("gone"))
	a.can("cancel an import", isOwner, "update imports set state = 'cancelled'")
	a.sees("see imports", isOwner, "select id from imports")
	a.sees("see what was imported", isOwner, "select 1 from import_items")
	export := "insert into exports (workspace_id, user_id, kind) values (%s, '%s', '%s')"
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
	a.can("set the counter of events", false, "update workspace_counters set last_seq = 1000000")
	number := "select app.next_event_number('%s', %d)"
	a.can("take the next number", true, number, one, 1)
	a.can("take no number", false, number, one, 0)
	a.can("take very many numbers", false, number, one, 1001)
	a.can("take a number of the foreign workspace", false, number, two, 1)
	settings := "insert into notification_settings (workspace_id, user_id, settings) values ('%s', '%s', '{}') on conflict (workspace_id, user_id) do update set settings = '{}'"
	a.can("choose one's notifications", true, settings, one, me)
	a.can("choose another person's notifications", false, settings, one, id("gone"))
	a.can("change the owner's notifications", isOwner, "update notification_settings set settings = '{}'")
	a.can("delete the owner's notifications", isOwner, "delete from notification_settings")
	a.can("read a message", isOwner, "update notifications set read_at = now() where id = '%s'", id("nopen"))
	a.sees("find the workspace of a message", isOwner, "select 1 where app.notification_workspace('%s') is not null", id("nopen"))
	stored := "insert into idempotency_keys (user_id, key, request_hash) values ('%s', 'key-12345678', 'x')"
	a.can("store an answer", true, stored, me)
	a.can("store an answer for another person", false, stored, id("gone"))
	a.can("change a stored answer", isOwner, "update idempotency_keys set response_status = 200")
	a.can("delete a stored answer", isOwner, "delete from idempotency_keys")
	a.can("change one's own view", isOwner, "update views set name = 'z' where project_id is null and owner_id = '%s'", me)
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
	a.sees("read another person's settings", isOwner, "select 1 from notification_settings")
	a.sees("read another person's export", isOwner, "select 1 from exports")
	a.sees("read another person's stored answers", isOwner, "select 1 from idempotency_keys")
	a.sees("read stored answers from the foreign workspace", false, "select 1 from idempotency_keys where key like 'key-two-%%'")

	readable, listed := 0, 0
	for name, p := range projects {
		if e := inProject(a.who, name); e["project.read"] && !p.Deleted {
			readable++
			listed++
		} else if e["project.delete"] && p.Deleted {
			listed++
		}
	}
	a.sees("read the extra fields", full || readable > 0, "select 1 from custom_fields")
	for _, table := range []string{"task_types", "roles", "workspace_counters"} {
		a.sees("read "+table, true, "select 1 from %s", table)
	}
	bothEnds := inProject(a.who, "open")["project.read"] && inProject(a.who, "priv")["project.read"]
	a.sees("read a link between two projects", bothEnds, "select 1 from task_links where from_project_id <> to_project_id")
	a.sees("learn from the visible end that there is one", bothEnds, "select 1 from events where seq = 54")
	a.sees("learn from the other end that there is one", bothEnds, "select 1 from events where seq = 55")
	removes := 0
	for name, p := range projects {
		if inProject(a.who, name)["tasks.edit"] && !p.Archived && !p.Deleted {
			removes++
		}
	}
	if bothEnds && (inProject(a.who, "open")["tasks.edit"] || inProject(a.who, "priv")["tasks.edit"]) {
		removes++
	}
	// Without a condition PostgreSQL does not ask the rule for reading as well.
	a.touches("remove all links", removes, "delete from task_links")
	if a.who == "both" || a.who == "guest" { // they manage nobody, so these are their own rows
		memberships, watched := 0, 0
		for name, p := range projects {
			if p.Members[a.who] != "" && !p.Deleted {
				memberships++
			}
			if a.who == "both" && name == "open" {
				watched++
			}
		}
		a.touches("leave all projects", memberships, "delete from project_members")
		a.touches("stop watching everything", watched, "update task_watchers set stopped = true")
	}
	a.counts("search", readable, "select 1 from app.search_tasks('secret', 100, null, null, null)")
	a.counts("list projects", listed, "select 1 from projects")

	for _, table := range []string{"roles", "workspace_members", "invitations", "projects", "project_members", "statuses", "task_types", "tasks", "task_aliases", "labels", "task_labels",
		"task_watchers", "comments", "task_links", "files", "custom_fields", "project_fields", "views", "events", "notifications", "notification_settings", "import_items",
		"webhook_deliveries", "workspace_counters", "exports"} {
		a.sees("read foreign "+table, false, "select 1 from %s where workspace_id = '%s'", table, two)
		personal := table == "notifications" || table == "notification_settings" || table == "exports" || table == "import_items"
		asker{a.all, a.who, two}.sees("read "+table+" with the foreign workspace chosen", a.who == "both" && !personal, "select 1 from %s", table)
	}
}

func askAboutRoles(a asker) {
	may, me := inWorkspace(a.who), id(a.who)
	// Everybody who manages people may handle plain members and guests; for the rest one needs all that it contains.
	handles := func(role string, p dbtest.Permissions) bool {
		return role == "member" || role == "guest" || p.Within(may)
	}
	byName := func(name string) (string, dbtest.Permissions) {
		if p, ok := ownWorkspaceRoles[name]; ok {
			return "", p
		}
		return name, workspaceRoles[name]
	}
	targets := slices.Sorted(maps.Keys(people))
	handlesPerson := func(target string) bool {
		if own := people[target].Own; own != "" {
			return ownWorkspaceRoles[own].Within(may)
		}
		return handles(people[target].Role, inWorkspace(target))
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
		a.can("prolong the invitation of a manager to "+name, may["invitations.manage"] && e["project.members"] && projectRoles["manager"].Within(e),
			"update invitations set expires_at = now() where id = '%s'", id("invitation "+name))
		for _, role := range slices.Sorted(maps.Keys(projectRoles)) {
			a.can("invite a guest to "+name+" as "+role, may["invitations.manage"] && e["project.members"] && projectRoles[role].Within(e),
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
		a.can("make a role with "+p.SQL(), may["roles.manage"] && p.Within(may), add, one, "workspace", p.SQL())
		for _, name := range []string{"personnel", "rolemaker"} {
			a.can("turn "+name+" into "+p.SQL(), may["roles.manage"] && p.Within(may) && ownWorkspaceRoles[name].Within(may),
				"update roles set permissions = %s where id = '%s'", p.SQL(), id("role "+name))
		}
	}
	a.can("make a role for projects", may["roles.manage"] && may["projects.manage_open"] && may["projects.join"], add, one, "project", grants("project.read").SQL())
	a.can("give a project's role in the workspace", false, "update workspace_members set role = 'member', role_id = '%s' where user_id = '%s'", id("role requester"), id("member"))
}

// askOutsiders asks for people who do not belong to the workspace, and for a request without person or workspace.
func askOutsiders(all *[]question) {
	for _, a := range []asker{{all, "gone", one}, {all, "other", one}, {all, "", one}, {all, "owner", ""}} {
		for _, table := range []string{"roles", "workspace_members", "projects", "tasks", "comments", "files", "events", "labels", "views", "webhook_deliveries", "workspace_counters", "people"} {
			a.sees("read "+table+" from outside", false, "select 1 from %s", table)
		}
	}
	for _, a := range []asker{{all, "gone", one}, {all, "other", one}, {all, "", one}, {all, "owner", ""}} {
		a.can("take a number from outside", false, "select app.next_event_number('%s', 1)", one)
	}
	for who, want := range map[string]bool{"other": true, "both": false} { // the owner, and a member who may not
		asker{all, who, dbtest.Three}.can("create a project where members may not", want, "select app.create_project('NEW', 'n', 'private', 'viewer', array['a', 'b', 'c'])")
	}
	asker{all, "gone", one}.sees("see the workspace after removal", false, "select 1 from workspaces")
	asker{all, "both", one}.counts("see workspaces", 3, "select 1 from workspaces")
	asker{all, "other", one}.counts("see workspaces", 2, "select 1 from workspaces")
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
	// Columns that the database or a job sets.
	for table, columns := range map[string]string{
		"tasks": "external_author created_at updated_at completed_at version deleted_by deleted_at", "comments": "external_author created_at edited_at",
		"events": "created_at", "files": "created_at deleted_at has_thumbnail", "exports": "state storage_key created_at expires_at", "imports": "state total done failed created_at finished_at",
	} {
		for _, column := range strings.Fields(columns) {
			ask("taskpro_app", "no", fmt.Sprintf("select 1 where has_column_privilege('%s', '%s', 'insert')", table, column))
		}
	}
	ask("taskpro_app", "no", "select ip from events", "update comments set created_at = now()", "update comments set external_author = 'x'", "update comments set edited_at = null",
		"update project_members set user_id = app.user_id()", "update project_members set project_id = project_id", "update project_members set created_at = now()")
	ask("taskpro_app", "no", "create table x (i int)", "create function x() returns int language sql as 'select 1'", "alter table tasks disable row level security",
		"truncate events", "copy (select 1) to program 'id'", "set role taskpro_auth", "drop policy app_read on tasks", "select app.workspace_sizes()")
}
