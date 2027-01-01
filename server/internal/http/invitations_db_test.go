package http

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

const (
	show   = "/api/v1/invitations/show"
	accept = "/api/v1/invitations/accept"
)

func signed(t *testing.T, purpose crypto.Purpose, id string) string {
	t.Helper()
	token, err := crypto.SignLink(dbtest.Key, purpose, uuid.MustParse(id))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// The answer to an address that got no invitation holds null, and clients trust the description.
func TestDescriptionOfInvitedItem(t *testing.T) {
	s, _ := newServer()
	description, err := json.Marshal(s.api.OpenAPI().Components.Schemas.Map()["InvitedItem"].Properties["invitation"])
	if want := `"anyOf":[{"$ref":"#/components/schemas/SentInvitation"},{"type":"null"}]`; err != nil || !strings.Contains(string(description), want) {
		t.Errorf("%s, %v, want %s", description, err, want)
	}
}

func TestInviting(t *testing.T) {
	as, conn := world(t, "http_inviting")
	admin, personnel := as("admin"), as("personnel")
	admin.s.Mails = true
	const at = "/invitations"
	path := inside + dbtest.One + at
	// "new" has an invitation that is too old but open, and stands here twice.
	a := admin.want("POST", path, `{"emails":[" New@x.test","nonsense","member@x.test","new@x.test","second@x.test","gone@x.test"],"role":"member"}`, 200, "")
	var got struct {
		Items []struct {
			Email, Result string
			Invitation    *struct {
				ID   string
				Link *string
			}
		}
	}
	if err := json.Unmarshal(a.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	var results []string
	for _, i := range got.Items {
		results = append(results, i.Email+" "+i.Result)
		if (i.Invitation != nil) != (i.Result == "sent") || i.Invitation != nil && i.Invitation.Link != nil {
			t.Errorf("%+v", i)
		}
	}
	if want := []string{" New@x.test sent", "nonsense invalid", "member@x.test member", "new@x.test invited", "second@x.test sent", "gone@x.test sent"}; !slices.Equal(results, want) {
		t.Fatalf("results %q, want %q", results, want)
	}
	wantEvents(t, conn, `admin invitation.cancelled admins audit 192.0.2.7 web`, `admin invitation.created admins audit 192.0.2.7 web {"role": "member"}`,
		`admin invitation.created admins audit 192.0.2.7 web {"role": "member"}`, `admin invitation.created admins audit 192.0.2.7 web {"role": "member"}`)
	mails := func() int {
		return value[int](t, conn, "select count(*) from river.river_job where args->>'mail' = 'invitation'")
	}
	if n := mails(); n != 3 {
		t.Errorf("%d mails, want 3", n)
	}
	first := got.Items[0].Invitation.ID
	if s := value[string](t, conn, "select concat_ws(' ', subject_id) from events where workspace_id = $1 and seq = 102", dbtest.One); s != first {
		t.Errorf("the event is about %s, want %s", s, first)
	}

	many := func(n int) string { return `{"emails":["x"` + strings.Repeat(`,"x"`, n-1) + `],"role":"member"}` }
	for _, c := range []struct {
		by                 *browser
		method, path, body string
		status             int
		part               string
	}{
		{admin, "POST", path, many(50), 200, `"invalid"`},
		{admin, "POST", path, many(51), 422, `"field":"emails"`},
		{admin, "POST", path, `{"emails":[],"role":"member"}`, 422, `"field":"emails"`},
		{admin, "POST", path, `{"emails":["a@x.test"],"role":"owner"}`, 422, `"field":"role"`},
		{admin, "POST", path, `{"emails":["a@x.test"],"role":"guest"}`, 422, `"field":"project_id"`},
		{personnel, "POST", path, `{"emails":["a@x.test"],"role":"admin"}`, 403, `"forbidden"`}, // more than they have
		{personnel, "POST", path, `{"emails":["a@x.test"],"role":"member"}`, 200, `"sent"`},
		{admin, "POST", path, `{"emails":["boss@x.test"],"role":"admin"}`, 200, `"sent"`},
		{personnel, "POST", path + "/" + first + "/resend", "", 200, `"link":null`},
		{as("member"), "POST", path + "/" + first + "/resend", "", 403, `"forbidden"`},
		{admin, "POST", path + "/" + dbtest.ID("invitation two") + "/resend", "", 404, `"not_found"`}, // of another workspace
		{admin, "DELETE", path + "/" + dbtest.ID("invitation two"), "", 404, `"not_found"`},
		{admin, "DELETE", path + "/" + first, "", 204, ""},
		{admin, "DELETE", path + "/" + first, "", 404, `"not_found"`},
		{admin, "POST", path + "/" + first + "/resend", "", 404, `"not_found"`},
		{admin, "GET", path, "", 200, `"email":"boss@x.test","role":"admin","project_id":null,"project_role":null,"invited_by":"` + dbtest.ID("admin") + `"`},
	} {
		c.by.want(c.method, c.path, c.body, c.status, c.part)
	}
	wantEvents(t, conn, `personnel invitation.created admins audit 192.0.2.7 web {"role": "member"}`,
		`admin invitation.created admins audit 192.0.2.7 web {"role": "admin"}`, `admin invitation.cancelled admins audit 192.0.2.7 web`)
	if list := admin.want("GET", path, "", 200, "").Body.String(); strings.Contains(list, `"new@x.test"`) {
		t.Errorf("a cancelled one is listed: %s", list)
	}
	if n := mails(); n != 6 {
		t.Errorf("%d mails, want 6", n)
	}

	// An admin's invitation is prolonged only by somebody who could send it, but everybody here may cancel it.
	boss := value[string](t, conn, "update invitations set expires_at = now() - interval '1 day' where email = 'boss@x.test' returning id::text")
	for range 3 { // and these do not count
		personnel.want("POST", path+"/"+boss+"/resend", "", 403, `"forbidden"`)
	}
	for range 3 {
		admin.want("POST", path+"/"+boss+"/resend", "", 200, `"expires_at"`)
	}
	sent := mails()
	admin.want("POST", path+"/"+boss+"/resend", "", 429, `"too_many_requests"`)
	if n := mails(); n != sent || n != 9 {
		t.Errorf("%d mails before and %d after the fourth time in an hour, want 9", sent, n)
	}
	if days := value[int](t, conn, "select round(extract(epoch from expires_at - now()) / 86400)::int from invitations where id = $1", boss); days != 7 {
		t.Errorf("sent again for %d days, want 7", days)
	}
	personnel.want("DELETE", path+"/"+boss, "", 204, "")

	// Without a mail server there is a link instead, and it is not the one that a mail contains.
	admin.s.Mails = false
	before := mails()
	copied := `"link":"https://example.com/invite#`
	admin.want("POST", path, `{"emails":["copy@x.test"],"role":"member"}`, 200, copied)
	id := value[string](t, conn, "select id::text from invitations where email = 'copy@x.test' and last_sent_at is null")
	for range 3 { // no mail, so no limit
		admin.want("POST", path+"/"+id+"/resend", "", 200, copied)
	}
	if a := admin.want("POST", path+"/"+id+"/resend", "", 200, copied+signed(t, crypto.LinkInviteCopy, id)); strings.Contains(a.Body.String(), signed(t, crypto.LinkInvite, id)) || mails() != before {
		t.Errorf("a link that counts as mailed, or a mail: %s", a.Body)
	}
}

func TestAccepting(t *testing.T) {
	open, exec, log := office(t, "http_accepting")
	ann := open()
	ann.signIn(annsPassword) // a member of One, which "owner" invites to
	exec("update workspace_members set removed_at = now() where user_id = $1 and workspace_id = $2", dbtest.ID("both"), dbtest.One)
	exec("update auth.users set name = 'Olga' where id = $1", dbtest.ID("owner"))
	invite := func(email string) (id string) {
		t.Helper()
		id = uuid.NewString()
		exec("insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values ($1, $2, $3, 'admin', $4, now() + interval '7 days')", id, dbtest.One, email, dbtest.ID("owner"))
		return id
	}
	body := func(token, account, more string) string {
		return fmt.Sprintf(`{"token":%q,"account":%q%s}`, token, account, more)
	}
	newAccount := fmt.Sprintf(`,"name":" Bob ","password":%q`, newPassword)
	withPassword := fmt.Sprintf(`,"password":%q`, annsPassword)
	const joined, isAdmin = `{"joined":true,"needs":"nothing","slug":"one"}`, `"slug":"one","role":"admin"`

	// A new account.
	bob := open()
	mailed := signed(t, crypto.LinkInvite, invite("bob@example.com"))
	bob.want("POST", show, fmt.Sprintf(`{"token":%q}`, mailed), 200, `{"workspace":"One","invited_by":"Olga","email":"bob@example.com","role":"admin","project":null,"account_exists":false,"signed_in_as":null,"confirm":false}`)
	bob.want("POST", accept, body(mailed, "new", `,"name":"","password":"short"`), 422, `[{"field":"name","code":"invalid"`)
	bob.want("POST", accept, body(mailed, "password", withPassword), 422, `"field":"password","code":"wrong"`)
	bob.want("POST", accept, body(mailed, "signed_in", ""), 401, `"not_signed_in"`)
	bob.want("POST", accept, body(mailed, "new", newAccount), 200, joined)
	bob.want("GET", "/api/v1/me", "", 200, isAdmin)
	bob.want("GET", "/api/v1/me/security-events", "", 200, `"kind":"account_created"`)
	bob.want("GET", inside+dbtest.One+"/members", "", 200, `"name":"Bob","avatar":null,"email":"bob@example.com","role":"admin"`)

	// An existing account, signed out. Ann was a member before.
	phone := open()
	mailed = signed(t, crypto.LinkInvite, invite("ann@example.com"))
	phone.want("POST", show, fmt.Sprintf(`{"token":%q}`, mailed), 200, `"account_exists":true`)
	phone.want("POST", accept, body(mailed, "new", newAccount), 422, `{"field":"account","code":"exists"`)
	phone.want("POST", accept, body(mailed, "password", `,"password":"guess"`), 422, `"field":"password","code":"wrong"`)
	if phone.cookie != "" {
		t.Error("signed in without the password")
	}
	phone.want("POST", accept, body(mailed, "password", withPassword), 200, joined)
	phone.want("GET", "/api/v1/me", "", 200, isAdmin)

	// The limits are those of the sign-in.
	exec("update workspace_members set removed_at = now() where user_id = $1 and workspace_id = $2", dbtest.ID("both"), dbtest.One)
	mailed = signed(t, crypto.LinkInvite, invite("ann@example.com"))
	guesser := open()
	for range 5 {
		guesser.want("POST", accept, body(mailed, "password", `,"password":"guess"`), 422, `"wrong"`)
	}
	guesser.want("POST", accept, body(mailed, "password", withPassword), 429, `"too_many_requests"`)

	const asAnn = `,"signed_in_as":"ann@example.com"`
	// An existing account, signed in. A copied link is enough for the account that has the address.
	copied := signed(t, crypto.LinkInviteCopy, mailed[:36])
	// The page showed somebody else, and the session has changed since in another tab.
	ann.want("POST", accept, body(copied, "signed_in", `,"signed_in_as":"work@example.com"`), 422, `"code":"other_address"`)
	ann.want("POST", accept, body(copied, "signed_in", asAnn), 200, joined)
	ann.want("GET", "/api/v1/me", "", 200, isAdmin)

	// Signed in with another address: only if the person says so, and only with the mailed link.
	id := invite("work@example.com")
	mailed, copied = signed(t, crypto.LinkInvite, id), signed(t, crypto.LinkInviteCopy, id)
	ann.want("POST", show, fmt.Sprintf(`{"token":%q}`, mailed), 200, `"signed_in_as":"ann@example.com","confirm":false`)
	ann.want("POST", accept, body(mailed, "signed_in", ""), 422, `{"field":"account","code":"other_address","message":"You are signed in as ann@example.com, and the invitation is for work@example.com. Open its link again to choose"`)
	ann.want("POST", accept, body(mailed, "signed_in", asAnn), 422, `{"field":"account","code":"member"`)
	exec("update workspace_members set removed_at = now() where user_id = $1 and workspace_id = $2", dbtest.ID("both"), dbtest.One)

	// A copied link does not prove the address.
	eve := open()
	eve.s.Mails = true
	eve.want("POST", show, fmt.Sprintf(`{"token":%q}`, copied), 200, `"confirm":true`)
	eve.want("POST", accept, body(copied, "new", newAccount), 200, `{"joined":false,"needs":"nothing","slug":"one"}`)
	ann.want("POST", accept, body(copied, "signed_in", asAnn), 200, `{"joined":false,"needs":"nothing","slug":"one"}`)
	eve.want("POST", accept, body(copied, "new", ""), 200, `"joined":false`)
	eve.want("POST", accept, body(copied, "new", ""), 429, `"too_many_requests"`)
	eve.want("GET", "/api/v1/me", "", 401, "")
	ann.want("GET", inside+dbtest.One, "", 404, "")
	ann.want("POST", accept, body(mailed, "signed_in", asAnn), 200, joined) // the link from that mail
	ann.want("GET", inside+dbtest.One, "", 200, `"role":"admin"`)

	// Unless there is no mail server, because then nobody could ever prove one.
	eve.s.Mails = false
	copied = signed(t, crypto.LinkInviteCopy, invite("eve@example.com"))
	eve.want("POST", show, fmt.Sprintf(`{"token":%q}`, copied), 200, `"confirm":false`)
	eve.want("POST", accept, body(copied, "new", newAccount), 200, joined)
	eve.want("GET", "/api/v1/me", "", 200, isAdmin)
	exec("update workspace_members set removed_at = now() where user_id = $1 and workspace_id = $2", dbtest.ID("both"), dbtest.One)
	copied = signed(t, crypto.LinkInviteCopy, invite("job@example.com"))
	ann.want("POST", accept, body(copied, "signed_in", ""), 422, `"code":"other_address"`)
	ann.want("POST", accept, body(copied, "signed_in", asAnn), 200, joined)

	for _, secret := range []string{"example.com", newPassword, annsPassword, mailed, copied} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the log contains %q", secret)
		}
	}
}

