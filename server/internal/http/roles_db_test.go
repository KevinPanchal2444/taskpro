package http

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

const rolesOf = inside + "%s/roles"

func roleBody(scope, name string, permissions []string) string {
	body, _ := json.Marshal(map[string]any{"scope": scope, "name": name, "permissions": permissions})
	return string(body)
}

func (b *browser) makeRole(scope, name string, permissions ...string) string {
	b.Helper()
	var made struct{ ID string }
	if err := json.Unmarshal(b.want("POST", fmt.Sprintf(rolesOf, dbtest.One), roleBody(scope, name, permissions), 200, `"id"`).Body.Bytes(), &made); err != nil {
		b.Fatal(err)
	}
	return made.ID
}

func TestOwnRoles(t *testing.T) {
	as, conn := world(t, "http_roles")
	in := inside + dbtest.One
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner, admin, member2 := as("owner"), as("admin"), as("member2")
	for body, want := range map[string]string{
		roleBody("workspace", " Administrator ", []string{"workspace.read"}):                         `422 {"field":"name","code":"reserved"`,
		roleBody("workspace", " ", []string{"workspace.read"}):                                       `422 {"field":"name","code":"invalid"`,
		roleBody("workspace", strings.Repeat("x", 41), []string{"workspace.read"}):                   `422 {"field":"name","code":"invalid"`,
		roleBody("workspace", "AUDITOR", []string{"workspace.read"}):                                 `409 {"field":"name","code":"taken"`,
		roleBody("workspace", "New", []string{}):                                                     `422 {"field":"permissions","code":"required","message":"This needs workspace.read`,
		roleBody("workspace", "New", []string{"workspace.read", "members.manage"}):                   `422 {"field":"permissions","code":"required","message":"This needs members.read`,
		roleBody("workspace", "New", []string{"workspace.read", "owners.manage"}):                    `422 {"field":"permissions","code":"invalid"`,
		roleBody("workspace", "New", []string{"workspace.read", "project.read"}):                     `422 {"field":"permissions","code":"invalid"`,
		roleBody("project", "New", []string{"project.read", "tasks.purge"}):                          `422 {"field":"permissions","code":"required","message":"This needs tasks.edit`,
		roleBody("instance", "New", []string{"workspace.read"}):                                      `422 "field":"scope"`,
		roleBody("workspace", "New", []string{"workspace.read", "public"}):                           `422 {"field":"permissions","code":"invalid"`,
		roleBody("project", "auditor", []string{"project.read", "project.read", "project.read"}):     `200 "id"`, // another kind, so the name is free
		roleBody("workspace", "Everything", access.All().Workspace["admin"]):                         `200 "id"`,
		roleBody("project", "Requester for all", []string{"tasks.create", "project.read", "\u0000"}): `422 `,
	} {
		status, part, _ := strings.Cut(want, " ")
		if a := admin.send("POST", in+"/roles", body); fmt.Sprint(a.Code) != status || !strings.Contains(a.Body.String(), part) {
			t.Errorf("%s: %d %s, want %s", body, a.Code, a.Body, want)
		}
	}

	// A role is given, counts with the next request, and can be replaced by a fixed one.
	role := owner.makeRole("workspace", "Hiring", "members.manage", "workspace.read", "members.read", "invitations.manage")
	wantEvents(t, conn, `owner role.created members audit 192.0.2.7 web {"name": "Hiring", "scope": "workspace", "permissions": ["workspace.read", "members.read", "invitations.manage", "members.manage"]}`)
	give := func(by *browser, who, body string, status int, part string) {
		t.Helper()
		by.want("PATCH", in+"/members/"+dbtest.ID(who), body, status, part)
	}
	give(owner, "member2", `{"role_id":"`+role+`"}`, 204, "")
	wantEvents(t, conn, `owner member.role_changed members audit 192.0.2.7 member2 web {"changes": {"role": ["member", "member"], "custom_role": [null, {"id": "`+role+`", "name": "Hiring"}]}}`, "owner access.changed person member2 web")
	member2.want("GET", in, "", 200, `"permissions":["workspace.read","members.read","invitations.manage","members.manage"]`)
	owner.want("GET", in+"/members?limit=200", "", 200, `"role":"member","custom_role":{"id":"`+role+`","name":"Hiring"}`)
	before := events(t, conn, 1)
	give(owner, "member2", `{"role_id":"`+role+`"}`, 204, "") // nothing changes, so nothing is written
	if events(t, conn, 1) != before {
		t.Error("an event without a change")
	}
	give(owner, "member2", `{}`, 422, `"field":"role","code":"required"`)
	give(owner, "member2", `{"role":"guest","role_id":"`+role+`"}`, 422, `"field":"role","code":"invalid"`)
	give(owner, "member2", `{"role_id":"`+dbtest.ID("role requester")+`"}`, 422, `"field":"role_id","code":"unknown"`) // for projects
	give(owner, "member2", `{"role_id":"`+dbtest.ID("role theirs")+`"}`, 422, `"field":"role_id","code":"unknown"`)    // of another workspace

	// Whoever has it may neither give more than it allows, nor touch somebody who has more, nor change roles.
	give(member2, "member", `{"role_id":"`+dbtest.ID("role auditor")+`"}`, 403, "")
	give(member2, "member", `{"role":"admin"}`, 403, "")
	give(member2, "auditor", `{"role":"guest"}`, 403, "")
	give(member2, "admin", `{"role":"guest"}`, 403, "")
	give(member2, "member", `{"role_id":"`+role+`"}`, 204, "")
	member2.want("PATCH", in+"/roles/"+role, `{"permissions":["workspace.read"]}`, 403, "")
	member2.want("POST", in+"/invitations", `{"emails":["one@x.test"],"role":"admin"}`, 403, "")
	member2.want("POST", in+"/invitations", `{"emails":["two@x.test"],"role":"member"}`, 200, "")

	// A changed role: those who have it load their rights again, and the invitations of those who lose something end.
	invitation := value[string](t, conn, "select id::text from invitations where email = 'two@x.test'")
	owner.want("PATCH", in+"/roles/"+role, `{"name":" Hiring 2 ","permissions":["workspace.read","members.read","invitations.manage","labels.create"]}`, 204, "")
	people := []string{"member", "member2"}
	slices.SortFunc(people, func(a, b string) int { return strings.Compare(dbtest.ID(a), dbtest.ID(b)) })
	got := strings.Split(events(t, conn, 4), "\n")
	slices.Sort(got[1:3])
	if want := []string{`owner role.updated members audit 192.0.2.7 web {"name": "Hiring 2", "added": ["labels.create"], "scope": "workspace", "removed": ["members.manage"], "old_name": "Hiring"}`,
		"owner access.changed person member web", "owner access.changed person member2 web", "owner invitation.cancelled admins audit 192.0.2.7 web"}; !slices.Equal(got, want) {
		t.Errorf("events: %q, want %q", got, want)
	}
	if value[bool](t, conn, "select cancelled_at is null from invitations where id = $1", invitation) {
		t.Error("the invitation is open")
	}
	owner.want("PATCH", in+"/roles/"+role, `{"name":"Hiring 2"}`, 204, "")
	owner.want("PATCH", in+"/roles/"+dbtest.ID("nothing"), `{"name":"x"}`, 404, "")
	owner.want("PATCH", in+"/roles/"+dbtest.ID("role theirs"), `{"name":"x"}`, 404, "")

	// Deleting needs somebody to take over. Who has left does not count.
	owner.want("GET", in+"/roles", "", 200, `"name":"Hiring 2","permissions":["workspace.read","members.read","labels.create","invitations.manage"],"may_change":true,"people":2,"projects":0`)
	as("guest").want("GET", in+"/roles", "", 200, `"may_change":false,"people":0,"projects":0`)
	member2.want("POST", in+"/leave", "", 204, "")
	owner.want("DELETE", in+"/roles/"+role, "", 409, `"code":"still_in_use","errors":[{"field":"move_to","code":"required","message":"People with this role: 1.`)
	for _, other := range []string{role, "owner", "manager", "x", dbtest.ID("role requester"), dbtest.ID("role theirs")} {
		owner.want("DELETE", in+"/roles/"+role+"?move_to="+other, "", 422, `"field":"move_to","code":"unknown"`)
	}
	owner.want("DELETE", in+"/roles/"+role+"?move_to="+dbtest.ID("role auditor"), "", 204, "")
	wantEvents(t, conn, `owner role.deleted members audit 192.0.2.7 web {"name": "Hiring 2", "scope": "workspace", "moved_to": {"role": "member", "custom_role": {"id": "`+dbtest.ID("role auditor")+`", "name": "auditor"}}}`,
		"owner access.changed person member web",
		`owner member.role_changed members audit 192.0.2.7 member web {"changes": {"role": ["member", "member"], "custom_role": [{"id": "`+role+`", "name": "Hiring 2"}, {"id": "`+dbtest.ID("role auditor")+`", "name": "auditor"}]}}`)
	// A role maker without the right over people cannot take the role from somebody, and nobody removes the branch they sit on.
	maker := owner.makeRole("workspace", "Maker", "workspace.read", "members.read", "roles.manage")
	exec("update workspace_members set role_id = $1 where user_id = $2", maker, dbtest.ID("pview"))
	spare := owner.makeRole("workspace", "Small", "workspace.read")
	exec("update workspace_members set role_id = $1 where user_id = $2", spare, dbtest.ID("pcom"))
	as("pview").want("DELETE", in+"/roles/"+spare+"?move_to=member", "", 403, "")
	as("rolemaker").want("DELETE", in+"/roles/"+dbtest.ID("role rolemaker")+"?move_to=member", "", 403, "")
	as("rolemaker").want("DELETE", in+"/roles/"+spare+"?move_to=admin", "", 403, "")
	as("rolemaker").want("DELETE", in+"/roles/"+spare+"?move_to=guest", "", 204, "")
	as("rolemaker").want("DELETE", in+"/roles/"+dbtest.ID("role auditor")+"?move_to=guest", "", 403, "")
	if n := value[int](t, conn, "select count(*) from workspace_members where role_id is not null and removed_at is not null"); n != 0 {
		t.Errorf("%d people took a role along", n)
	}
}

