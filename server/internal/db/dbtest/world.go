package dbtest

import (
	"cmp"
	"context"
	"crypto/md5" // #nosec G501 -- makes ids for tests, protects nothing
	_ "embed"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
)

// The test world: three workspaces, a person for each role and one in all three workspaces, and projects of every kind. The expected answers of all tests
// about rights are worked out from it and access/permissions.json.

var (
	//go:embed testdata/probe.sql
	probeSQL string
	//go:embed testdata/rights.sql
	rightsSQL string
)

// Permissions is a set of names.
type Permissions map[string]bool

// Grants makes a set of these names.
func Grants(names ...string) Permissions {
	p := Permissions{}
	for _, n := range names {
		p[n] = true
	}
	return p
}

// Within tells whether all contains the whole set.
func (p Permissions) Within(all Permissions) bool {
	for n := range p {
		if !all[n] {
			return false
		}
	}
	return true
}

// SQL is the set as an array of PostgreSQL.
func (p Permissions) SQL() string {
	return "array['" + strings.Join(slices.Sorted(maps.Keys(p)), "','") + "']::text[]"
}

// Person is somebody in the workspace One.
type Person struct{ Role, Own string } // Own: name of an own role that replaces what a member may do

// Project is a project of the workspace One.
type Project struct {
	Visibility, DefaultRole string
	Archived, Deleted       bool
	Members                 map[string]string // person → fixed or own role
}

// Everything the expected answers are worked out from.
var (
	WorkspaceRoles, ProjectRoles = fixedRoles()

	OwnWorkspaceRoles = map[string]Permissions{
		"personnel": Grants("workspace.read", "members.read", "members.manage", "invitations.manage"),
		"auditor":   Grants("workspace.read", "members.read", "audit.read"),
		"rolemaker": Grants("workspace.read", "members.read", "members.manage", "roles.manage", "labels.create"),
		"newcomer":  Grants("workspace.read"),
		"opener":    Grants("workspace.read", "projects.manage_open"),
		"joiner":    Grants("workspace.read", "projects.join"),
	}
	OwnProjectRoles = map[string]Permissions{
		"requester": Grants("project.read", "comments.write", "tasks.create"),
		"people":    Grants("project.read", "comments.write", "project.members"),
		"editor":    Grants("project.read", "tasks.edit"),
		// Everything that a manager has, except who takes part.
		"settings": Grants("project.read", "comments.write", "files.write", "tasks.create", "tasks.edit", "tasks.delete", "tasks.purge", "comments.moderate", "project.export", "project.manage", "project.delete"),
	}
	People = map[string]Person{
		"owner": {Role: "owner"}, "owner2": {Role: "owner"}, "admin": {Role: "admin"}, "admin2": {Role: "admin"},
		"member": {Role: "member"}, "member2": {Role: "member"}, "guest": {Role: "guest"}, "guest2": {Role: "guest"},
		"pman": {Role: "member"}, "pcon": {Role: "member"}, "pcom": {Role: "member"}, "pview": {Role: "member"}, "gman": {Role: "guest"},
		"personnel": {"member", "personnel"}, "auditor": {"member", "auditor"}, "rolemaker": {"member", "rolemaker"}, "newcomer": {"member", "newcomer"},
		"opener": {"member", "opener"}, "joiner": {"member", "joiner"}, "both": {Role: "member"},
		"xrequester": {Role: "member"}, "xpeople": {Role: "member"}, "xeditor": {Role: "member"}, "xsettings": {Role: "member"},
	}
	Projects = map[string]Project{
		"open": {Visibility: "workspace", DefaultRole: "contributor", Members: map[string]string{"pman": "manager", "guest": "contributor", "xrequester": "requester"}},
		"look": {Visibility: "workspace", DefaultRole: "viewer", Members: map[string]string{"guest": "viewer", "xpeople": "people", "pcon": "contributor", "xsettings": "settings", "both": "commenter"}},
		"priv": {Visibility: "private", DefaultRole: "contributor", Members: map[string]string{"pman": "manager", "pcon": "contributor", "pcom": "commenter",
			"pview": "viewer", "gman": "manager", "guest": "commenter", "xrequester": "requester", "xpeople": "people", "xeditor": "editor"}},
		"arch":  {Visibility: "workspace", DefaultRole: "contributor", Archived: true, Members: map[string]string{"pman": "manager", "guest": "contributor"}},
		"attic": {Visibility: "private", DefaultRole: "contributor", Archived: true, Members: map[string]string{"pman": "manager", "pcon": "contributor", "guest": "viewer"}},
		"dele":  {Visibility: "workspace", DefaultRole: "contributor", Deleted: true, Members: map[string]string{"pman": "manager", "guest": "contributor"}},
	}
	// The workspace of these people, a foreign one, and one whose members may not create projects. "other" owns the last two;
	// "both" is an admin in Two and a member in Three.
	One, Two, Three = ID("one"), ID("two"), ID("three")
)