func TestInvitationsThatDoNotWork(t *testing.T) {
	open, exec, _ := office(t, "http_ended")
	exec("update auth.users set name = 'Olga' where id = $1", dbtest.ID("owner"))
	id := dbtest.ID("invitation one")
	reset := fmt.Sprintf("update invitations set accepted_at = null, cancelled_at = null, expires_at = now() + interval '1 day', invited_by = '%s' where id = '%s'", dbtest.ID("owner"), id)
	set := func(what string) string { return fmt.Sprintf("update invitations set %s where id = '%s'", what, id) }
	for _, c := range []struct{ change, back, code, message string }{
		{set("accepted_at = now()"), "", "used", "This invitation was used already. If it was you, sign in. Otherwise ask Olga for a new one"},
		{set("cancelled_at = now()"), "", "cancelled", "This invitation was cancelled. Ask Olga for a new one"},
		{set("expires_at = now() - interval '1 minute'"), "", "too_old", "This invitation is too old. Ask Olga for a new one"},
		{fmt.Sprintf("update workspace_members set removed_at = now() where user_id = '%s'", dbtest.ID("owner")), "update workspace_members set removed_at = null where role = 'owner'",
			"cancelled", "This invitation was cancelled. Ask somebody who manages One for a new one"},
		{"update workspaces set deleted_at = now() where slug = 'one'", "update workspaces set deleted_at = null", "workspace_deleted", "The workspace One was deleted. If you still need it, ask Olga"},
	} {
		exec(reset)
		exec(c.change)
		token := signed(t, crypto.LinkInvite, id)
		want := fmt.Sprintf(`"errors":[{"field":"token","code":%q,"message":%q}]`, c.code, c.message)
		b := open()
		b.want("POST", show, fmt.Sprintf(`{"token":%q}`, token), 422, want)
		b.want("POST", accept, fmt.Sprintf(`{"token":%q,"account":"new","name":"Bob","password":%q}`, token, newPassword), 422, want)
		exec(c.back)
	}

	// A link that was never valid tells nothing, and 20 of them are enough. Right ones do not count.
	exec(reset)
	b, right := open(), fmt.Sprintf(`{"token":%q}`, signed(t, crypto.LinkInvite, id))
	const nothing = `"errors":[{"field":"token","code":"ended","message":"This link does not work any more. Ask for a new one"}]`
	for i := range 20 {
		b.want("POST", show, right, 200, `"One"`)
		token := []string{id, signed(t, crypto.LinkReset, id), signed(t, crypto.LinkInvite, uuid.NewString()), ""}[i%4]
		path, body := show, fmt.Sprintf(`{"token":%q}`, token)
		if i%2 == 1 {
			path, body = accept, fmt.Sprintf(`{"token":%q,"account":"new"}`, token)
		}
		b.want("POST", path, body, 422, nothing)
	}
	b.want("POST", show, right, 429, `"too_many_requests"`)
	b.want("POST", accept, strings.TrimSuffix(right, "}")+`,"account":"new"}`, 429, `"too_many_requests"`)
	open().want("POST", show, right, 200, `"One"`)
}