func TestOwnRolesInProjects(t *testing.T) {
	as, conn := world(t, "http_roles_projects")
	in := inside + dbtest.One
	owner, pman := as("owner"), as("pman")
	people := func(project, who string) string {
		return in + "/projects/" + dbtest.ID(project) + "/members/" + dbtest.ID(who)
	}
	role := owner.makeRole("project", "Helper", "project.read", "comments.write", "tasks.create")
	pman.want("PUT", people("priv", "member2"), `{"role_id":"`+role+`"}`, 204, "")
	given := `"custom_role": {"id": "` + role + `", "name": "Helper"}`
	wantEvents(t, conn, `pman project.member_added project audit 192.0.2.7 member2 web {"role": "viewer", `+given+`}`, "pman access.changed person member2 web")
	as("member2").want("GET", in+"/projects/"+dbtest.ID("priv"), "", 200, `"role":"viewer","creates_tasks":true`)
	as("member2").want("GET", in+"/projects/"+dbtest.ID("priv"), "", 200, `"permissions":["comments.write","project.read","tasks.create"]`)
	pman.want("GET", in+"/projects/"+dbtest.ID("priv")+"/members?limit=200", "", 200, `"role":"viewer","own_role":"viewer","custom_role":{"id":"`+role+`","name":"Helper"}`)
	pman.want("PUT", people("priv", "member2"), `{"role_id":"`+dbtest.ID("role auditor")+`"}`, 422, `"field":"role_id","code":"unknown"`)
	// xpeople manages people with project.read, comments.write and project.members, and gives no more than that.
	as("xpeople").want("PUT", people("priv", "member"), `{"role_id":"`+role+`"}`, 403, "")
	as("xpeople").want("PUT", people("priv", "member2"), `{"role":"viewer"}`, 403, "")
	as("xpeople").want("PUT", people("priv", "member"), `{"role_id":"`+dbtest.ID("role people")+`"}`, 204, "")
	// Who is manager everywhere because of an own role is shown as one.
	owner.want("GET", in+"/projects/"+dbtest.ID("look")+"/members?limit=200", "", 200, `"name":"opener","avatar":null,"role":"manager","own_role":null`)

	// The owner sees no private project. The answer says how many there are, and no name.
	a := owner.want("DELETE", in+"/roles/"+role+"?move_to=viewer", "", 409, `"errors":[{"field":"id","code":"hidden","message":"Projects in which this role is used and you do not manage people: 1.`)
	if strings.Contains(a.Body.String(), dbtest.ID("priv")) || strings.Contains(a.Body.String(), "priv") {
		t.Errorf("the answer names the project: %s", a.Body)
	}
	owner.want("GET", in+"/roles", "", 200, `"name":"Helper","permissions":["project.read","comments.write","tasks.create"],"may_change":true,"people":1,"projects":1`)
	as("rolemaker").want("GET", in+"/roles", "", 200, `"name":"Helper","permissions":["project.read","comments.write","tasks.create"],"may_change":false,"people":0,"projects":0`)
	as("rolemaker").want("PATCH", in+"/roles/"+role, `{"name":"Mine"}`, 403, "")
	as("rolemaker").want("DELETE", in+"/roles/"+role, "", 403, "")
	as("rolemaker").want("POST", in+"/roles", roleBody("project", "Mine", []string{"project.read"}), 403, "")
	// Who may change roles for projects, but manages people in a private one with less than the role allows, takes it from nobody.
	projects := owner.makeRole("workspace", "Projects", "workspace.read", "members.read", "roles.manage", "projects.manage_open", "projects.join")
	owner.want("PATCH", in+"/members/"+dbtest.ID("xpeople"), `{"role_id":"`+projects+`"}`, 204, "")
	as("xpeople").want("DELETE", in+"/roles/"+dbtest.ID("role requester")+"?move_to=viewer", "", 403, "")
	as("xpeople").want("DELETE", in+"/roles/"+dbtest.ID("role editor")+"?move_to=manager", "", 403, "")
	if n := value[int](t, conn, "select count(*) from project_members where role_id = any($1)", []string{dbtest.ID("role requester"), dbtest.ID("role editor")}); n != 3 {
		t.Errorf("%d people have the two roles, not 3", n)
	}
	// In an archived project and in a deleted one it is replaced too. A guest hears of it, although role.deleted is not for guests.
	owner.want("POST", in+"/projects/"+dbtest.ID("priv")+"/join", "", 204, "")
	for _, place := range [][2]string{{"arch", "guest"}, {"dele", "guest"}, {"open", "guest2"}} {
		if _, err := conn.Exec(t.Context(), `insert into project_members (workspace_id, project_id, user_id, role, role_id) values ($1, $2, $3, 'viewer', $4)
			on conflict (project_id, user_id) do update set role = 'viewer', role_id = $4`, dbtest.One, dbtest.ID(place[0]), dbtest.ID(place[1]), role); err != nil {
			t.Fatal(err)
		}
	}
	last := value[int64](t, conn, "select last_seq from workspace_counters where workspace_id = $1", dbtest.One)
	owner.want("DELETE", in+"/roles/"+role+"?move_to=commenter", "", 204, "")
	rows, _ := conn.Query(t.Context(), `select concat_ws(' ', kind, u.name, p.name) from events e left join auth.users u on u.id = person_id left join projects p on p.id = project_id
		where e.workspace_id = $1 and seq > $2`, dbtest.One, last)
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	slices.Sort(got)
	if want := []string{"access.changed guest", "access.changed guest2", "access.changed member2", "project.member_changed guest arch", "project.member_changed guest dele",
		"project.member_changed guest2 open", "project.member_changed member2 priv", "role.deleted"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("events: %q %v, want %q", got, err, want)
	}
	if n := value[int](t, conn, "select count(*) from project_members where role = 'commenter' and user_id = any($1)", []string{dbtest.ID("guest"), dbtest.ID("guest2"), dbtest.ID("member2")}); n != 5 { // guest was one in priv before
		t.Errorf("%d people are commenters now", n)
	}
}

