package db_test

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// TestRights must notice a damaged rule. Each of these is damaged alone.
func TestDamagedRulesAreNoticed(t *testing.T) {
	t.Parallel()
	migrations := map[string]string{}
	files, err := fs.Glob(db.Migrations(), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		source, err := fs.ReadFile(db.Migrations(), file)
		if err != nil {
			t.Fatal(err)
		}
		migrations[file] = string(source)
	}
	questions := rightsQuestions()
	for i, d := range []struct{ name, old, new string }{
		{"commenter may edit tasks", "when 'commenter'   then array['project.read',", "when 'commenter'   then array['project.read', 'tasks.edit',"},
		{"guests get open projects", "p.visibility <> 'workspace' or m.role = 'guest'", "p.visibility <> 'workspace'"},
		{"private projects open to all", "p.visibility <> 'workspace' or m.role = 'guest'", "m.role = 'guest'"},
		{"archived projects can be changed", "not a.deleted and (include_archived or not a.archived)", "not a.deleted"},
		{"removed people stay", "    where m.user_id = (select app.user_id()) and m.removed_at is null", "    where m.user_id = (select app.user_id())"},
		{"any own role may be given", "where r.id = may_give.role_id and", "where true or r.id = may_give.role_id and"},
		{"any fixed role may be given", "when role_id is null then app.fixed_role(role) <@ app.my_permissions()", "when role_id is null then true"},
		{"any project role may be given", "case when role_id is null then app.fixed_role(role) <@ a.permissions", "case when role_id is null then true"},
		{"own roles may contain anything", "case scope when 'workspace' then permissions <@ (select app.my_permissions())", "case scope when 'workspace' then true"},
		{"editors may use the bin", "and bool_or(project_id <> all ((select app.projects_with('tasks.delete'))::uuid[]))", "and false"},
		{"managers may open private projects", "where a.project_id = new.id and 'project.members' = any (a.permissions) and", "where a.project_id = new.id and"},
		{"whoever manages people closes a project for administrators", "'manager' else old.default_role end", "old.default_role else old.default_role end"},
		{"guests read news about members", "when 'members' then (select app.is_full_member())", "when 'members' then true"},
		{"no rules for comments", "alter table comments              enable row level security;", ""},
		{"requests read passwords", "grant select on people to taskpro_app;", "grant select on people, auth.users to taskpro_app; grant usage on schema auth to taskpro_app;"},
		{"search ignores rights", "        and t.project_id = any ((select app.projects_with('project.read', true))::uuid[])\n        and (only_project is null or t.project_id = only_project)\n        and (only_category", "        and (only_category"},
		{"comments as another person", "with check (author_id = (select app.user_id()) and", "with check ("},
		{"people give themselves more by opening a project", "(new.visibility = 'private' or app.fixed_role(new.default_role) <@ a.permissions)", "true"},
		{"history can be changed", "grant select (workspace_id, seq, created_at,",
			"grant update on events to taskpro_app; create policy oops on events for update to taskpro_app using (true); grant select (workspace_id, seq, created_at,"},
		{"project roles count in the workspace", "and r.id = m.role_id and r.scope = 'workspace'", "and r.id = m.role_id"},
		{"everybody exports the audit log", "else workspace_id = (select app.workspace_id()) and (select app.can('audit.read')) end", "else true end"},
		{"any open invitation may be prolonged", "cancelled_at is not null or app.may_give(role, null)", "true or app.may_give(role, null)"},
		{"private views open to the project", "or (shared and case", "or (true and case"},
		{"anybody changes what everybody may do", "new.visibility is distinct from old.visibility or new.default_role is distinct from old.default_role", "new.visibility is distinct from old.visibility"},
		{"addresses for everybody but guests", "and (select app.can('members.read')) then u.email", "and (select app.is_full_member()) then u.email"},
		{"tasks in the name of others", "with check (created_by = (select app.user_id()) and project_id", "with check (project_id"},
		{"somebody who left is put back", "using (removed_at is null and workspace_id", "using (workspace_id"},
		{"anybody saves views", " and (select app.can('views.own')))\n  with check", ")\n  with check"},
		{"exports of others", "for all to taskpro_app                      -- who loses the right loses the finished file too\n  using (user_id = (select app.user_id())",
			"for all to taskpro_app\n  using (true"},
		{"stored answers of others", "on idempotency_keys for all to taskpro_app\n  using (user_id = (select app.user_id()))", "on idempotency_keys for all to taskpro_app\n  using (true)"},
		{"guests invited with any role", "or app.may_give_in(project_id, project_role, null)", "or true"},
	} {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			damaged, found := fstest.MapFS{}, false
			for _, file := range slices.Backward(files) { // a later migration can replace a rule
				source := migrations[file]
				if !found && strings.Contains(source, d.old) {
					source, found = strings.Replace(source, d.old, d.new, 1), true
				}
				damaged[file] = &fstest.MapFile{Data: []byte(source)}
			}
			if !found {
				t.Fatal("the rule to damage is not there any more; adapt this test")
			}
			url := dbtest.New(t, fmt.Sprintf("damaged_%d", i), damaged)
			dbtest.Fill(t, url)
			if _, differences := askRights(t, url, questions); len(differences) == 0 {
				t.Error("TestRights does not notice this")
			}
		})
	}
}