// Two people with the same link, again and again, because the moment is short. Also somebody who cancels it meanwhile.
func TestTwoAcceptAtOnce(t *testing.T) {
	open, exec, _ := office(t, "http_accept_twice")
	ann, owner := open(), open()
	ann.signIn(annsPassword)
	exec("update auth.users set email = 'boss@example.com', password_hash = (select password_hash from auth.users where id = $1) where id = $2", dbtest.ID("both"), dbtest.ID("owner"))
	owner.want("POST", "/api/v1/auth/sign-in", fmt.Sprintf(`{"email":"boss@example.com","password":%q}`, annsPassword), 200, "")
	conflicts := 0
	for i := range 10 {
		exec("update workspace_members set removed_at = now() where user_id = $1 and workspace_id = $2", dbtest.ID("both"), dbtest.One)
		id := uuid.NewString()
		exec("insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values ($1, $2, $3, 'member', $4, now() + interval '7 days')", id, dbtest.One, fmt.Sprintf("bob%d@example.com", i), dbtest.ID("owner"))
		token := signed(t, crypto.LinkInvite, id)
		bob := open()
		var all sync.WaitGroup
		answers := make([]*httptest.ResponseRecorder, 3)
		all.Go(func() {
			answers[0] = ann.send("POST", accept, fmt.Sprintf(`{"token":%q,"account":"signed_in","signed_in_as":"ann@example.com"}`, token))
		})
		all.Go(func() {
			answers[1] = bob.send("POST", accept, fmt.Sprintf(`{"token":%q,"account":"new","name":"Bob","password":%q}`, token, newPassword))
		})
		if i%2 == 1 {
			all.Go(func() { answers[2] = owner.send("DELETE", inside+dbtest.One+"/invitations/"+id, "") })
		} else {
			answers[2] = httptest.NewRecorder()
			answers[2].Code = 404
		}
		all.Wait()
		won := 0
		for _, a := range answers {
			switch {
			case a.Code == 200 || a.Code == 204:
				won++
			case a.Code == 422 && (strings.Contains(a.Body.String(), `"used"`) || strings.Contains(a.Body.String(), `"cancelled"`)):
				conflicts++
			case a.Code != 404:
				t.Errorf("answer %d %s", a.Code, a.Body)
			}
		}
		if won != 1 {
			t.Errorf("round %d: %d won, want 1", i, won)
		}
	}
	t.Logf("%d were told that the invitation is gone", conflicts)
}