func fixedRoles() (workspace, project map[string]Permissions) {
	workspace, project = map[string]Permissions{}, map[string]Permissions{}
	fixed := access.All()
	for role, names := range fixed.Workspace {
		workspace[role] = Grants(slices.Concat(names, fixed.WorkspaceIfAllowed[role])...)
	}
	for role, names := range fixed.Project {
		project[role] = Grants(names...)
	}
	return workspace, project
}

// ID makes the id of a person, project or thing from its name. t.id in testdata/probe.sql does the same.
func ID(name string) string {
	return uuid.UUID(md5.Sum([]byte(name))).String() // #nosec G401
}

// InWorkspace is what somebody may do in the workspace One, apart from projects.
func InWorkspace(who string) Permissions {
	if p := People[who]; p.Own != "" {
		return OwnWorkspaceRoles[p.Own]
	}
	return WorkspaceRoles[People[who].Role]
}

// ProjectRole is what a fixed or own role allows in a project.
func ProjectRole(name string) Permissions {
	if p, ok := OwnProjectRoles[name]; ok {
		return p
	}
	return ProjectRoles[name]
}

// InProject is what somebody may do in a project while it is neither archived nor deleted.
func InProject(who, name string) Permissions {
	p, all := Projects[name], Permissions{}
	if role := p.Members[who]; role != "" {
		maps.Copy(all, ProjectRole(role))
	}
	is := access.All().InProjects[p.Visibility][cmp.Or(People[who].Role, "member")] // "mixed" is a member too
	switch {
	case is == "manager", is == "default" && InWorkspace(who)["projects.manage_open"]: // an own role can contain this
		maps.Copy(all, ProjectRoles["manager"])
	case is == "default":
		maps.Copy(all, ProjectRoles[p.DefaultRole])
	}
	return all
}

// Expected is what db.Tx.May must answer about somebody in the workspace One. The person is one of People, or "mixed",
// "gone" or "other". The project is one of Projects, any other name for one that is not there.
func Expected(who string, permission access.Permission, project string) error {
	if _, member := People[who]; !member && who != "mixed" {
		return access.ErrHidden
	}
	name := string(permission)
	if permission.Scope() == "workspace" {
		if InWorkspace(who)[name] {
			return nil
		}
		return access.ErrForbidden
	}
	p, exists := Projects[project]
	may := InProject(who, project)
	stays := name == "project.read" || name == "project.export" || name == "project.delete" // what an archived project still allows
	switch {
	case !exists, p.Deleted && !may["project.delete"], !p.Deleted && !may["project.read"]:
		return access.ErrHidden
	case may[name] && (!p.Archived || stays) && (!p.Deleted || name == "project.delete"):
		return nil
	}
	return access.ErrForbidden
}

