package http

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

const inProjects = inside + "%s/projects"

func TestProjects(t *testing.T) {
	as, conn := world(t, "http_projects")
	path := fmt.Sprintf(inProjects, dbtest.One)
	member := as("member")
	for _, c := range []struct {
		who, body string
		status    int
		part      string
	}{
		{"member", `{"key":"ops","name":" "}`, 422, `"errors":[{"field":"name","code":"invalid"`},
		{"member", `{"key":"ops","name":"Operations"}`, 422, `"field":"key","code":"invalid"`},
		{"member", `{"key":"1OPS","name":"Operations"}`, 422, `"field":"key","code":"invalid"`},
		{"member", `{"key":"OPERATIONSX","name":"Operations"}`, 422, `"field":"key","code":"invalid"`},
		{"member", `{"key":"PRA","name":"Taken"}`, 409, `"field":"key","code":"taken"`},
		{"member", `{"key":"OPS","name":"Operations","visibility":"public"}`, 422, `"field":"visibility"`},
		{"guest", `{"key":"OPS","name":"Operations"}`, 403, `"forbidden"`},
	} {
		as(c.who).want("POST", path, c.body, c.status, c.part)
	}
	var made struct {
		ID, Key, Name, Visibility, Role string
		Default                         string `json:"default_role"`
		Permissions                     []string
		Statuses                        []struct{ Name, Category string }
	}
	if err := json.Unmarshal(member.want("POST", path, `{"key":"OPS","name":" Operations "}`, 200, "").Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%s %s %s %s %s %d %v", made.Key, made.Name, made.Visibility, made.Role, made.Default, len(made.Permissions), made.Statuses); got != "OPS Operations workspace manager contributor 12 [{To do todo} {In progress in_progress} {Done done}]" {
		t.Errorf("made %s", got)
	}
	wantEvents(t, conn, `member project.created workspace audit 192.0.2.7 web`)

	one := path + "/" + made.ID
	member.want("GET", path, "", 200, `"key":"OPS","name":"Operations","visibility":"workspace","default_role":"contributor","role":"manager","creates_tasks":true,"archived_at":null,"deleted_at":null`)
	as("member2").want("GET", path, "", 200, `"key":"OPS","name":"Operations","visibility":"workspace","default_role":"contributor","role":"contributor"`)
	if list := as("guest").want("GET", path, "", 200, "").Body.String(); strings.Contains(list, `"OPS"`) {
		t.Errorf("a guest sees a project that nobody gave them: %s", list)
	}

	// Each field alone, nothing at all, and null.
	member.want("PATCH", one, `{}`, 200, `"name":"Operations"`)
	member.want("PATCH", one, `{"name":null}`, 422, `"field":"name","code":"required"`)
	member.want("PATCH", one, `{"description":"`+strings.Repeat("ä", 20_001)+`"}`, 422, `"field":"description","code":"too_long"`)
	member.want("PATCH", one, `{"name":"Operating","description":"What we do\nevery day","default_role":"viewer"}`, 200, `"description":"What we do\nevery day"`)
	wantEvents(t, conn, `member project.updated project audit 192.0.2.7 web {"changes": {"name": ["Operations", "Operating"], "default_role": ["contributor", "viewer"]}, "description_changed": true}`,
		`member project.access_changed workspace web`)
	as("member2").want("GET", one, "", 200, `"role":"viewer"`)

	// An archived project only takes being brought back, alone, and by those who may manage it.
	member.want("PATCH", one, `{"archived":true}`, 200, `"archived_at":"2`)
	member.want("GET", path+"?state=archived", "", 200, `"OPS"`)
	for _, c := range []struct{ method, path, body string }{
		{"PATCH", one, `{"name":"Other"}`}, {"PATCH", one, `{"archived":false,"name":"Other"}`}, {"PATCH", one, `{"visibility":"private"}`}, {"PATCH", one, `{"archived":true}`},
		{"PUT", one + "/members/" + dbtest.ID("guest"), `{"role":"viewer"}`}, {"DELETE", one + "/members/" + dbtest.ID("guest"), ""},
	} {
		member.want(c.method, c.path, c.body, 403, `"forbidden"`)
	}
	as("member2").want("PATCH", one, `{"archived":false}`, 403, `"forbidden"`)
	as("guest").want("PATCH", one, `{"archived":false}`, 404, `"not_found"`)
	member.want("PATCH", one, `{"archived":false}`, 200, `"archived_at":null`)
	wantEvents(t, conn, `member project.archived project audit 192.0.2.7 web`, `member project.unarchived project audit 192.0.2.7 web`)
	member.want("PATCH", one, `{"name":"Other"}`, 200, `"Other"`)

	// Deleted, it is there only for those who may restore it, for 30 days.
	member.want("DELETE", one, "", 204, "")
	member.want("GET", one, "", 403, `"forbidden"`)
	as("member2").want("GET", one, "", 404, `"not_found"`)
	member.want("GET", path+"?state=deleted", "", 200, `"OPS"`)
	as("member2").want("POST", one+"/restore", "", 404, `"not_found"`)
	member.want("POST", path, `{"key":"OPS","name":"Again"}`, 409, `"taken"`)
	member.want("POST", one+"/restore", "", 204, "")
	member.want("GET", one, "", 200, `"deleted_at":null`)
	wantEvents(t, conn, `member project.deleted workspace audit 192.0.2.7 web`, `member project.restored workspace audit 192.0.2.7 web`)
	member.want("DELETE", one, "", 204, "")
	if _, err := conn.Exec(t.Context(), "set session_replication_role = replica; update projects set deleted_at = now() - interval '31 days' where key = 'OPS'; reset session_replication_role"); err != nil {
		t.Fatal(err)
	}
	member.want("POST", one+"/restore", "", 422, `"message":"This project was deleted more than 30 days ago and cannot be restored"`)
}