// The invitations of somebody who leaves or gets another role end, and each of them has its event in the same change.
func TestInvitationsEndWithTheirPerson(t *testing.T) {
	as, conn := world(t, "http_end_with")
	if _, err := conn.Exec(t.Context(), "delete from invitations"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		by, method, path, person, body string
		invites, end                   int
	}{
		{"owner", "PUT", "/owners/", "admin", "", 2, 0},
		{"owner", "DELETE", "/owners/", "admin", "", 1, 3}, // with the two from before
		{"owner", "PATCH", "/members/", "admin", `{"role":"member"}`, 2, 2},
		{"owner", "DELETE", "/members/", "admin2", "", 1001, 1001}, // more numbers than the database gives at once
		{"personnel", "POST", "/leave", "personnel", "", 2, 2},
	} {
		// The first one is too old already, but nobody has cancelled it.
		if _, err := conn.Exec(t.Context(), `insert into invitations (workspace_id, email, role, invited_by, expires_at)
			select $1, gen_random_uuid() || '@x.test', 'member', $2, now() + (n - 1.5) * interval '1 day' from generate_series(1, $3::int) n`, dbtest.One, dbtest.ID(c.person), c.invites); err != nil {
			t.Fatal(err)
		}
		before := value[int64](t, conn, "select last_seq from workspace_counters where workspace_id = $1", dbtest.One)
		path := c.path
		if path != "/leave" {
			path += dbtest.ID(c.person)
		}
		as(c.by).want(c.method, inside+dbtest.One+path, c.body, 204, "")
		const ended = `select concat_ws(' ', count(*), count(distinct i.id), count(*) filter (where i.cancelled_at = e.created_at and i.invited_by = $3 and e.actor_id = $4))
			from events e left join invitations i on i.id = e.subject_id where e.workspace_id = $1 and e.seq > $2 and e.kind = 'invitation.cancelled'`
		if got, want := value[string](t, conn, ended, dbtest.One, before, dbtest.ID(c.person), dbtest.ID(c.by)), fmt.Sprint(c.end, " ", c.end, " ", c.end); got != want {
			t.Errorf("%s %s%s: events, invitations, right ones: %s, want %s", c.method, c.path, c.person, got, want)
		}
		if open := value[int](t, conn, "select count(*) from invitations where invited_by = $1 and cancelled_at is null", dbtest.ID(c.person)); (open == 0) != (c.end > 0) {
			t.Errorf("%s %s%s: %d are still open", c.method, c.path, c.person, open)
		}
	}
}