// RoleColumns turns the name of a role into the columns role and role_id. Own roles stand on the base role.
func RoleColumns(name, base string, own map[string]Permissions) (role, roleID string) {
	if _, ok := own[name]; ok {
		return base, "'" + ID("role "+name) + "'"
	}
	return name, "null"
}

// Fill puts the test world into an empty database. Everything else in it stands in testdata/rights.sql.
func Fill(t *testing.T, url string) {
	t.Helper()
	var s strings.Builder
	add := func(format string, args ...any) { fmt.Fprintf(&s, format+";\n", args...) }
	for _, who := range append(slices.Sorted(maps.Keys(People)), "gone", "other", "mixed") {
		add("insert into auth.users (id, email, name, is_instance_admin) values ('%s', '%s@x.test', '%[2]s', %t)", ID(who), who, who == "other")
	}
	add("insert into auth.instance_settings default values")
	add("insert into workspaces (id, name, slug, members_create_projects) values ('%s', 'One', 'one', true), ('%s', 'Two', 'two', true), ('%s', 'Three', 'three', false)", One, Two, Three)
	add("insert into workspace_counters (workspace_id, last_seq) select id, 100 from workspaces")
	role := func(workspace, scope, name string, p Permissions) {
		add("insert into roles (id, workspace_id, scope, name, permissions) values ('%s', '%s', '%s', '%s', %s)", ID("role "+name), workspace, scope, name, p.SQL())
	}
	for name, p := range OwnWorkspaceRoles {
		role(One, "workspace", name, p)
	}
	for name, p := range OwnProjectRoles {
		role(One, "project", name, p)
	}
	role(Two, "workspace", "theirs", WorkspaceRoles["admin"])
	member := "insert into workspace_members (workspace_id, user_id, role, role_id, removed_at) values ('%s', '%s', '%s', %s, %s)"
	for who, p := range People {
		roleID := "null"
		if p.Own != "" {
			_, roleID = RoleColumns(p.Own, "member", OwnWorkspaceRoles)
		}
		add(member, One, ID(who), p.Role, roleID, "null")
	}
	add(member, One, ID("mixed"), "member", "'"+ID("role requester")+"'", "null") // a role for projects, given in the workspace
	add(member, One, ID("gone"), "admin", "null", "now()")
	add(member, Two, ID("other"), "owner", "null", "null")
	add(member, Two, ID("both"), "admin", "null", "null")
	add(member, Three, ID("other"), "owner", "null", "null")
	add(member, Three, ID("both"), "member", "null", "null")
	for i, name := range slices.Sorted(maps.Keys(Projects)) {
		p := Projects[name]
		add(`insert into projects (id, workspace_id, key, name, visibility, default_role, created_by, next_number, archived_at, deleted_at)
			values ('%s', '%s', 'PR%c', '%s', '%s', '%s', '%s', 3, case when %t then now() end, case when %t then now() end)`,
			ID(name), One, 'A'+i, name, p.Visibility, p.DefaultRole, ID("owner"), p.Archived, p.Deleted)
		for who, r := range p.Members {
			role, roleID := RoleColumns(r, "viewer", OwnProjectRoles)
			add("insert into project_members (workspace_id, project_id, user_id, role, role_id) values ('%s', '%s', '%s', '%s', %s)", One, ID(name), ID(who), role, roleID)
		}
	}
	add("insert into projects (id, workspace_id, key, name, visibility, default_role, created_by, next_number) values ('%s', '%s', 'PRA', 'theirs', 'workspace', 'contributor', '%[3]s', 3), ('%[4]s', '%[5]s', 'PRA', 'hush', 'private', 'contributor', '%[3]s', 3)",
		ID("theirs"), Two, ID("other"), ID("hush"), Three)
	add("insert into project_members (workspace_id, project_id, user_id, role) values ('%s', '%s', '%s', 'viewer')", Two, ID("theirs"), ID("both"))
	conn := Connect(t, url)
	for _, sql := range []string{probeSQL, s.String(), rightsSQL} {
		if _, err := conn.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
}