func TestPrivateProjects(t *testing.T) {
	as, conn := world(t, "http_private")
	path := fmt.Sprintf(inProjects, dbtest.One)
	open := path + "/" + dbtest.ID("open")
	admin, member := as("admin"), as("member")
	member.want("GET", open, "", 200, `"role":"contributor"`)

	// Whoever closes a project that they run only as an administrator stays in it, for all to see.
	admin.want("PATCH", open, `{"visibility":"private"}`, 200, `"role":"manager"`)
	wantEvents(t, conn, `admin project.member_added project audit 192.0.2.7 admin web {"role": "manager"}`, `admin access.changed person admin web`,
		`admin project.updated project audit 192.0.2.7 web {"changes": {"visibility": ["workspace", "private"]}}`, `admin project.access_changed workspace web`)
	member.want("GET", open, "", 404, `"not_found"`)
	if list := member.want("GET", path, "", 200, "").Body.String(); strings.Contains(list, dbtest.ID("open")) {
		t.Errorf("still listed: %s", list)
	}
	// They hear that it is gone, but not who is in it.
	if news := member.want("GET", inside+dbtest.One+"/changes?since=100", "", 200, `"project.access_changed"`).Body.String(); strings.Contains(news, "member_added") || strings.Contains(news, "project.updated") {
		t.Errorf("a member hears of a private project: %s", news)
	}

	// Another administrator sees that it exists and who runs it, and gets in only visibly.
	owner := as("owner")
	owner.want("GET", open, "", 404, `"not_found"`)
	owner.want("GET", path+"/private", "", 200, `"name":"open","managers":["`)
	member.want("GET", path+"/private", "", 403, `"forbidden"`)
	owner.want("POST", open+"/join", "", 204, "")
	wantEvents(t, conn, `owner project.joined project audit 192.0.2.7 owner web`, `owner access.changed person owner web`)
	owner.want("POST", open+"/join", "", 204, "") // nothing happens twice
	wantEvents(t, conn, `owner access.changed person owner web`)
	as("pman").want("GET", inside+dbtest.One+"/changes?since=100", "", 200, `"kind":"project.joined"`)
	for _, project := range []string{"look", "dele", "theirs", "nothing"} { // open, deleted, of another workspace, not there
		owner.want("POST", path+"/"+dbtest.ID(project)+"/join", "", 404, `"not_found"`)
	}

	// The last ones can leave, because an owner can always join.
	for _, who := range []string{"admin", "owner", "pman"} {
		as(who).want("DELETE", open+"/members/"+dbtest.ID(who), "", 204, "")
		as(who).want("GET", open, "", 404, `"not_found"`)
	}
	wantEvents(t, conn, `pman project.member_removed project audit 192.0.2.7 pman web {"left": true}`, `pman access.changed person pman web`)
	owner.want("POST", open+"/join", "", 204, "")
}