// What somebody may do is the same in the answers of the API, in the database and in the explanation, whatever a role
// holds, and nobody gets more in any way.
func TestRandomRoles(t *testing.T) {
	as, conn := world(t, "http_roles_random")
	seed := uint64(time.Now().UnixNano()) // #nosec G115
	t.Logf("seed %d", seed)
	random := rand.New(rand.NewPCG(seed, 1)) // #nosec G404
	in, owner := inside+dbtest.One, as("owner")
	owner.want("POST", in+"/projects/"+dbtest.ID("priv")+"/join", "", 204, "")
	owner.want("POST", in+"/projects/"+dbtest.ID("attic")+"/join", "", 204, "")
	all := map[string][]string{"workspace": access.All().Workspace["owner"], "project": access.All().Project["manager"]}
	basis := map[string]string{"workspace": "workspace.read", "project": "project.read"}
	pick := func(scope string) (some []string) {
		chance := random.Float64()
		for _, p := range all[scope] {
			if p == basis[scope] && random.IntN(20) > 0 || random.Float64() < chance && (p != "owners.manage" && p != "workspace.delete" || random.IntN(5) == 0) {
				some = append(some, p)
			}
		}
		return some
	}
	// fits is what the checks of the table say, asked without the API.
	fits := func(scope string, permissions []string) bool {
		_, err := conn.Exec(t.Context(), "insert into roles (workspace_id, scope, name, permissions) values ($1, $2, 'trial', $3)", dbtest.Two, scope, permissions)
		if err == nil {
			_, _ = conn.Exec(t.Context(), "delete from roles where name = 'trial'")
		}
		return err == nil
	}
	permissionsOf := func(answer []byte) []string {
		var got struct{ Permissions []string }
		if err := json.Unmarshal(answer, &got); err != nil {
			t.Fatal(err)
		}
		slices.Sort(got.Permissions)
		return got.Permissions
	}
	sorted := func(list []string) []string { return slices.Compact(slices.Sorted(slices.Values(list))) }
	within := func(small, big []string) bool {
		return !slices.ContainsFunc(small, func(p string) bool { return !slices.Contains(big, p) })
	}
	inDatabase := func(who, sql string) map[string][]string {
		tx, err := conn.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tx.Exec(t.Context(), "select set_config('app.user_id', $1, true), set_config('app.workspace_id', $2, true)", dbtest.ID(who), dbtest.One); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(t.Context(), sql)
		if err != nil {
			t.Fatal(err)
		}
		found := map[string][]string{}
		for rows.Next() {
			var name string
			var permissions []string
			if err := rows.Scan(&name, &permissions); err != nil {
				t.Fatal(err)
			}
			found[name] = sorted(permissions)
		}
		return found
	}
	made := map[string][][2]any{} // scope → id and permissions
	refused, tried := 0, 0
	for i := 0; i < 200; i++ {
		scope := []string{"workspace", "project"}[i%2]
		permissions := pick(scope)
		a := owner.send("POST", in+"/roles", roleBody(scope, fmt.Sprint("Role ", i), permissions))
		if valid := fits(scope, permissions); valid != (a.Code == 200) || !valid && a.Code != 422 {
			t.Fatalf("%q: the database says %t, the API %d %s", permissions, valid, a.Code, a.Body)
		} else if !valid {
			refused++
			continue
		}
		if len(made[scope]) > 20 { // a workspace can have only so many
			old := made[scope][0][0].(string)
			owner.want("DELETE", in+"/roles/"+old+"?move_to="+map[string]string{"workspace": "member", "project": "viewer"}[scope], "", 204, "")
			made[scope] = made[scope][1:]
		}
		var role struct{ ID string }
		_ = json.Unmarshal(a.Body.Bytes(), &role)
		made[scope] = append(made[scope], [2]any{role.ID, permissions})
		if scope == "workspace" {
			owner.want("PATCH", in+"/members/"+dbtest.ID("member2"), `{"role_id":"`+role.ID+`"}`, 204, "")
			if got := permissionsOf(as("member2").want("GET", in, "", 200, "").Body.Bytes()); !slices.Equal(got, sorted(permissions)) {
				t.Errorf("the API says %q, the role %q", got, permissions)
			}
		} else {
			owner.want("PUT", in+"/projects/"+dbtest.ID("priv")+"/members/"+dbtest.ID("member2"), `{"role_id":"`+role.ID+`"}`, 204, "")
			if got := permissionsOf(as("member2").want("GET", in+"/projects/"+dbtest.ID("priv"), "", 200, "").Body.Bytes()); !slices.Equal(got, sorted(permissions)) {
				t.Errorf("the API says %q, the role in the project %q", got, permissions)
			}
		}
		// The page "what may this person do" against the two functions that decide.
		var explained struct {
			Workspace []struct{ Permissions []string }
			Projects  []struct {
				Name    string
				Reasons []struct{ Permissions []string }
			}
		}
		if err := json.Unmarshal(owner.want("GET", in+"/members/"+dbtest.ID("member2")+"/access?limit=200", "", 200, "").Body.Bytes(), &explained); err != nil {
			t.Fatal(err)
		}
		var may []string
		for _, r := range explained.Workspace {
			may = append(may, r.Permissions...)
		}
		if got := inDatabase("member2", "select '', app.my_permissions()")[""]; !slices.Equal(got, sorted(may)) {
			t.Errorf("explained %q, in the database %q", sorted(may), got)
		}
		where := inDatabase("member2", "select p.name, a.permissions from app.project_access() a join projects p on p.id = a.project_id where p.name in ('open', 'look', 'priv', 'arch', 'attic') and cardinality(a.permissions) > 0")
		for _, p := range explained.Projects {
			var may []string
			for _, r := range p.Reasons {
				may = append(may, r.Permissions...)
			}
			if !slices.Equal(where[p.Name], sorted(may)) {
				t.Errorf("in %s explained %q, in the database %q", p.Name, sorted(may), where[p.Name])
			}
			delete(where, p.Name)
		}
		if len(where) > 0 {
			t.Errorf("not explained: %v", where)
		}
		// Now this person tries to get and give more.
		if scope != "workspace" || len(made[scope]) < 3 {
			continue
		}
		mine := permissions
		other := made[scope][random.IntN(len(made[scope])-1)]
		theirs, wish := other[1].([]string), pick(scope)
		for !fits(scope, wish) {
			wish = pick(scope)
		}
		if _, err := conn.Exec(t.Context(), "update workspace_members set role_id = $1 where user_id = $2", other[0], dbtest.ID("member")); err != nil {
			t.Fatal(err)
		}
		manages, gives := slices.Contains(mine, "roles.manage"), slices.Contains(mine, "members.manage")
		me := as("member2")
		try := func(what string, allowed bool, method, path, body string) {
			t.Helper()
			tried++
			if a := me.send(method, in+path, body); allowed != (a.Code < 300) || !allowed && a.Code != 403 {
				t.Errorf("%s with %q, about %q and %q: %d %s, allowed %t", what, mine, theirs, wish, a.Code, a.Body, allowed)
			}
		}
		try("make a role", manages && within(wish, mine), "POST", "/roles", roleBody(scope, fmt.Sprint("Theirs ", i), wish))
		try("make a role for projects", manages && slices.Contains(mine, "projects.manage_open") && slices.Contains(mine, "projects.join"), "POST", "/roles", roleBody("project", fmt.Sprint("Theirs ", i), all["project"]))
		try("make somebody an admin", gives && within(access.All().Workspace["admin"], mine) && within(theirs, mine), "PATCH", "/members/"+dbtest.ID("member"), `{"role":"admin"}`)
		if _, err := conn.Exec(t.Context(), "update workspace_members set role = 'member', role_id = $1 where user_id = $2", other[0], dbtest.ID("member")); err != nil {
			t.Fatal(err)
		}
		try("give a role", gives && within(theirs, mine), "PATCH", "/members/"+dbtest.ID("member"), `{"role_id":"`+role.ID+`"}`)
		more := roleBody(scope, "", wish)
		more = `{` + more[strings.Index(more, `"permissions"`):]
		more = more[:strings.Index(more, "]")+1] + "}"
		if !slices.Equal(sorted(wish), sorted(theirs)) {
			try("change a role", manages && within(theirs, mine) && within(wish, mine), "PATCH", "/roles/"+other[0].(string), more)
		}
		if _, err := conn.Exec(t.Context(), "update roles set permissions = $1 where id = $2", theirs, other[0]); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(sorted(wish), sorted(mine)) {
			try("change one's own role", manages && within(wish, mine), "PATCH", "/roles/"+role.ID, more)
		}
		if _, err := conn.Exec(t.Context(), "update roles set permissions = $1 where id = $2", mine, role.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(t.Context(), "delete from roles where name like 'Theirs %'"); err != nil {
			t.Fatal(err)
		}
	}
	if t.Logf("%d roles refused, %d attempts", refused, tried); refused < 20 || tried < 200 {
		t.Error("the test has lost a part")
	}
}

// Two things at the same moment. Each change has a number, so the order is known afterwards, and in that order every one of
// them must have been allowed.
func TestRolesAtTheSameMoment(t *testing.T) {
	as, conn := world(t, "http_roles_once")
	in, owner := inside+dbtest.One, as("owner")
	giver := owner.makeRole("workspace", "Giver", "workspace.read", "members.read", "members.manage", "audit.read")
	log := owner.makeRole("workspace", "Log", "workspace.read", "audit.read")
	set := func() {
		for _, sql := range []string{
			"update roles set permissions = '{workspace.read,members.read,members.manage,audit.read}' where id = '" + giver + "'", "update roles set permissions = '{workspace.read,audit.read}' where id = '" + log + "'",
			"update workspace_members set role = 'member', role_id = '" + giver + "' where user_id = '" + dbtest.ID("pview") + "'", "update workspace_members set role = 'member', role_id = null where user_id = '" + dbtest.ID("member2") + "'",
		} {
			if _, err := conn.Exec(t.Context(), sql); err != nil {
				t.Fatal(err)
			}
		}
	}
	first := map[string]int{}
	for name, change := range map[string][2]string{
		"the giver loses what they give":       {"/roles/" + giver, `{"permissions":["workspace.read","members.read","members.manage"]}`},
		"the role gets more while it is given": {"/roles/" + log, `{"permissions":["workspace.read","audit.read","labels.manage"]}`},
		"the giver loses their role":           {"/members/" + dbtest.ID("pview"), `{"role":"member"}`},
	} {
		for range 15 {
			set()
			last := value[int64](t, conn, "select last_seq from workspace_counters where workspace_id = $1", dbtest.One)
			var both sync.WaitGroup
			var gave, changed int
			both.Go(func() {
				gave = as("pview").send("PATCH", in+"/members/"+dbtest.ID("member2"), `{"role_id":"`+log+`"}`).Code
			})
			both.Go(func() { changed = owner.send("PATCH", in+change[0], change[1]).Code })
			both.Wait()
			order := value[string](t, conn, "select coalesce(string_agg(case when person_id = $3 then 'gave' else 'changed' end, ' ' order by seq), '') from events where workspace_id = $1 and seq > $2 and kind in ('role.updated', 'member.role_changed')", dbtest.One, last, dbtest.ID("member2"))
			if changed != 204 || gave == 204 != (order == "gave changed") || gave != 204 && (gave != 403 || order != "changed") {
				t.Errorf("%s: answers %d and %d, order %q", name, gave, changed, order)
			}
			first[order]++
		}
	}
	t.Logf("who came first: %v", first)
	// A role is deleted while it is given. Nobody may be left with one that is not there.
	for i := range 15 {
		role := owner.makeRole("workspace", fmt.Sprint("Short ", i), "workspace.read")
		var both sync.WaitGroup
		var gave, deleted int
		both.Go(func() {
			gave = as("admin").send("PATCH", in+"/members/"+dbtest.ID("member2"), `{"role_id":"`+role+`"}`).Code
		})
		both.Go(func() { deleted = owner.send("DELETE", in+"/roles/"+role+"?move_to=guest", "").Code })
		both.Wait()
		if deleted != 204 || gave != 204 && gave != 422 {
			t.Errorf("answers %d and %d", gave, deleted)
		}
	}
}

// Somebody who may not know the name of a private project does not learn it from what the log stores about an entry.
func TestHiddenNamesInTheAuditLog(t *testing.T) {
	as, conn := world(t, "http_audit_names")
	in := inside + dbtest.One
	before := value[int64](t, conn, "select last_seq from workspace_counters where workspace_id = $1", dbtest.One)
	as("pman").want("PATCH", in+"/projects/"+dbtest.ID("priv"), `{"name":"Secret plan","visibility":"private"}`, 200, "")
	if _, err := conn.Exec(t.Context(), `insert into events (workspace_id, seq, kind, audience, is_audit, project_id, task_id, actor_id, via, data)
		select t.id('one'), last_seq + n, kind, 'project', true, t.id(project), t.id('tpriv'), t.id('pman'), 'web', data::jsonb from workspace_counters,
			(values (1, 'task.purged', 'priv', '{"key":"SECRET-1"}'), (2, 'task.purged', 'open', '{"key":"OPEN-1"}'), (3, 'project.updated', 'priv', '{"changes":{"name":["x","Secret two"],"default_role":["viewer","contributor"]}}')) v (n, kind, project, data) where workspace_id = t.id('one');
		update workspace_counters set last_seq = last_seq + 3 where workspace_id = t.id('one')`); err != nil {
		t.Fatal(err)
	}
	for who, knows := range map[string]bool{"auditor": false, "pman": true, "admin": true} {
		answers := map[string]string{"changes": as(who).want("GET", fmt.Sprint(in, "/changes?since=", before), "", 200, "").Body.String()}
		if who != "pman" { // who reads no log
			answers["audit"] = as(who).want("GET", in+"/audit?limit=200", "", 200, "").Body.String()
			x := exportsOf(t, as(who), conn)
			files := x.open(x.begin(`{"kind":"audit"}`))
			answers["audit.jsonl"], answers["audit.csv"] = files["audit.jsonl"], files["audit.csv"]
		}
		for from, text := range answers {
			for _, name := range []string{"Secret plan", "SECRET-1", "Secret two"} {
				if strings.Contains(text, name) != knows {
					t.Errorf("%s finds %q in %s: %t", who, name, from, !knows)
				}
			}
			if !strings.Contains(text, "OPEN-1") || !strings.Contains(text, "default_role") {
				t.Errorf("%s: too much is left out of %s", who, from)
			}
		}
	}
}

// Nobody takes from everybody what they do not have themselves, and a role that one holds does not grow in one's hands.
func TestOwnRolesTakeAndGrow(t *testing.T) {
	as, conn := world(t, "http_roles_grow")
	in, owner, admin := inside+dbtest.One, as("owner"), as("admin")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	hold := func(project, who, role string) {
		t.Helper()
		exec(`insert into project_members (workspace_id, project_id, user_id, role, role_id) values (t.id('one'), t.id($1), t.id($2), 'viewer', t.id($3))
			on conflict (project_id, user_id) do update set role = 'viewer', role_id = excluded.role_id`, project, who, role)
	}
	// Who only manages people neither lowers what an open project gives to everybody, nor closes it.
	open, priv := in+"/projects/"+dbtest.ID("open"), in+"/projects/"+dbtest.ID("priv")
	hold("open", "guest", "role people")
	for _, body := range []string{`{"default_role":"viewer"}`, `{"visibility":"private"}`} {
		as("guest").want("PATCH", open, body, 403, "")
	}
	// Opening is the same: administrators become managers there. And nobody opens what they could not close again.
	as("xpeople").want("PATCH", priv, `{"default_role":"viewer"}`, 200, "")
	as("xpeople").want("PATCH", priv, `{"visibility":"workspace"}`, 403, "")
	as("pman").want("PATCH", open, `{"default_role":"viewer"}`, 200, "")
	as("guest").want("PATCH", open, `{"default_role":"commenter"}`, 403, "") // it holds files.write, which the role does not
	as("pman").want("PATCH", open, `{"default_role":"contributor"}`, 200, "")

	// Joining tells the project. A role that one has in it already is no other way to become its manager.
	hold("priv", "admin", "role requester")
	all := `{"permissions":["` + strings.Join(access.All().Project["manager"], `","`) + `"]}`
	admin.want("PATCH", in+"/roles/"+dbtest.ID("role requester"), all, 422, `"field":"permissions","code":"held"`)
	admin.want("PATCH", in+"/roles/"+dbtest.ID("role requester"), `{"name":"Asker","permissions":["project.read"]}`, 204, "") // smaller it may become
	as("admin2").want("PATCH", in+"/roles/"+dbtest.ID("role requester"), `{"permissions":["project.read","comments.write"]}`, 204, "")
	admin.want("POST", in+"/projects/"+dbtest.ID("priv")+"/join", "", 204, "")
	wantEvents(t, conn, "admin project.joined project audit 192.0.2.7 admin web",
		`admin project.member_changed project audit 192.0.2.7 admin web {"changes": {"role": ["viewer", "manager"], "custom_role": [{"id": "`+dbtest.ID("role requester")+`", "name": "Asker"}, null]}}`,
		"admin access.changed person admin web")

	// Nothing that looks like one of the fixed names.
	for _, name := range []string{"Admin", " OWNER ", "Admin\u200b", "Ad\u200dmin", "Ad\u00admin", "\u0410dmin", "\uff21dmin", "Owner\u2060", "Owner\u3164", "\u039fwner", "Mem ber", "Gu\u0435st", "Owner\u2800", "\u03bdiewer", "\u0475iewer", "G\u03c5est", "\u0251dmin", "\u1d00dmin", "Adm\u0269n", "Admin\u0331", "\u039canager\u200b", "OW\u039dER"} {
		owner.want("POST", in+"/roles", roleBody("workspace", name, []string{"workspace.read"}), 422, `"field":"name"`)
	}
	for _, name := range []string{"Администратор", "β-Tester", "Administration", "Gäste", "Мастер", "管理者", "Members", "Νότος"} {
		owner.want("POST", in+"/roles", roleBody("workspace", name, []string{"workspace.read"}), 200, "")
	}

	// The role through which one sees a deleted project is replaced too, and the entry about it is written before.
	everything := owner.makeRole("project", "Everything", access.All().Project["manager"]...)
	exec("update project_members set role = 'viewer', role_id = $1 where project_id = t.id('priv') and user_id = t.id('admin')", everything)
	admin.want("DELETE", priv, "", 204, "")
	owner.want("DELETE", in+"/roles/"+everything+"?move_to=viewer", "", 409, "Deleted projects count for 30 days")
	admin.want("DELETE", in+"/roles/"+everything+"?move_to=viewer", "", 204, "")
}
