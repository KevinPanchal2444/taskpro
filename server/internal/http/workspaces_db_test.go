package http

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

const inside = "/api/v1/workspaces/" // the id follows

// world is a server with the test world, in which the name of a person is their cookie.
func world(t *testing.T, name string) (as func(who string) *browser, conn *pgx.Conn) {
	d, admin := dbtest.Open(t, name)
	dbtest.Fill(t, admin)
	s := newServerWith(Parts{Log: slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn})), DB: d, Accounts: identity.NewAccounts(d, dbtest.Key),
		Files: storage.NewFolder(t.TempDir()), MaxFile: 1000,
		Session: func(_ context.Context, token string) (Session, error) {
			who, old := strings.CutSuffix(token, " an hour ago")
			session := Session{UserID: uuid.MustParse(dbtest.ID(who)), ConfirmedAt: time.Now(), Timezone: "UTC", IsInstanceAdmin: who == "other"}
			if old {
				session.ConfirmedAt = time.Now().Add(-time.Hour)
			}
			return session, nil
		}})
	return func(who string) *browser { return &browser{t, s, "192.0.2.7", who} }, dbtest.Connect(t, admin)
}

func value[T any](t *testing.T, conn *pgx.Conn, sql string, args ...any) (v T) {
	t.Helper()
	if err := conn.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// events lists the newest n events of the workspace One, with names instead of ids.
func events(t *testing.T, conn *pgx.Conn, n int) string {
	t.Helper()
	return value[string](t, conn, `select string_agg(concat_ws(' ', a.name, kind, audience, case when is_audit then 'audit ' || host(ip) end, p.name, via, nullif(data, '{}')), E'\n' order by seq)
		from (select * from events where workspace_id = $1 order by seq desc limit $2) e
		left join auth.users a on a.id = actor_id left join auth.users p on p.id = person_id`, dbtest.One, n)
}

func wantEvents(t *testing.T, conn *pgx.Conn, want ...string) {
	t.Helper()
	if got := events(t, conn, len(want)); got != strings.Join(want, "\n") {
		t.Errorf("events:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

func setupBody(token, email, password, slug string) string {
	return fmt.Sprintf(`{"token":%q,"name":" Ann Lee ","email":%q,"password":%q,"workspace":{"name":"Example","slug":%q}}`, token, email, password, slug)
}

func TestSetUp(t *testing.T) {
	d, admin := dbtest.Open(t, "http_setup")
	conn, log := dbtest.Connect(t, admin), &lines{}
	accounts := identity.NewAccounts(d, dbtest.Key)
	s := newServerWith(Parts{Log: slog.New(slog.NewJSONHandler(log, nil)), DB: d, Accounts: accounts})
	ann, bob := &browser{t, s, "192.0.2.1", ""}, &browser{t, s, "192.0.2.2", ""}
	token, err := accounts.SetupToken(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ann.want("GET", "/api/v1/setup", "", 200, `{"open":true}`)
	id, _, _ := strings.Cut(token, ".")
	reset, _ := crypto.SignLink(dbtest.Key, crypto.LinkReset, uuid.MustParse(id))
	other, _ := crypto.SignLink(dbtest.Key, crypto.LinkSetup, uuid.New())
	for _, c := range []struct {
		body   string
		status int
		part   string
	}{
		{setupBody("", "ann@example.com", newPassword, "example"), 404, `"not_found"`},
		{setupBody(reset, "ann@example.com", newPassword, "example"), 404, `"not_found"`},
		{setupBody(other, "ann@example.com", newPassword, "example"), 404, `"not_found"`}, // of another installation with the same key
		{setupBody(token, "ann", "short", "example"), 422, `"errors":[{"field":"email","code":"invalid","message":"This is not a mail address; expected something like ann@example.com"},{"field":"password","code":"too_short"`},
		{setupBody(token, "ann@example.com", "Ann Lee Ann Lee Ann", "example"), 422, `{"field":"password","code":"contains_name"`},
		{setupBody(token, "ann@example.com", newPassword, "new"), 422, `{"field":"workspace.slug","code":"reserved"`},
	} {
		ann.want("POST", "/api/v1/setup", c.body, c.status, c.part)
	}
	if n := value[int](t, conn, "select count(*) from auth.users"); n != 0 || ann.cookie != "" {
		t.Fatalf("%d accounts after refusals, cookie %q", n, ann.cookie)
	}

	// Two at the same moment, one after the other in the database.
	var both sync.WaitGroup
	answers := make([]*httptest.ResponseRecorder, 2)
	for i, b := range []*browser{ann, bob} {
		both.Go(func() {
			answers[i] = b.send("POST", "/api/v1/setup", setupBody(token, []string{"Ann@example.com", "bob@example.com"}[i], newPassword, []string{"ann", "bob"}[i]))
		})
	}
	both.Wait()
	first := ann
	if answers[1].Code == 204 {
		first = bob
	}
	if codes := []int{answers[0].Code, answers[1].Code}; slices.Max(codes) != 404 || slices.Min(codes) != 204 {
		t.Fatalf("two at once: %d %s, %d %s", answers[0].Code, answers[0].Body, answers[1].Code, answers[1].Body)
	}
	if got := value[string](t, conn, `select concat_ws(' ', (select count(*) from auth.users), (select count(*) from workspaces), (select count(*) from auth.sessions),
		(select string_agg(kind || ' ' || audience || ' ' || data, ',') from events), (select string_agg(kind, ',') from auth.security_events))`); got != `1 1 1 member.joined members {"how": "created", "role": "owner"} setup_completed` {
		t.Errorf("made: %s", got)
	}
	first.want("GET", "/api/v1/me", "", 200, `"is_instance_admin":true`)
	first.want("GET", "/api/v1/me", "", 200, `"role":"owner"`)
	first.want("GET", "/api/v1/setup", "", 200, `{"open":false}`)
	first.want("POST", "/api/v1/setup", setupBody(token, "eve@example.com", newPassword, "eve"), 404, `"not_found"`)
	if again, err := accounts.SetupToken(t.Context()); again != "" || err != nil {
		t.Errorf("an address after the set-up: %q %v", again, err)
	}
	for _, secret := range []string{"example.com", "quiet", token} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the log contains %q", secret)
		}
	}
}

func TestSettingsOfAWorkspace(t *testing.T) {
	as, conn := world(t, "http_workspace")
	owner := as("owner")
	as("guest").want("GET", inside+dbtest.One, "", 200, `"name":"One","slug":"one","members_create_projects":true,"members_create_tokens":true,"role":"guest","permissions":["workspace.read","views.own"],"seq":100}`)
	for _, c := range []struct {
		body   string
		status int
		part   string
	}{
		{`{"name":" Uno ","members_create_projects":false}`, 200, `"name":"Uno","slug":"one","members_create_projects":false`},
		{`{"name":"Uno"}`, 200, `"seq":101}`}, // nothing changed, so nothing is told
		{`{"slug":"two"}`, 409, `"already_exists","errors":[{"field":"slug","code":"taken"`},
		{`{"slug":"new"}`, 422, `{"field":"slug","code":"reserved"`},
		{`{"name":"","slug":"a--b"}`, 422, `[{"field":"name","code":"invalid","message":"This needs 1 to 80 characters in one line, with something to see and no signs that change the direction of the text"},{"field":"slug","code":"invalid"`},
		{`{"name":"\u200b"}`, 422, `{"field":"name","code":"invalid"`},
		{`{"slug":"a"}`, 422, `"slug"`},
		{`{"slug":"Uno"}`, 422, `"slug"`},
		{`{"slug":"` + strings.Repeat("a", 41) + `"}`, 422, `"slug"`},
		{`{"name":null}`, 422, `{"field":"name","code":"required"`},
		{`{"slug":"` + strings.Repeat("a", 40) + `"}`, 200, `"seq":102}`},
	} {
		owner.want("PATCH", inside+dbtest.One, c.body, c.status, c.part)
	}
	wantEvents(t, conn,
		`owner workspace.updated workspace audit 192.0.2.7 web {"changes": {"name": ["One", "Uno"], "members_create_projects": [true, false]}}`,
		`owner workspace.updated workspace audit 192.0.2.7 web {"changes": {"slug": ["one", "`+strings.Repeat("a", 40)+`"]}}`)

	// Only an instance administrator makes workspaces, until the setting says everyone. The profile says who may.
	owner.want("GET", "/api/v1/me", "", 200, `"can_create_workspaces":false`)
	as("other").want("GET", "/api/v1/me", "", 200, `"can_create_workspaces":true`)
	owner.want("POST", "/api/v1/workspaces", `{"name":"Four","slug":"four"}`, 403, `"forbidden"`)
	as("other").want("POST", "/api/v1/workspaces", `{"name":"Four","slug":"four"}`, 200, `"role":"owner"`)
	if _, err := conn.Exec(t.Context(), "update auth.instance_settings set who_creates_workspaces = 'everyone'"); err != nil {
		t.Fatal(err)
	}
	owner.want("GET", "/api/v1/me", "", 200, `"can_create_workspaces":true`)
	owner.want("POST", "/api/v1/workspaces", `{"name":"Five","slug":"four"}`, 409, `"already_exists"`)
	owner.want("POST", "/api/v1/workspaces", `{"name":"Five","slug":"five"}`, 200, `"seq":1}`)

	as("owner an hour ago").want("DELETE", inside+dbtest.One, `{"name":"Uno"}`, 403, `"confirmation_required"`)
	owner.want("DELETE", inside+dbtest.One, `{"name":"uno"}`, 422, `{"field":"name","code":"wrong"`)
	owner.want("DELETE", inside+dbtest.One, `{"name":"Uno"}`, 204, "")
	wantEvents(t, conn, `owner workspace.deleted members audit 192.0.2.7 web`)
	for _, who := range []string{"owner", "owner2", "member", "guest"} { // everybody loses it with the next request
		as(who).want("GET", inside+dbtest.One, "", 404, `"not_found"`)
	}
}

func TestMembers(t *testing.T) {
	as, conn := world(t, "http_members")
	owner, admin := as("owner"), as("admin")
	at := func(kind, who string) string { return inside + dbtest.One + "/" + kind + "/" + dbtest.ID(who) }
	role := func(name string) string { return fmt.Sprintf(`{"role":%q}`, name) }
	for _, c := range []struct {
		by                 *browser
		method, path, body string
		status             int
		part               string
	}{
		{admin, "PATCH", at("members", "member"), role("admin"), 204, ""},
		{admin, "PATCH", at("members", "member"), role("admin"), 204, ""},
		{admin, "PATCH", at("members", "owner"), role("member"), 403, `"forbidden"`},
		{admin, "DELETE", at("members", "owner"), "", 403, `"forbidden"`},
		{admin, "PATCH", at("members", "member"), role("owner"), 422, `{"field":"role"`},
		{as("personnel"), "PATCH", at("members", "member2"), role("admin"), 403, `"forbidden"`}, // more than they have
		{as("personnel"), "DELETE", at("members", "admin2"), "", 403, `"forbidden"`},
		{as("personnel"), "PATCH", at("members", "auditor"), role("guest"), 403, `"forbidden"`},
		{as("personnel"), "PATCH", at("members", "member2"), role("guest"), 204, ""},
		{admin, "DELETE", at("members", "gone"), "", 404, `"not_found"`},
		{admin, "PATCH", at("members", "other"), role("guest"), 404, `"not_found"`},
		{admin, "DELETE", inside + dbtest.One + "/members/x", "", 404, `"not_found"`},
		{owner, "DELETE", at("owners", "admin"), "", 404, `"not_found"`},
		{owner, "PUT", at("owners", "admin2"), "", 204, ""},
		{as("admin2"), "DELETE", at("owners", "admin2"), "", 204, ""}, // themselves
		{as("both"), "GET", inside + dbtest.One, "", 200, ""},
		{admin, "DELETE", at("members", "both"), "", 204, ""},
		{as("both"), "GET", inside + dbtest.One, "", 404, `"not_found"`},
		{as("both"), "GET", inside + dbtest.Two, "", 200, ""},
		{as("pman"), "POST", inside + dbtest.One + "/leave", "", 204, ""},
		{as("pman"), "GET", inside + dbtest.One, "", 404, `"not_found"`},
		{admin, "DELETE", at("members", "admin"), "", 204, ""}, // themselves
		{admin, "GET", inside + dbtest.One, "", 404, `"not_found"`},
		{as("owner2"), "POST", inside + dbtest.One + "/leave", "", 204, ""},
		{owner, "POST", inside + dbtest.One + "/leave", "", 409, `"last_owner"`},
		{owner, "DELETE", at("members", "owner"), "", 409, `"last_owner"`},
		{owner, "PATCH", at("members", "owner"), role("admin"), 409, `"last_owner"`},
		{owner, "DELETE", at("owners", "owner"), "", 409, `"last_owner"`},
	} {
		c.by.want(c.method, c.path, c.body, c.status, c.part)
	}
	told := func(by, was, becomes, who string) []string {
		return []string{fmt.Sprintf(`%s member.role_changed members audit 192.0.2.7 %s web {"changes": {"role": [%q, %q]}}`, by, who, was, becomes), fmt.Sprintf("%s access.changed person %s web", by, who)}
	}
	wantEvents(t, conn, slices.Concat(
		told("admin", "member", "admin", "member"), told("personnel", "member", "guest", "member2"),
		told("owner", "admin", "owner", "admin2"), told("admin2", "owner", "admin", "admin2"), []string{
			`admin2 invitation.cancelled admins audit 192.0.2.7 web`, // the one of the test world
			`admin member.removed members audit 192.0.2.7 both web {"left": false}`,
			`pman member.removed members audit 192.0.2.7 pman web {"left": true}`,
			`admin member.removed members audit 192.0.2.7 admin web {"left": true}`,
			`owner2 member.removed members audit 192.0.2.7 owner2 web {"left": true}`})...)
	if left := value[int](t, conn, "select count(*) from project_members where user_id = any($1)", []string{dbtest.ID("both"), dbtest.ID("pman")}); left != 1 { // in Two
		t.Errorf("%d roles in projects are left", left)
	}
}

func TestLists(t *testing.T) {
	as, _ := world(t, "http_lists")
	type item struct {
		ID, Name, Role string
		Email          *string
		Active         bool
	}
	list := func(who, kind string) (all map[string]item, pages int) {
		all = map[string]item{}
		for cursor := ""; pages == 0 || cursor != ""; pages++ {
			var page struct {
				Items      []item
				NextCursor *string `json:"next_cursor"`
			}
			if err := json.Unmarshal(as(who).want("GET", inside+dbtest.One+"/"+kind+"?limit=10"+cursor, "", 200, `"seq":100}`).Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			for _, i := range page.Items {
				if _, twice := all[i.Name]; twice || len(page.Items) > 10 {
					t.Errorf("%s twice, or %d on a page", i.Name, len(page.Items))
				}
				all[i.Name] = i
			}
			if cursor = ""; page.NextCursor != nil {
				cursor = "&cursor=" + *page.NextCursor
			}
		}
		return all, pages
	}
	members, pages := list("member", "members")
	if want := append(slices.Collect(maps.Keys(dbtest.People)), "mixed"); len(members) != len(want) || pages != 3 || members["owner"].Role != "owner" || *members["guest"].Email != "guest@x.test" {
		t.Errorf("%d members on %d pages: %v", len(members), pages, members)
	}
	people, _ := list("member", "people")
	if len(people) != len(members)+1 || people["gone"].Active || people["gone"].Email != nil || !people["owner"].Active || people["owner"].Email == nil {
		t.Errorf("%d people: %v", len(people), people)
	}
	// A guest in no project, and one who meets others in projects.
	if alone, _ := list("guest2", "people"); len(alone) != 1 || alone["guest2"].Email != nil {
		t.Errorf("a guest without a project sees %v", alone)
	}
	if known, _ := list("guest", "people"); known["pman"].ID == "" || known["pman"].Email != nil || known["member2"].ID != "" || known["auditor"].ID != "" {
		t.Errorf("a guest sees %v", known)
	}
	as("member").want("GET", inside+dbtest.One+"/people?cursor=x", "", 422, `"field":"cursor"`)
}

// Two owners at the same moment, again and again, because the moment is short.
func TestTwoOwnersAtOnce(t *testing.T) {
	as, conn := world(t, "http_owners")
	at := func(kind, who string) string { return inside + dbtest.One + "/" + kind + "/" + dbtest.ID(who) }
	for name, paths := range map[string][2][2]string{
		"remove each other":     {{"DELETE", at("members", "owner2")}, {"DELETE", at("members", "owner")}},
		"make each other admin": {{"DELETE", at("owners", "owner2")}, {"DELETE", at("owners", "owner")}},
		"leave":                 {{"POST", inside + dbtest.One + "/leave"}, {"POST", inside + dbtest.One + "/leave"}},
		"leave and remove":      {{"POST", inside + dbtest.One + "/leave"}, {"DELETE", at("members", "owner")}},
	} {
		for range 10 {
			if _, err := conn.Exec(t.Context(), "update workspace_members set role = 'owner', removed_at = null where user_id = any($1) and workspace_id = $2", []string{dbtest.ID("owner"), dbtest.ID("owner2")}, dbtest.One); err != nil {
				t.Fatal(err)
			}
			var both sync.WaitGroup
			var codes [2]int
			for i, who := range []string{"owner", "owner2"} {
				both.Go(func() { codes[i] = as(who).send(paths[i][0], paths[i][1], "").Code })
			}
			both.Wait()
			// The second one is refused: not a member any more, not allowed any more, or the last owner.
			refused := []int{403, 404, 409}
			if owners := value[int](t, conn, "select count(*) from workspace_members where workspace_id = $1 and role = 'owner' and removed_at is null", dbtest.One); owners != 1 ||
				!(codes[0] == 204 && slices.Contains(refused, codes[1]) || codes[1] == 204 && slices.Contains(refused, codes[0])) {
				t.Errorf("%s: %d owners, answers %v", name, owners, codes)
			}
		}
	}
}

// example is one request that is right in everything, so that only the permission decides.
type example struct {
	path, body string // path stands after the workspace, with ids instead of names
	status     int    // for those who may
	undo       string // SQL that takes back what the request did, before the next person asks
	second     string // the body that needs the second permission of the endpoint
}

// The second part of the permission matrix: every endpoint of a workspace, as every person. A new endpoint needs a line here.
const (
	undoProjects = `update projects p set name = w.name, default_role = w.default_role, deleted_at = w.deleted_at from was_projects w
		where w.id = p.id and (p.name, p.default_role, p.deleted_at is null) is distinct from (w.name, w.default_role, w.deleted_at is null)`
	undoLeaving  = "update workspace_members m set removed_at = null, role_id = w.role_id from was_there w where (w.workspace_id, w.user_id) = (m.workspace_id, m.user_id) and w.removed_at is null and m.removed_at is not null"
	undoRoles    = "insert into roles table was_roles on conflict do nothing"
	undoStatuses = `insert into statuses table was_statuses on conflict do nothing;
		update tasks t set status_id = w.status_id from was_tasks w where w.id = t.id and w.status_id <> t.status_id`
	undoComments = "insert into comments (id, workspace_id, project_id, task_id, author_id, body) table was_comments on conflict do nothing"
	undoViews    = "delete from views where id in (select id from was_views); insert into views table was_views"
	undoWebhooks = "delete from webhooks; insert into webhooks table was_webhooks; insert into webhook_deliveries table was_deliveries"
	undoImports  = "update imports set state = 'draft', is_trial = false, content_key = null"
	undoFiles    = "delete from files where id in (select id from loose_files); insert into files table loose_files"
	undoMembers  = `delete from project_members p where not exists (select 1 from was_members w where (w.project_id, w.user_id) = (p.project_id, p.user_id));
		insert into project_members as p table was_members on conflict (project_id, user_id) do update set role = excluded.role where p.role <> excluded.role`
)

func TestEveryEndpointAsEveryPerson(t *testing.T) {
	examples := map[string]example{
		"GET ":                          {status: 200},
		"PATCH ":                        {body: `{}`, status: 200},
		"DELETE ":                       {body: `{"name":"Wrong"}`, status: 422},
		"POST /leave":                   {path: "/leave", status: 204, undo: undoLeaving + "; " + undoMembers},
		"GET /audit":                    {path: "/audit", status: 200},
		"GET /changes":                  {path: "/changes?since=100", status: 200},
		"GET /people":                   {path: "/people", status: 200},
		"GET /members":                  {path: "/members", status: 200},
		"GET /people/{user_id}/avatar":  {path: "/people/PERSON/avatar", status: 200},
		"PATCH /members/{user_id}":      {path: "/members/" + dbtest.ID("guest2"), body: `{"role":"guest"}`, status: 204},
		"DELETE /members/{user_id}":     {path: "/members/" + dbtest.ID("guest2"), status: 204, undo: "update workspace_members set removed_at = null where user_id = '" + dbtest.ID("guest2") + "'"},
		"PUT /owners/{user_id}":         {path: "/owners/" + dbtest.ID("owner2"), status: 204},
		"DELETE /owners/{user_id}":      {path: "/owners/" + dbtest.ID("owner2"), status: 204, undo: "update workspace_members set role = 'owner' where user_id = '" + dbtest.ID("owner2") + "'"},
		"GET /members/{user_id}/access": {path: "/members/" + dbtest.ID("guest2") + "/access", status: 200},
		"GET /roles":                    {path: "/roles", status: 200},
		"POST /roles":                   {path: "/roles", body: `{"scope":"workspace","name":"New","permissions":["workspace.read"]}`, status: 200, undo: "delete from roles where name = 'New'"},
		"PATCH /roles/{id}":             {path: "/roles/" + dbtest.ID("role spare"), body: `{"name":"spare"}`, status: 204},
		"DELETE /roles/{id}":            {path: "/roles/" + dbtest.ID("role spare"), status: 204, undo: undoRoles},
		"GET /invitations":              {path: "/invitations", status: 200},
		"POST /invitations":             {path: "/invitations", body: `{"emails":["x"],"role":"member"}`, status: 200},
		"POST /invitations/{id}/resend": {path: "/invitations/" + dbtest.ID("matrix") + "/resend", status: 200},
		"DELETE /invitations/{id}":      {path: "/invitations/" + dbtest.ID("matrix"), status: 204, undo: "update invitations set cancelled_at = null where id = '" + dbtest.ID("matrix") + "'"},
		// In a project the path stands for each of them in turn.
		"GET /projects":                     {path: "/projects", status: 200},
		"GET /projects/private":             {path: "/projects/private", status: 200},
		"POST /projects":                    {path: "/projects", body: `{"key":"NEW","name":"New"}`, status: 200, undo: "delete from projects where key = 'NEW'"},
		"POST /projects/{id}/join":          {path: "/projects/" + dbtest.ID("priv") + "/join", status: 204, undo: undoMembers},
		"GET /projects/{id}":                {path: "", status: 200},
		"PATCH /projects/{id}":              {path: "", body: `{"name":"Another"}`, status: 200, undo: undoProjects, second: `{"default_role":"viewer"}`},
		"DELETE /projects/{id}":             {path: "", status: 204, undo: undoProjects},
		"POST /projects/{id}/restore":       {path: "/restore", status: 204, undo: undoProjects},
		"POST /projects/{id}/statuses":      {path: "/statuses", body: `{"name":"New","category":"todo","color":"red"}`, status: 200, undo: "delete from statuses where name = 'New'"},
		"PUT /projects/{id}/statuses/order": {path: "/statuses/order", body: `{"ids":["STATUS","OTHER"]}`, status: 204},
		"PATCH /statuses/{id}":              {body: `{"color":"pink"}`, status: 204, undo: "update statuses set color = 'gray' where color = 'pink'"},
		"DELETE /statuses/{id}":             {path: "?move_to=OTHER", status: 204, undo: undoStatuses},
		"GET /labels":                       {path: "/labels", status: 200},
		"POST /labels":                      {path: "/labels", body: `{"name":"New","color":"red"}`, status: 200, undo: "delete from labels where name = 'New'"},
		"PATCH /labels/{id}":                {path: "/labels/" + dbtest.ID("unused one"), body: `{"color":"pink"}`, status: 204},
		"DELETE /labels/{id}":               {path: "/labels/" + dbtest.ID("unused one"), status: 204, undo: "insert into labels (id, workspace_id, name, color) values ('" + dbtest.ID("unused one") + "', '" + dbtest.One + "', 'unused', 'blue') on conflict (id) do update set color = 'blue'"},
		"GET /search":                       {path: "/search?q=secret", status: 200},
		"POST /tasks/query":                 {path: "/tasks/query", body: `{}`, status: 200},
		"POST /tasks/board":                 {path: "/tasks/board", body: `{"project_id":"PROJECT"}`, status: 200},
		"GET /task-types":                   {path: "/task-types", status: 200},
		"POST /task-types":                  {path: "/task-types", body: `{"name":"New","icon":"flag","color":"red"}`, status: 200, undo: "delete from task_types where name = 'New'"},
		"PATCH /task-types/{id}":            {path: "/task-types/" + dbtest.ID("type one"), body: `{"color":"pink"}`, status: 204, undo: "update task_types set color = 'blue'"},
		"POST /tasks/{id}/links":            {path: "/links", body: `{"kind":"relates","task_id":"SECOND"}`, status: 200, undo: "delete from task_links where kind = 'relates' and from_project_id = to_project_id"},
		"DELETE /links/{id}":                {status: 204, undo: "insert into task_links table was_links on conflict do nothing"},
		"POST /tasks":                       {path: "/tasks", body: `{"project_id":"PROJECT","title":"New"}`, status: 200, undo: "delete from tasks where title = 'New'"},
		"POST /tasks/read":                  {path: "/tasks/read", body: `{"ids":["TASK"]}`, status: 200},
		"POST /tasks/bulk": {path: "/tasks/bulk", body: `{"tasks":[{"id":"TASK"}],"changes":{"priority":3}}`, status: 200, second: `{"tasks":[{"id":"TASK"}],"in_bin":true}`,
			undo: "delete from events where task_id is not null; alter table tasks disable trigger user; update tasks set version = 1, priority = 0, deleted_at = null, deleted_by = null where workspace_id = '" + dbtest.One + "'; alter table tasks enable trigger user"},
		"POST /tasks/{id}/transfer":                          {path: "/transfer", body: `{"project_id":"PROJECT"}`, second: `{"project_id":"PROJECT"}`, status: 200}, // TestTransferRights has two projects
		"POST /tasks/transfer/preview":                       {path: "/tasks/transfer/preview", body: `{"project_id":"PROJECT","task_ids":["TASK"]}`, second: `{"project_id":"PROJECT","task_ids":["TASK"]}`, status: 200},
		"GET /task-keys/{key}":                               {path: "/task-keys/NAME", status: 200},
		"POST /tasks/{id}/move":                              {path: "/move", body: `{"status_id":"OTHER"}`, status: 200, undo: undoStatuses},
		"GET /tasks/{id}":                                    {status: 200},
		"PATCH /tasks/{id}":                                  {body: `{"base_version":1,"changes":{"title":"Other"}}`, status: 200, undo: "delete from events where task_id is not null; update tasks set title = 'T' where title = 'Other'; alter table tasks disable trigger user; update tasks set version = 1; alter table tasks enable trigger user"},
		"GET /tasks/{id}/comments":                           {path: "/comments", status: 200},
		"POST /tasks/{id}/comments":                          {path: "/comments", body: `{"body":"New"}`, status: 200, undo: undoFiles, second: `{"body":"New","file_ids":["LOOSE"]}`},
		"POST /files":                                        {path: "/files?project_id=PROJECT", body: "x", status: 200},
		"POST /tasks/{id}/files":                             {path: "/files", body: `{"file_ids":["LOOSE"]}`, status: 204, undo: undoFiles},
		"GET /files/{id}/content":                            {path: "/content", status: 200},
		"GET /imports":                                       {path: "/imports", status: 200},
		"POST /imports":                                      {path: "/imports", body: `{"source":"csv"}`, status: 200},
		"GET /imports/{id}":                                  {path: "/imports/IMPORT", status: 200},
		"PUT /imports/{id}/content":                          {path: "/imports/IMPORT/content", body: "Title", status: 204, undo: undoImports},
		"PATCH /imports/{id}":                                {path: "/imports/IMPORT", body: `{"options":{},"mapping":{}}`, status: 422}, // it has no file
		"POST /imports/{id}/check":                           {path: "/imports/IMPORT/check", status: 204, undo: undoImports},
		"POST /imports/{id}/start":                           {path: "/imports/IMPORT/start", status: 422}, // it was not checked
		"POST /imports/{id}/cancel":                          {path: "/imports/IMPORT/cancel", status: 204},
		"GET /imports/{id}/problems":                         {path: "/imports/IMPORT/problems", status: 200},
		"GET /webhooks":                                      {path: "/webhooks?project_id=PROJECT", status: 200},
		"POST /webhooks":                                     {path: "/webhooks", body: `{"url":"https://new.test","event_kinds":["task.created"]}`, second: `{"project_id":"PROJECT","url":"https://new.test","event_kinds":["task.created"]}`, status: 200, undo: "delete from webhooks where url = 'https://new.test'"},
		"PATCH /webhooks/{id}":                               {path: "/webhooks/HOOK", body: `{"enabled":false}`, second: `{"enabled":false}`, status: 204, undo: undoWebhooks},
		"DELETE /webhooks/{id}":                              {path: "/webhooks/HOOK", status: 204, undo: undoWebhooks},
		"POST /webhooks/{id}/secret":                         {path: "/webhooks/HOOK/secret", status: 200},
		"POST /webhooks/{id}/test":                           {path: "/webhooks/HOOK/test", status: 204},
		"GET /webhooks/{id}/deliveries":                      {path: "/webhooks/HOOK/deliveries", status: 200},
		"POST /webhooks/{id}/deliveries/{delivery_id}/retry": {path: "/webhooks/HOOK/deliveries/AGAIN/retry", status: 204, undo: undoWebhooks},
		"GET /exports":                                       {path: "/exports", status: 200},
		"POST /exports":                                      {path: "/exports", body: `{"kind":"project","project_id":"PROJECT"}`, status: 204, undo: "delete from exports"},
		"GET /exports/{id}/content":                          {path: "/exports/" + dbtest.ID("no export") + "/content", status: 404}, // see TestExport
		"GET /fields":                                        {path: "/fields", status: 200},
		"POST /fields":                                       {path: "/fields", body: `{"name":"New","kind":"text"}`, status: 200, undo: "delete from custom_fields where name = 'New'"},
		"PATCH /fields/{id}":                                 {path: "/fields/" + dbtest.ID("spare field one"), body: `{"archived":true}`, status: 204, undo: "update custom_fields set archived_at = null"},
		"PUT /projects/{id}/fields/{field_id}":               {path: "/fields/" + dbtest.ID("field one"), body: `{"position":2,"required":false}`, status: 204, undo: "update project_fields set position = 1"}, // guests see only the fields of their projects
		"DELETE /projects/{id}/fields/{field_id}":            {path: "/fields/" + dbtest.ID("field one"), status: 204, undo: "insert into project_fields (workspace_id, project_id, field_id, position) select workspace_id, id, '" + dbtest.ID("field one") + "', 1 from projects where workspace_id = '" + dbtest.One + "' on conflict do nothing"},
		"PUT /tasks/{id}/watchers/{user_id}":                 {path: "/watchers/WATCHER", status: 204, undo: "truncate task_watchers"},
		"DELETE /tasks/{id}/watchers/me":                     {path: "/watchers/me", status: 204, undo: "truncate task_watchers"},
		"GET /notifications":                                 {path: "/notifications", status: 200},
		"GET /notification-settings":                         {path: "/notification-settings", status: 200},
		"PUT /notification-settings":                         {path: "/notification-settings", body: `{"mail":{"mentioned":true,"assigned":true,"commented":true,"status_changed":false,"reminders":true,"added_to_project":true}}`, status: 204},
		"GET /notifications/count":                           {path: "/notifications/count", status: 200},
		"POST /notifications/read":                           {path: "/notifications/read", body: `{"all":true}`, status: 200},
		"GET /views":                                         {path: "/views", status: 200},
		"POST /views":                                        {path: "/views", body: `{"name":"New","layout":"list","query":{"filter":[],"sort":[],"columns":[]}}`, status: 200, undo: "delete from views where name = 'New'"},
		"PATCH /views/{id}":                                  {path: "/views/VIEW", body: `{"layout":"calendar"}`, status: 204, undo: undoViews},
		"DELETE /views/{id}":                                 {path: "/views/VIEW", status: 204, undo: undoViews},
		"GET /files/{id}/thumbnail":                          {path: "/thumbnail", status: 200},
		"DELETE /files/{id}":                                 {status: 204, undo: "update files set deleted_at = null where deleted_at is not null"},
		"GET /tasks/{id}/history":                            {path: "/history", status: 200},
		"PATCH /comments/{id}":                               {body: `{"body":"Other"}`, status: 200},
		"DELETE /comments/{id}":                              {status: 204, undo: undoComments},
		"DELETE /tasks/{id}":                                 {status: 200, undo: "update tasks set deleted_at = null where deleted_at is not null"},
		"POST /tasks/{id}/restore":                           {path: "/restore", status: 200},
		"POST /tasks/{id}/purge":                             {path: "/purge", status: 422},
		"GET /projects/{id}/bin":                             {path: "/bin", status: 200},
		"GET /projects/{id}/members":                         {path: "/members", status: 200},
		"PUT /projects/{id}/members/{user_id}":               {path: "/members/" + dbtest.ID("extra2"), body: `{"role":"viewer"}`, status: 204, undo: undoMembers},
		"DELETE /projects/{id}/members/{user_id}":            {path: "/members/" + dbtest.ID("extra"), status: 204, undo: undoMembers},
	}
	const parts = 3 // side by side, each with its own database, because this is the slowest test
	for part := range parts {
		t.Run(fmt.Sprint(part), func(t *testing.T) {
			t.Parallel()
			as, conn := world(t, fmt.Sprint("http_matrix", part))
			// Somebody who is a viewer everywhere, somebody who is nowhere, and a copy of what the endpoints change.
			if _, err := conn.Exec(t.Context(), fmt.Sprintf(`insert into auth.users (id, email, name) values ('%[1]s', 'extra@x.test', 'extra'), ('%[3]s', 'extra2@x.test', 'extra2');
				insert into workspace_members (workspace_id, user_id, role) values ('%[2]s', '%[1]s', 'guest'), ('%[2]s', '%[3]s', 'guest');
				insert into project_members (workspace_id, project_id, user_id, role) select workspace_id, id, '%[1]s', 'viewer' from projects where workspace_id = '%[2]s';
				insert into comments (id, workspace_id, project_id, task_id, author_id, body) select t.id('comment ' || p.name || ' ' || u.name), p.workspace_id, p.id, t.id('t' || p.name), u.id, 'theirs'
			from projects p, workspace_members m join auth.users u on u.id = m.user_id where p.workspace_id = '%[2]s' and m.workspace_id = p.workspace_id;
				insert into files (id, workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key) select t.id('file ' || p.name || ' ' || u.name), p.workspace_id, p.id, t.id('t' || p.name), u.id, 'x', 'text/plain', 1, sha256('x'), 'file ' || p.name || ' ' || u.name
			from projects p, workspace_members m join auth.users u on u.id = m.user_id where p.workspace_id = '%[2]s' and m.workspace_id = p.workspace_id;
				insert into files (id, workspace_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key) select t.id('loose file ' || u.name), m.workspace_id, u.id, 'x', 'text/plain', 1, sha256('x'), 'loose file ' || u.name
			from workspace_members m join auth.users u on u.id = m.user_id where m.workspace_id = '%[2]s';
				insert into imports (id, workspace_id, source, created_by) select t.id('import ' || u.name), m.workspace_id, 'csv', u.id
			from workspace_members m join auth.users u on u.id = m.user_id where m.workspace_id = '%[2]s';
				insert into views (id, workspace_id, owner_id, name, layout, query) select t.id('view ' || u.name), m.workspace_id, u.id, 'x', 'list', '{}'
			from workspace_members m join auth.users u on u.id = m.user_id where m.workspace_id = '%[2]s'; create table was_views as select * from views where name = 'x'; create table was_links as table task_links;
				insert into webhook_deliveries (id, workspace_id, webhook_id, event_seq, event_kind, state) select t.id('again ' || id), workspace_id, id, 2, 'a', 'failed' from webhooks;
				create table was_webhooks as table webhooks; create table was_deliveries as table webhook_deliveries;
				update auth.users set avatar_key = 'picture', avatar_sha256 = sha256('x');
				update files set has_thumbnail = true; create table loose_files as select * from files where storage_key like 'loose file %%';
		create table was_projects as table projects; create table was_roles as table roles; create table was_there as table workspace_members; create table was_members as table project_members;
				create table was_comments as select id, workspace_id, project_id, task_id, author_id, body from comments; create table was_statuses as table statuses; create table was_tasks as select id, status_id from tasks`, dbtest.ID("extra"), dbtest.One, dbtest.ID("extra2"))); err != nil {
				t.Fatal(err)
			}
			// By somebody who has left, because the invitations of all others end while the endpoints are tried.
			if _, err := conn.Exec(t.Context(), "insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values ($1, $2, 'matrix@x.test', 'member', $3, now())",
				dbtest.ID("matrix"), dbtest.One, dbtest.ID("gone")); err != nil {
				t.Fatal(err)
			}
			names := map[string]string{"theirs": "PRT-1", "nothing": "NO-1"}
			for project := range dbtest.Projects {
				names[project] = value[string](t, conn, "select p.key || '-' || t.number from tasks t join projects p on p.id = t.project_id where t.id = $1", dbtest.ID("t"+project))
			}
			contents := as("owner").s.Files
			if err := files.Store(t.Context(), contents, "picture", []byte("x")); err != nil {
				t.Fatal(err)
			}
			for project := range dbtest.Projects {
				for _, key := range []string{"f" + project, files.ThumbnailKey("f" + project)} {
					if err := files.Store(t.Context(), contents, key, []byte("x")); err != nil {
						t.Fatal(err)
					}
				}
			}
			everybody := append(slices.Sorted(maps.Keys(dbtest.People)), "mixed", "gone", "other")
			// A token for each scope: of an owner, who may do everything, and of a guest, to whom a token gives no more than they have.
			if _, err := conn.Exec(t.Context(), `insert into auth.api_tokens (user_id, workspace_id, name, token_hash, scopes, expires_at)
				select t.id(who), $1, 'matrix', sha256(convert_to('tp_' || who || ' ' || scope, 'UTF8')), array[scope], now() + interval '1 hour'
				from unnest(array['owner', 'guest']) who, unnest(array['read', 'write', 'manage']) scope`, dbtest.One); err != nil {
				t.Fatal(err)
			}
			asked := 0
			endpoints := as("owner").s.endpoints
			for i, pattern := range slices.Sorted(maps.Keys(endpoints)) {
				if i%parts != part {
					continue
				}
				method, path, _ := strings.Cut(pattern, " ")
				path, ours := strings.CutPrefix(path, inWorkspace)
				if !ours || path == "/stream" { // it does not end by itself, so it has TestLiveConnection
					continue
				}
				e, ok := examples[method+" "+path]
				if !ok {
					t.Errorf("no example for the endpoint %s", pattern)
					continue
				}
				for i, permission := range access.All().Endpoints[pattern] {
					places, body := []string{""}, e.body
					if permission.Scope() == "project" {
						places = append(slices.Sorted(maps.Keys(dbtest.Projects)), "theirs", "nothing")
					}
					if i > 0 {
						body = e.second
					}
					if path == "/exports" && permission != access.ProjectExport {
						body = map[access.Permission]string{access.WorkspaceExport: `{"kind":"workspace"}`, access.AuditRead: `{"kind":"audit"}`}[permission]
					}
					moves := strings.Contains(path, "/transfer")
					if path == "/tasks/bulk" && permission == access.TasksCreate {
						moves, body = true, `{"tasks":[{"id":"TASK"}],"transfer":{"project_id":"PROJECT"}}`
					}
					for _, project := range places {
						at, hook := inside+dbtest.One+e.path, dbtest.ID("h"+project)
						if project == "" {
							at, hook = strings.TrimSuffix(at, "?project_id=PROJECT"), dbtest.ID("hook one")
						}
						switch {
						case strings.HasPrefix(path, "/statuses/{id}"):
							at = inside + dbtest.One + "/statuses/" + dbtest.ID("s"+project) + e.path
						case strings.HasPrefix(path, "/comments/{id}"):
							at = inside + dbtest.One + "/comments/COMMENT"
						case path == "/links/{id}":
							at = inside + dbtest.One + "/links/" + value[string](t, conn, "select coalesce((select id from was_links where from_task_id = $1 and to_task_id = $2), uuidv7())::text", dbtest.ID("t"+project), dbtest.ID("u"+project))
						case path == "/files/{id}":
							at = inside + dbtest.One + "/files/FILE"
						case strings.HasPrefix(path, "/files/{id}"):
							at = inside + dbtest.One + "/files/" + dbtest.ID("f"+project) + e.path
						case strings.HasPrefix(path, "/tasks/{id}"):
							at = inside + dbtest.One + "/tasks/" + dbtest.ID("t"+project) + e.path
						case project != "" && strings.HasPrefix(path, "/projects/{id}"):
							at = inside + dbtest.One + "/projects/" + dbtest.ID(project) + e.path
						}
						fill := strings.NewReplacer("STATUS", dbtest.ID("s"+project), "OTHER", dbtest.ID("d"+project), "PROJECT", dbtest.ID(project), "TASK", dbtest.ID("t"+project), "SECOND", dbtest.ID("u"+project), "HOOK", hook, "AGAIN", dbtest.ID("again "+hook), "NAME", names[project])
						at, body := fill.Replace(at), fill.Replace(body)
						for _, who := range everybody {
							status, code := e.status, ""
							expected := dbtest.Expected(who, permission, project)
							if dbtest.Projects[project].Deleted && !strings.HasPrefix(path, "/projects/") && path != "/tasks" && path != "/tasks/board" && path != "/files" && path != "/exports" && path != "/webhooks" {
								expected = access.ErrHidden // what is in a deleted project is out of sight, even for those who may restore it
							}
							if expected != nil && strings.HasPrefix(path, "/webhooks/") {
								expected = access.ErrHidden // who may not change a webhook does not see it either
							}
							if expected == nil && moves { // it needs both
								expected = cmp.Or(dbtest.Expected(who, access.TasksEdit, project), dbtest.Expected(who, access.TasksCreate, project))
							}
							if expected == nil && strings.Contains(path, "/watchers/") && dbtest.Projects[project].Archived {
								expected = access.ErrForbidden // nothing happens there of which one could hear
							}
							switch expected {
							case access.ErrForbidden:
								status, code = 403, `"code":"forbidden"`
							case access.ErrHidden:
								status, code = 404, `"code":"not_found"`
							}
							// Everybody has a comment of their own in each project. The second permission is for those of others.
							whose := project + " " + map[bool]string{true: who, false: "extra2"}[i == 0]
							theirs := strings.NewReplacer("COMMENT", dbtest.ID("comment "+whose), "FILE", dbtest.ID("file "+whose), "LOOSE", dbtest.ID("loose file "+who), "PERSON", dbtest.ID(who), "WATCHER", dbtest.ID(map[bool]string{true: who, false: "extra"}[i == 0]), "VIEW", dbtest.ID("view "+who), "IMPORT", dbtest.ID("import "+who))
							if a := as(who).send(method, theirs.Replace(at), theirs.Replace(body)); a.Code != status || !strings.Contains(a.Body.String(), code) {
								t.Errorf("%s %s as %s: %d %s, want %d %s", pattern, project, who, a.Code, a.Body, status, code)
							}
							for _, scope := range []string{"read", "write", "manage"} {
								if who != "owner" && who != "guest" || project != "" && project != "open" && project != "priv" {
									break
								}
								if method != "GET" {
									if _, err := conn.Exec(t.Context(), e.undo); err != nil {
										t.Fatal(err)
									}
								}
								status, code := status, code
								if !access.All().TokenMay(scope, pattern) {
									status, code = 403, `"detail":`
								}
								if a := as("Bearer tp_"+who+" "+scope).send(method, theirs.Replace(at), theirs.Replace(body)); a.Code != status || !strings.Contains(a.Body.String(), code) {
									t.Errorf("%s %s with a token of %s for %s: %d %s, want %d %s", pattern, project, who, scope, a.Code, a.Body, status, code)
								}
								asked++
							}
							if method != "GET" {
								if _, err := conn.Exec(t.Context(), e.undo); err != nil {
									t.Fatal(err)
								}
							}
							asked++
						}
					}
				}
			}
			for left := range examples {
				method, path, _ := strings.Cut(left, " ")
				if _, ok := endpoints[method+" "+inWorkspace+path]; !ok {
					t.Errorf("an example for %q, which the server does not have", left)
				}
			}
			t.Logf("%d requests", asked)
		})
	}
}

// The nightly cleaning has taken the counter of the workspace, and then writes an event that names the workspace.
func TestNewNameDuringCleaning(t *testing.T) {
	_, conn, ask := space(t, "http_name_during_cleaning")
	cleaning, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	do := func(sql string) {
		t.Helper()
		if _, err := cleaning.Exec(t.Context(), sql, dbtest.One); err != nil {
			t.Fatal(err)
		}
	}
	do("select from workspace_counters where workspace_id = $1 for update")
	answer := make(chan *httptest.ResponseRecorder, 1)
	go func() { answer <- ask("owner", "PATCH", "", `{"name":"Uno"}`) }()
	for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
		if err := cleaning.QueryRow(t.Context(), "select count(*) from pg_locks where not granted").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if len(answer) > 0 {
			t.Fatal("it did not wait for the counter", (<-answer).Body)
		}
	}
	do("select from workspaces where id = $1 for key share nowait")
	if err := cleaning.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a := <-answer; a.Code != 200 {
		t.Errorf("%d %s", a.Code, a.Body)
	}
}