func TestPeopleOfProjects(t *testing.T) {
	as, conn := world(t, "http_project_people")
	path := fmt.Sprintf(inProjects, dbtest.One)
	open, private := path+"/"+dbtest.ID("open")+"/members", path+"/"+dbtest.ID("priv")+"/members"
	people := func(who, at string) (all []string) {
		var got struct {
			Items []struct {
				Name, Role string
				Own        *string `json:"own_role"`
			}
		}
		if err := json.Unmarshal(as(who).want("GET", at+"?limit=200", "", 200, "").Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		for _, p := range got.Items {
			own := "-"
			if p.Own != nil {
				own = *p.Own
			}
			all = append(all, p.Name+" "+p.Role+" "+own)
		}
		slices.Sort(all)
		return all
	}
	for _, want := range []string{"owner manager -", "admin manager -", "member contributor -", "pman manager manager", "guest contributor contributor", "xrequester contributor viewer"} {
		if all := people("member", open); !slices.Contains(all, want) || slices.Contains(all, "guest2 contributor -") {
			t.Errorf("without %q or with a guest from elsewhere: %q", want, all)
		}
	}
	if got, want := strings.Join(people("pcon", private), ", "), "gman manager manager, guest commenter commenter, pcom commenter commenter, pcon contributor contributor, "+
		"pman manager manager, pview viewer viewer, xeditor viewer viewer, xpeople viewer viewer, xrequester viewer viewer"; got != want {
		t.Errorf("in a private project: %s, want %s", got, want)
	}

	pman, one := as("pman"), dbtest.ID("member2")
	pman.want("PUT", private+"/"+one, `{"role":"commenter"}`, 204, "")
	pman.want("PUT", private+"/"+one, `{"role":"commenter"}`, 204, "")
	pman.want("PUT", private+"/"+one, `{"role":"manager"}`, 204, "")
	wantEvents(t, conn, `pman project.member_added project audit 192.0.2.7 member2 web {"role": "commenter"}`, `pman access.changed person member2 web`,
		`pman project.member_changed project audit 192.0.2.7 member2 web {"changes": {"role": ["commenter", "manager"]}}`, `pman access.changed person member2 web`)
	as("member2").want("GET", path+"/"+dbtest.ID("priv"), "", 200, `"role":"manager"`)

	// Nobody gives more than they have, or takes it from somebody who has more.
	xpeople := as("xpeople")
	xpeople.want("PUT", private+"/"+dbtest.ID("member"), `{"role":"contributor"}`, 403, `"forbidden"`)
	xpeople.want("PUT", private+"/"+dbtest.ID("xpeople"), `{"role":"manager"}`, 403, `"forbidden"`)
	xpeople.want("DELETE", private+"/"+one, "", 403, `"forbidden"`)
	xpeople.want("PUT", private+"/"+dbtest.ID("member"), `{"role":"viewer"}`, 204, "")
	for _, stranger := range []string{"gone", "other", "nothing"} {
		pman.want("PUT", private+"/"+dbtest.ID(stranger), `{"role":"viewer"}`, 404, `"not_found"`)
	}
	pman.want("DELETE", private+"/"+dbtest.ID("owner"), "", 404, `"not_found"`)

	// Whoever gets a lower role or is removed takes their invitations into this project along, and no others.
	add := func(id, project string) {
		if _, err := conn.Exec(t.Context(), `insert into invitations (id, workspace_id, email, role, project_id, project_role, invited_by, expires_at)
			values ($1, $2, $5, 'guest', $3, 'viewer', $4, now() + interval '1 day')`, dbtest.ID(id), dbtest.One, dbtest.ID(project), one, "into-"+project+"@x.test"); err != nil {
			t.Fatal(err)
		}
	}
	add("into priv", "priv")
	add("into open", "open")
	pman.want("PUT", private+"/"+one, `{"role":"contributor"}`, 204, "")
	wantEvents(t, conn, `pman project.member_changed project audit 192.0.2.7 member2 web {"changes": {"role": ["manager", "contributor"]}}`,
		`pman access.changed person member2 web`, `pman invitation.cancelled admins audit 192.0.2.7 web`)
	if left := value[string](t, conn, "select string_agg(id::text, ' ') from invitations where invited_by = $1 and cancelled_at is null", one); left != dbtest.ID("into open") {
		t.Errorf("open invitations: %s, want only the one into the other project", left)
	}
	pman.want("DELETE", private+"/"+one, "", 204, "")
	as("member2").want("GET", path+"/"+dbtest.ID("priv"), "", 404, `"not_found"`)

	// Everybody can leave an archived project, but nobody can be taken out of it.
	attic := path + "/" + dbtest.ID("attic") + "/members/"
	pman.want("DELETE", attic+dbtest.ID("pcon"), "", 403, `"forbidden"`)
	as("pcon").want("DELETE", attic+dbtest.ID("pcon"), "", 204, "")
}

func TestInvitingIntoProjects(t *testing.T) {
	as, conn := world(t, "http_project_invitations")
	admin, path, joined := as("admin"), inside+dbtest.One+"/invitations", `"joined":true`
	body := func(role, project, projectRole string) string {
		return fmt.Sprintf(`{"emails":["new@example.com"],"role":%q,"project_id":%q,"project_role":%q}`, role, dbtest.ID(project), projectRole)
	}
	for _, c := range []struct {
		who, body string
		status    int
		part      string
	}{
		{"admin", `{"emails":["new@example.com"],"role":"guest"}`, 422, `"field":"project_id","code":"required"`},
		{"admin", `{"emails":["new@example.com"],"role":"guest","project_id":"` + dbtest.ID("open") + `"}`, 422, `"field":"project_role","code":"required"`},
		{"admin", body("guest", "priv", "viewer"), 422, `"field":"project_id","code":"unknown"`}, // an administrator does not see it either
		{"admin", body("guest", "theirs", "viewer"), 422, `"field":"project_id","code":"unknown"`},
		{"admin", body("guest", "arch", "viewer"), 403, `"forbidden"`},
		{"personnel", body("guest", "open", "viewer"), 403, `"forbidden"`}, // may invite, but not into this project
	} {
		as(c.who).want("POST", path, c.body, c.status, c.part)
	}

	visitor := func() *browser { return &browser{t, admin.s, "192.0.2.8", ""} }
	invite := func(role, project, projectRole string) (id, token string) {
		admin.want("POST", path, body(role, project, projectRole), 200, `"sent"`)
		id = value[string](t, conn, "select id::text from invitations where email = 'new@example.com' and cancelled_at is null and accepted_at is null")
		return id, signed(t, crypto.LinkInvite, id)
	}
	accepting := func(token string) string {
		return fmt.Sprintf(`{"token":%q,"account":"new","name":"New","password":%q}`, token, newPassword)
	}

	// Between inviting and accepting, the sender loses the project. Each time nobody gets in, and no account is made.
	for name, c := range map[string]struct{ change, back string }{
		"private":  {"update projects set visibility = 'private' where key = $1", "update projects set visibility = 'workspace' where key = $1"},
		"archived": {"update projects set archived_at = now() where key = $1", "update projects set archived_at = null where key = $1"},
		"deleted":  {"update projects set deleted_at = now() where key = $1", "update projects set deleted_at = null where key = $1"},
	} {
		id, token := invite("guest", "open", "contributor")
		key := value[string](t, conn, "select key from projects where id = $1", dbtest.ID("open"))
		if _, err := conn.Exec(t.Context(), c.change, key); err != nil {
			t.Fatal(err)
		}
		visitor().want("POST", accept, accepting(token), 422, `"field":"token","code":"cancelled","message":"Whoever invited you can no longer add people to this project`)
		if n := value[int](t, conn, "select count(*) from auth.users where email = 'new@example.com'"); n != 0 {
			t.Errorf("%s: an account was made", name)
		}
		if _, err := conn.Exec(t.Context(), c.back, key); err != nil {
			t.Fatal(err)
		}
		admin.want("DELETE", path+"/"+id, "", 204, "")
	}

	id, token := invite("guest", "open", "commenter")
	admin.want("GET", path, "", 200, `"role":"guest","project_id":"`+dbtest.ID("open")+`","project_role":"commenter"`)
	visitor().want("POST", show, fmt.Sprintf(`{"token":%q}`, token), 200, `"role":"guest","project":"open"`)
	visitor().want("POST", accept, accepting(token), 200, joined)
	wantEvents(t, conn, `New member.joined members audit 192.0.2.8 New web {"how": "invitation", "role": "guest"}`, `New project.member_added project audit 192.0.2.8 New web {"role": "commenter"}`)
	if got := value[string](t, conn, `select string_agg(p.name || ' ' || pm.role, ',') from project_members pm join projects p on p.id = pm.project_id
		join auth.users u on u.id = pm.user_id where u.email = 'new@example.com'`); got != "open commenter" {
		t.Errorf("after invitation %s: %s", id, got)
	}
}