// An admin invites and becomes a member at the same moment. Both wait at the counter of the events, so that they overlap.
func TestAdminBecomesMemberWhileInviting(t *testing.T) {
	as, conn := world(t, "http_invite_demoted")
	exec := func(sql string) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	invite := func() int {
		return as("admin").send("POST", inside+dbtest.One+"/invitations", `{"emails":["friend@x.test"],"role":"admin"}`).Code
	}
	demote := func() int {
		return as("owner").send("PATCH", inside+dbtest.One+"/members/"+dbtest.ID("admin"), `{"role":"member"}`).Code
	}
	for _, c := range []struct {
		name  string
		both  [2]func() int
		codes [2]int
	}{
		{"the invitation comes first", [2]func() int{invite, demote}, [2]int{200, 204}},
		{"the invitation comes second", [2]func() int{demote, invite}, [2]int{204, 403}},
	} {
		exec("update workspace_members set role = 'admin' where user_id = '" + dbtest.ID("admin") + "'")
		exec("begin; select from workspace_counters where workspace_id = '" + dbtest.One + "' for update")
		var all sync.WaitGroup
		var codes [2]int
		for i, do := range c.both {
			all.Go(func() { codes[i] = do() })
			for end := time.Now().Add(4 * time.Second); value[int](t, conn, "select count(*) from pg_locks where not granted") <= i; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("%s: request %d does not wait", c.name, i+1)
				}
			}
		}
		exec("commit")
		all.Wait()
		if codes != c.codes {
			t.Errorf("%s: answers %v, want %v", c.name, codes, c.codes)
		}
		if open := value[int](t, conn, "select count(*) from invitations where email = 'friend@x.test' and cancelled_at is null"); open != 0 {
			t.Errorf("%s: it is still open", c.name)
		}
	}
}

