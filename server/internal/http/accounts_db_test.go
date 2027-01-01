package http

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/crypto/argon2"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const (
	annsPassword = "kettle orbit lantern"
	newPassword  = "seven quiet harbours"
)

// browser sends requests with the cookie that the server has given it.
type browser struct {
	*testing.T
	s      *Server
	ip     string
	cookie string
}

func (b *browser) send(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = b.ip + ":1234"
	r.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:148.0) Gecko/20100101 Firefox/148.0")
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if strings.Contains(path, "/files?") || strings.HasSuffix(path, "/content") || strings.HasSuffix(path, "/avatar") && method == "PUT" {
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("Content-Disposition", `attachment; filename="x"`)
	}
	if strings.HasPrefix(b.cookie, "Bearer ") {
		r.Header.Set("Authorization", b.cookie)
	} else if b.cookie != "" {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: b.cookie})
	}
	a := send(b.s, r)
	for _, c := range a.Result().Cookies() {
		b.cookie = c.Value
	}
	return a
}

// want sends a request and compares the status and a part of the answer.
func (b *browser) want(method, path, body string, status int, part string) *httptest.ResponseRecorder {
	b.Helper()
	a := b.send(method, path, body)
	if a.Code != status || !strings.Contains(a.Body.String(), part) {
		b.Errorf("%s %s %s: %d %s, want %d with %s", method, path, body, a.Code, a.Body, status, part)
	}
	return a
}

func (b *browser) signIn(password string) {
	b.Helper()
	b.want("POST", "/api/v1/auth/sign-in", fmt.Sprintf(`{"email":"Ann@example.com","password":%q}`, password), 200, `{"needs":"nothing"}`)
}

// office is a server with Ann, who has a password. open gives another browser, each in a network of its own.
func office(t *testing.T, name string) (open func() *browser, exec func(string, ...any), log *lines) {
	d, admin := dbtest.Open(t, name)
	dbtest.Fill(t, admin)
	conn := dbtest.Connect(t, admin)
	exec = func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Takes almost no time to check.
	encode, salt := base64.RawStdEncoding.EncodeToString, []byte("some salt")
	exec("update auth.users set email = 'ann@example.com', name = 'Ann', password_hash = $2 where id = $1", dbtest.ID("both"),
		fmt.Sprintf("$argon2id$v=19$m=8,t=1,p=1$%s$%s", encode(salt), encode(argon2.IDKey([]byte(annsPassword), salt, 1, 8, 1, 32))))
	log = &lines{}
	s := newServerWith(Parts{Log: slog.New(slog.NewJSONHandler(log, nil)), DB: d, Accounts: identity.NewAccounts(d, dbtest.Key)})
	networks := 0
	return func() *browser { networks++; return &browser{t, s, fmt.Sprintf("192.0.2.%d", networks), ""} }, exec, log
}

func TestSignInAndOut(t *testing.T) {
	open, exec, log := office(t, "http_sign_in")
	ann, stranger := open(), open()
	wrong := ann.want("POST", "/api/v1/auth/sign-in", `{"email":"ann@example.com","password":"guess"}`, 422, `"errors":[{"field":"password","code":"wrong"`)
	unknown := stranger.want("POST", "/api/v1/auth/sign-in", `{"email":"nobody@example.com","password":"guess"}`, 422, `"code":"wrong"`)
	withoutID := func(a *httptest.ResponseRecorder) string { return strings.Split(a.Body.String(), `"request_id"`)[0] }
	if withoutID(wrong) != withoutID(unknown) || len(wrong.Result().Cookies())+len(unknown.Result().Cookies()) != 0 {
		t.Errorf("the answers tell who has an account:\n%s\n%s", wrong.Body, unknown.Body)
	}
	for range 4 {
		stranger.want("POST", "/api/v1/auth/sign-in", `{"email":"nobody@example.com","password":"guess"}`, 422, `"wrong"`)
	}
	if a := stranger.want("POST", "/api/v1/auth/sign-in", `{"email":"nobody@example.com","password":"guess"}`, 429, `"too_many_requests"`); a.Header().Get("Retry-After") != "60" && a.Header().Get("Retry-After") != "59" { // a slow computer needs a second until here
		t.Errorf("Retry-After: %s", a.Header().Get("Retry-After"))
	}
	stranger.want("POST", "/api/v1/auth/sign-in", `{"email":"nobody@example.com"}`, 422, `"field":"password","code":"required"`)
	stranger.want("GET", "/api/v1/me", "", 401, `"not_signed_in"`)

	a := ann.want("POST", "/api/v1/auth/sign-in", `{"email":" ANN@example.com","password":"`+annsPassword+`"}`, 200, `{"needs":"nothing"}`)
	token := ann.cookie
	if got, want := a.Header().Values("Set-Cookie"), []string{"__Host-taskpro=" + token + "; Path=/; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax"}; !slices.Equal(got, want) || len(token) < 43 {
		t.Errorf("cookie %q, want %q", got, want)
	}
	ann.want("GET", "/api/v1/me", "", 200, `"email":"ann@example.com","name":"Ann","locale":"en"`)
	if a := ann.want("POST", "/api/v1/auth/sign-out", "", 204, ""); a.Header().Get("Set-Cookie") != "__Host-taskpro=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Lax" {
		t.Errorf("sign-out sets %q", a.Header().Get("Set-Cookie"))
	}
	ann.cookie = token // somebody has kept it
	ann.want("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	ann.want("POST", "/api/v1/auth/sign-out", "", 401, `"not_signed_in"`)

	ann.signIn(annsPassword)
	exec("update auth.users set deactivated_at = now() where id = $1", dbtest.ID("both"))
	ann.want("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	for _, secret := range []string{"ann@example.com", "guess", "kettle", token, "192.0.2."} {
		if strings.Contains(strings.ToLower(log.String()), strings.ToLower(secret)) {
			t.Errorf("the log contains %q", secret)
		}
	}
}

func TestOwnProfile(t *testing.T) {
	open, _, _ := office(t, "http_profile")
	ann := open()
	ann.signIn(annsPassword)
	var me struct {
		Workspaces []struct{ Slug, Role string }
	}
	if err := json.Unmarshal(ann.want("GET", "/api/v1/me", "", 200, `"is_instance_admin":false`).Body.Bytes(), &me); err != nil || fmt.Sprint(me.Workspaces) != "[{one member} {three member} {two admin}]" {
		t.Errorf("workspaces %v, %v", me.Workspaces, err)
	}
	for _, c := range []struct {
		body   string
		status int
		part   string
	}{
		{`{"name":" Ann Lee "}`, 200, `"name":"Ann Lee","locale":"en"`},
		{`{"timezone":"Asia/Kolkata"}`, 200, `"name":"Ann Lee","locale":"en","timezone":"Asia/Kolkata"`},
		{`{}`, 200, `"name":"Ann Lee","locale":"en","timezone":"Asia/Kolkata"`},
		{`{"name":null}`, 422, `{"field":"name","code":"required"`},
		{`{"name":"","timezone":"Mars"}`, 422, `{"field":"name","code":"invalid","message":"This needs 1 to 100 characters in one line, with something to see and no signs that change the direction of the text"},{"field":"timezone","code":"unknown"`},
		{`{"locale":"xx"}`, 422, `{"field":"locale","code":"unknown"`},
		{`{"name":7}`, 422, `{"field":"name"`},
		{`{"email":"other@example.com"}`, 422, `{"field":"email","code":"unknown"`},
	} {
		ann.want("PATCH", "/api/v1/me", c.body, c.status, c.part)
	}
	ann.want("GET", "/api/v1/me", "", 200, `"name":"Ann Lee","locale":"en","timezone":"Asia/Kolkata"`)
}

// Also right after signing in, because somebody else can sit at a computer that was left open.
func TestChangePasswordNeedsThePresentOne(t *testing.T) {
	open, exec, _ := office(t, "http_password")
	ann, phone := open(), open()
	ann.signIn(annsPassword)
	phone.signIn(annsPassword)
	const path = "/api/v1/me/password"
	change := func(present, next string) string {
		return fmt.Sprintf(`{"present_password":%q,"password":%q}`, present, next)
	}
	ann.want("POST", path, fmt.Sprintf(`{"password":%q}`, newPassword), 422, `{"field":"present_password","code":"required"`)
	ann.want("POST", path, change(annsPassword, "short"), 422, `{"field":"password","code":"too_short"`)
	for range 5 {
		ann.want("POST", path, change("guess", newPassword), 422, `{"field":"present_password","code":"wrong","message":"This is not your password"}`)
	}
	ann.want("POST", path, change(annsPassword, newPassword), 429, `"too_many_requests"`)
	phone.want("GET", "/api/v1/me", "", 200, "")
	exec("delete from auth.throttles")
	exec("update auth.sessions set confirmed_at = now() - interval '11 minutes'") // no confirmation is needed beside it
	old := ann.cookie
	ann.want("POST", path, change(annsPassword, newPassword), 204, "")
	if ann.cookie == old {
		t.Error("the session goes on with the same token")
	}
	ann.want("GET", "/api/v1/me", "", 200, "")
	phone.want("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	phone.want("POST", "/api/v1/auth/sign-in", fmt.Sprintf(`{"email":"ann@example.com","password":%q}`, annsPassword), 422, `"wrong"`)
	phone.signIn(newPassword)
}

func TestConfirmingReplacesTheToken(t *testing.T) {
	open, exec, _ := office(t, "http_confirm")
	ann, old := open(), open()
	ann.signIn(annsPassword)
	session := func() string {
		_, id, _ := strings.Cut(ann.want("GET", "/api/v1/me/sessions", "", 200, `"items":[{"id":"`).Body.String(), `"id":"`)
		return id[:36]
	}
	before := session()
	exec("update auth.sessions set confirmed_at = now() - interval '11 minutes'")
	const email, confirm = "/api/v1/me/email", "/api/v1/me/confirm"
	ann.want("POST", email, `{"email":"new@example.com"}`, 403, `"confirmation_required"`)
	old.cookie = ann.cookie
	if a := ann.want("POST", confirm, `{"password":"guess"}`, 422, `{"field":"password","code":"wrong","message":"This is not your password"}`); len(a.Result().Cookies()) != 0 {
		t.Error("a wrong password changes the cookie")
	}
	a := ann.want("POST", confirm, fmt.Sprintf(`{"password":%q}`, annsPassword), 204, "")
	if got, want := a.Header().Get("Set-Cookie"), "__Host-taskpro="+ann.cookie+"; Path=/; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax"; got != want || ann.cookie == old.cookie {
		t.Errorf("cookie %q, want a new one like %q", got, want)
	}
	old.want("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	ann.want("POST", email, `{"email":"new@example.com"}`, 204, "")
	if after := session(); after != before {
		t.Errorf("the session was %s and is %s", before, after)
	}
}

// Whoever gets a new session gives back the one that their browser had, also if it was somebody else's.
func TestSigningInEndsTheSessionBefore(t *testing.T) {
	open, exec, _ := office(t, "http_session_before")
	signIn := fmt.Sprintf(`{"email":"ann@example.com","password":%q}`, annsPassword)
	invite := func(email string) string {
		id := uuid.NewString()
		exec("insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values ($1, $2, $3, 'member', $4, now() + interval '7 days')", id, dbtest.One, email, dbtest.ID("owner"))
		return signed(t, crypto.LinkInvite, id)
	}
	exec("update workspace_members set removed_at = now() where user_id = $1 and workspace_id = $2", dbtest.ID("both"), dbtest.One)
	elsewhere := open() // must live through all of it
	elsewhere.signIn(annsPassword)
	for _, c := range []struct {
		path, body string
		status     int
	}{
		{"/api/v1/auth/sign-in", signIn, 200},
		{accept, fmt.Sprintf(`{"token":%q,"account":"password","password":%q}`, invite("ann@example.com"), annsPassword), 200},
		{accept, fmt.Sprintf(`{"token":%q,"account":"new","name":"Bob","password":%q}`, invite("bob@example.com"), newPassword), 200},
	} {
		b, old := open(), open()
		b.signIn(annsPassword)
		old.cookie = b.cookie
		b.want("POST", "/api/v1/auth/sign-in", `{"email":"ann@example.com","password":"guess"}`, 422, `"wrong"`)
		old.want("GET", "/api/v1/me", "", 200, "")
		b.want("POST", c.path, c.body, c.status, "")
		old.want("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
		b.want("GET", "/api/v1/me", "", 200, "")
		elsewhere.want("GET", "/api/v1/me", "", 200, "")
	}
	// Only the cookie says which session ends.
	open().want("POST", "/api/v1/auth/sign-in", strings.TrimSuffix(signIn, "}")+fmt.Sprintf(`,"token":%q}`, elsewhere.cookie), 422, `"unknown"`)
	elsewhere.want("GET", "/api/v1/me", "", 200, "")
}

// Two tabs of one browser share the cookie. The page of one person does nothing in the name of another.
func TestPageOfSomebodyElse(t *testing.T) {
	open, _, _ := office(t, "http_two_tabs")
	ann := open()
	ann.signIn(annsPassword)
	for _, c := range []struct {
		page   string
		status int
	}{{dbtest.ID("owner"), 401}, {dbtest.ID("both"), 200}, {"", 200}} {
		r := httptest.NewRequest("PATCH", "/api/v1/me", strings.NewReader(`{"name":"Ann Lee"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Taskpro-Person", c.page)
		r.AddCookie(&http.Cookie{Name: cookieName, Value: ann.cookie})
		if a := send(ann.s, r); a.Code != c.status || c.status == 401 && !strings.Contains(a.Body.String(), `"not_signed_in"`) {
			t.Errorf("from the page of %q: %d %s", c.page, a.Code, a.Body)
		}
	}
}

func TestOwnSessions(t *testing.T) {
	open, exec, _ := office(t, "http_sessions")
	ann, phone, tablet := open(), open(), open()
	for _, b := range []*browser{ann, phone, tablet} {
		b.signIn(annsPassword)
	}
	list := func() (ids map[string]string) {
		var got struct {
			Items []struct {
				ID, Device, IP, Kind string
				Current              bool
			}
		}
		if err := json.Unmarshal(ann.want("GET", "/api/v1/me/sessions", "", 200, `"next_cursor":null`).Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		ids = map[string]string{}
		for _, item := range got.Items {
			ids[item.IP] = item.ID
			if item.Device != "Firefox on Windows" || item.Kind != "web" || item.Current != (item.IP == ann.ip) {
				t.Errorf("%+v", item)
			}
		}
		return ids
	}
	ids := list()
	if len(ids) != 3 {
		t.Fatalf("sessions: %v", ids)
	}
	ann.want("DELETE", "/api/v1/me/sessions/"+ids[phone.ip], "", 204, "")
	phone.want("GET", "/api/v1/me", "", 401, "")
	ann.want("DELETE", "/api/v1/me/sessions/"+ids[phone.ip], "", 404, `"not_found"`)
	ann.want("DELETE", "/api/v1/me/sessions/x", "", 404, `"not_found"`)
	// Somebody else's session looks as if it did not exist.
	exec("update auth.users set email = 'bob@example.com', password_hash = (select password_hash from auth.users where id = $1) where id = $2", dbtest.ID("both"), dbtest.ID("owner"))
	bob := open()
	bob.want("POST", "/api/v1/auth/sign-in", fmt.Sprintf(`{"email":"bob@example.com","password":%q}`, annsPassword), 200, "")
	bob.want("DELETE", "/api/v1/me/sessions/"+ids[tablet.ip], "", 404, `"not_found"`)
	tablet.want("GET", "/api/v1/me", "", 200, "")
	ann.want("DELETE", "/api/v1/me/sessions", "", 204, "")
	tablet.want("GET", "/api/v1/me", "", 401, "")
	if ids := list(); len(ids) != 1 {
		t.Errorf("sessions afterwards: %v", ids)
	}
	bob.want("GET", "/api/v1/me", "", 200, `"email":"bob@example.com"`)

	// Page by page: three sign-ins, one ended session, and the others ended.
	var kinds []string
	for path := "/api/v1/me/security-events?limit=2"; path != ""; {
		var page struct {
			Items      []struct{ Kind, Device, IP string }
			NextCursor *string `json:"next_cursor"`
		}
		if err := json.Unmarshal(ann.want("GET", path, "", 200, `"items":[`).Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			kinds = append(kinds, item.Kind)
			if item.Device != "Firefox on Windows" || !strings.HasPrefix(item.IP, "192.0.2.") {
				t.Errorf("%+v", item)
			}
		}
		if path = ""; page.NextCursor != nil {
			path = "/api/v1/me/security-events?limit=2&cursor=" + *page.NextCursor
		}
	}
	if want := []string{"sessions_ended", "session_ended", "sign_in", "sign_in", "sign_in"}; !slices.Equal(kinds, want) {
		t.Errorf("events %v, want %v", kinds, want)
	}
	for query, part := range map[string]string{"limit=0": `"field":"limit"`, "limit=201": `"field":"limit"`, "cursor=x": `"field":"cursor"`, "page=2": `"field":"page"`} {
		ann.want("GET", "/api/v1/me/security-events?"+query, "", 422, part)
	}
}

// The link that somebody at the machine made is then the only way back.
func TestForgotWithoutMailServer(t *testing.T) {
	open, exec, _ := office(t, "http_forgot_no_mail")
	b, id := open(), uuid.New()
	exec("insert into auth.email_tokens (id, user_id, purpose, expires_at) values ($1, $2, 'reset_password', now() + interval '1 hour')", id, dbtest.ID("both"))
	b.want("POST", "/api/v1/auth/password/forgot", `{"email":"ann@example.com"}`, 204, "")
	b.want("POST", "/api/v1/auth/password/reset", fmt.Sprintf(`{"token":%q,"password":%q}`, signed(t, crypto.LinkReset, id.String()), newPassword), 204, "")
}

func TestMailedLinks(t *testing.T) {
	open, exec, log := office(t, "http_links")
	ann, stranger := open(), open()
	exec("update auth.users set email = 'taken@example.com' where id = $1", dbtest.ID("owner"))
	var secrets []string
	// link gives the row of a mail an id that the test knows, and signs it as the worker does.
	link := func(purpose string, key crypto.Purpose) string {
		t.Helper()
		id := uuid.New()
		exec("update auth.email_tokens set id = $1 where purpose = $2 and used_at is null", id, purpose)
		token, err := crypto.SignLink(dbtest.Key, key, id)
		if err != nil {
			t.Fatal(err)
		}
		secrets = append(secrets, token)
		return fmt.Sprintf(`{"token":%q}`, token)
	}
	ann.s.Mails = true
	const forgot, reset, email, confirm, stop = "/api/v1/auth/password/forgot", "/api/v1/auth/password/reset", "/api/v1/me/email", "/api/v1/auth/email/confirm", "/api/v1/auth/email/stop"
	const ended = `"errors":[{"field":"token","code":"ended"`
	for _, who := range []string{"nobody", "ann"} {
		for range 3 {
			if a := stranger.want("POST", forgot, `{"email":"`+who+`@example.com"}`, 204, ""); a.Body.Len() != 0 {
				t.Errorf("%s: %s", who, a.Body)
			}
		}
		stranger.want("POST", forgot, `{"email":"`+who+`@example.com"}`, 429, `"too_many_requests"`)
	}
	ann.signIn(annsPassword)
	body := strings.TrimSuffix(link("reset_password", crypto.LinkReset), "}") + `,"password":%q}`
	stranger.want("POST", reset, fmt.Sprintf(body, "short"), 422, `{"field":"password","code":"too_short"`)
	stranger.want("POST", confirm, `{"token":"x"}`, 422, ended)
	if a := stranger.want("POST", reset, fmt.Sprintf(body, newPassword), 204, ""); len(a.Result().Cookies()) != 0 {
		t.Error("a new password signs in")
	}
	stranger.want("POST", reset, fmt.Sprintf(body, newPassword), 422, ended)
	ann.want("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	stranger.want("POST", email, `{"email":"new@example.com"}`, 401, `"not_signed_in"`)

	ann.signIn(newPassword)
	exec("update auth.sessions set confirmed_at = now() - interval '11 minutes'")
	ann.want("POST", email, `{"email":"new@example.com"}`, 403, `"confirmation_required"`)
	exec("update auth.sessions set confirmed_at = now()")
	ann.want("POST", email, `{"email":"new"}`, 422, `{"field":"email","code":"invalid"`)
	ann.want("POST", email, `{"email":"taken@example.com"}`, 204, "")
	stranger.want("POST", confirm, link("change_email", crypto.LinkEmail), 409, `"already_exists"`)
	stranger.want("POST", stop, link("stop_email_change", crypto.LinkEmailStop), 204, "")
	ann.want("POST", email, `{"email":"new@example.com"}`, 204, "")
	stranger.want("POST", confirm, link("change_email", crypto.LinkEmail), 204, "")
	stranger.want("POST", stop, link("stop_email_change", crypto.LinkEmailStop), 422, ended)
	ann.want("GET", "/api/v1/me", "", 200, `"email":"new@example.com"`)
	for _, secret := range append(secrets, "example.com", newPassword) {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the log contains %q", secret)
		}
	}
}