// Something happens to the invitation after it was looked at and before the person is in.
func TestAcceptingAfterAChange(t *testing.T) {
	as, conn := world(t, "http_accept_change")
	for _, c := range []struct{ by, change, code string }{
		{"admin", "update workspace_members set removed_at = now() where workspace_id = $1 and role = 'admin'", "cancelled"},
		{"owner", "update workspaces set deleted_at = now() where id = $1", "workspace_deleted"},
	} {
		id, ctx := uuid.NewString(), t.Context()
		if _, err := conn.Exec(ctx, "insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values ($1, $2, 'bob@example.com', 'member', $3, now() + interval '7 days')", id, dbtest.One, dbtest.ID(c.by)); err != nil {
			t.Fatal(err)
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1, 0))", dbtest.One); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, c.change, dbtest.One); err != nil {
			t.Fatal(err)
		}
		bob, answer := as(""), make(chan *httptest.ResponseRecorder, 1)
		body := fmt.Sprintf(`{"token":%q,"account":"new","name":"Bob","password":%q}`, signed(t, crypto.LinkInvite, id), newPassword)
		go func() { answer <- bob.send("POST", accept, body) }()
		for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
			if err := tx.QueryRow(ctx, "select count(*) from pg_locks where locktype = 'advisory' and not granted").Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			select {
			case a := <-answer:
				t.Fatalf("%s: it did not wait: %d %s", c.code, a.Code, a.Body)
			default:
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if a := <-answer; a.Code != 422 || !strings.Contains(a.Body.String(), fmt.Sprintf(`"field":"token","code":%q`, c.code)) {
			t.Errorf("%d %s, want %s", a.Code, a.Body, c.code)
		}
		if n := value[int](t, conn, "select count(*) from auth.users where email = 'bob@example.com'"); n != 0 {
			t.Errorf("%s: an account was made", c.code)
		}
	}
}

// Sending again waits for other changes of the workspace. Meanwhile it must not keep the connections that everybody needs.
func TestOthersWhileSendingAgain(t *testing.T) {
	as, conn := world(t, "http_resend_waits")
	as("admin").s.Mails = true
	ctx := t.Context()
	var ids [8]string
	for i := range ids {
		ids[i] = value[string](t, conn, "insert into invitations (workspace_id, email, role, invited_by, expires_at) values ($1, $2, 'member', $3, now() + interval '7 days') returning id::text",
			dbtest.One, fmt.Sprintf("bob%d@example.com", i), dbtest.ID("owner"))
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1, 0))", dbtest.One); err != nil {
		t.Fatal(err)
	}
	answers := make(chan *httptest.ResponseRecorder, len(ids))
	for _, id := range ids {
		go func() { answers <- as("admin").send("POST", inside+dbtest.One+"/invitations/"+id+"/resend", "") }()
	}
	for waiting := 0; waiting < 6; time.Sleep(10 * time.Millisecond) { // as many as there are connections for accounts
		if err := tx.QueryRow(ctx, "select count(*) from pg_locks where locktype = 'advisory' and not granted").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		select {
		case a := <-answers:
			t.Fatalf("it did not wait: %d %s", a.Code, a.Body)
		default:
		}
	}
	start := time.Now()
	as("member").want("GET", "/api/v1/me", "", 200, "")
	if took := time.Since(start); took > time.Second {
		t.Errorf("somebody else waited %v", took)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range ids {
		if a := <-answers; a.Code != 200 {
			t.Errorf("sent again: %d %s", a.Code, a.Body)
		}
	}
}

// Whoever comes back gets the role of the invitation, and nothing of the one from before.
func TestComingBack(t *testing.T) {
	open, exec, _ := office(t, "http_coming_back")
	ann := open()
	ann.signIn(annsPassword)
	for _, role := range []string{"member", "admin"} {
		id := uuid.NewString()
		exec("update workspace_members set role = 'member', role_id = $3, removed_at = now() where workspace_id = $1 and user_id = $2", dbtest.One, dbtest.ID("both"), dbtest.ID("role auditor"))
		exec("insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values ($1, $2, 'ann@example.com', $3, $4, now() + interval '7 days')", id, dbtest.One, role, dbtest.ID("owner"))
		ann.want("POST", accept, fmt.Sprintf(`{"token":%q,"account":"signed_in","signed_in_as":"ann@example.com"}`, signed(t, crypto.LinkInvite, id)), 200, `"joined":true`)
		// Fails with a division by zero if there is no such row.
		exec("select 1 / count(*) from workspace_members where workspace_id = $1 and user_id = $2 and role = $3 and role_id is null and removed_at is null", dbtest.One, dbtest.ID("both"), role)
	}
}
