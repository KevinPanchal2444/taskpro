package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity/providertest"
)

// traveller is a browser that keeps both cookies.
type traveller struct {
	*browser
	trip string
}

func (b *traveller) go2(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = b.ip + ":1234"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for name, value := range map[string]string{cookieName: b.cookie, tripCookie: b.trip} {
		if value != "" {
			r.AddCookie(&http.Cookie{Name: name, Value: value})
		}
	}
	a := send(b.s, r)
	for _, c := range a.Result().Cookies() {
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
			b.Errorf("%s %s: the cookie is not protected: %s", method, path, c)
		}
		if c.Name == tripCookie {
			b.trip = c.Value
		} else {
			b.cookie = c.Value
		}
	}
	return a
}

// through goes to the provider and back, and gives the page on which it ends.
func (b *traveller) through(at *providertest.Provider, id, purpose, to string) string {
	b.Helper()
	a := b.go2("POST", "/api/v1/auth/oidc/"+id+"/start", fmt.Sprintf(`{"purpose":%q,"to":%q}`, purpose, to))
	var begun struct{ Address string }
	if err := json.Unmarshal(a.Body.Bytes(), &begun); a.Code != 200 || err != nil {
		b.Fatalf("%d %s", a.Code, a.Body)
	}
	return b.back(at.Visit(b.T, begun.Address).Encode())
}

func (b *traveller) back(answer string) string {
	b.Helper()
	a := b.go2("GET", identity.ReturnPath+"?"+answer, "")
	if a.Code != http.StatusSeeOther {
		b.Errorf("%d %s, want another page", a.Code, a.Body)
	}
	if b.trip != "" {
		b.Error("the browser keeps the cookie of the sign-in")
	}
	return a.Header().Get("Location")
}

func TestSignOnThroughAProvider(t *testing.T) {
	open, exec, log := office(t, "http_sign_on")
	exec("update auth.users set is_instance_admin = true where id = $1", dbtest.ID("both"))
	at := providertest.New(t)
	admin := &traveller{open(), ""}
	admin.s.Accounts.Outside, admin.s.Accounts.URL = at.Client(), admin.s.URL
	admin.signIn(annsPassword)
	body := func(issuer, workspace string) string {
		return fmt.Sprintf(`{"name":"Example","issuer":%q,"client_id":%q,"client_secret":%q,"email_domains":["example.com"],"creates_accounts":true,"enabled":true,"default_workspace_id":%q}`,
			issuer, providertest.ClientID, providertest.Secret, workspace)
	}
	// An administrator of the installation must not reach a workspace by this that is closed to them.
	exec("update workspace_members set role = 'member' where user_id = $1 and workspace_id = $2", dbtest.ID("both"), dbtest.One)
	admin.want("POST", "/api/v1/admin/providers", body(at.URL, dbtest.One), 422, `"not_allowed"`)
	exec("update workspace_members set role = 'admin' where user_id = $1 and workspace_id = $2", dbtest.ID("both"), dbtest.One)
	admin.want("POST", "/api/v1/admin/providers", body("https://login.microsoftonline.com/common/v2.0", dbtest.One), 422, `"everybody"`)
	var made struct{ ID string }
	if err := json.Unmarshal(admin.want("POST", "/api/v1/admin/providers", body(at.URL, dbtest.One), 200, `"id"`).Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	one := "/api/v1/admin/providers/" + made.ID
	if a := admin.want("GET", "/api/v1/admin/providers", "", 200, `"return_address":"`+admin.s.URL+identity.ReturnPath); strings.Contains(a.Body.String(), "secret") {
		t.Errorf("the list shows the secret: %s", a.Body)
	}
	admin.want("POST", one+"/test", "", 200, `{"checks":[{"what":"address","problem":"","detail":""},{"what":"keys","problem":"","detail":""},{"what":"times","problem":"","detail":""},{"what":"secret","problem":"","detail":""}]}`)
	admin.want("GET", "/.well-known/taskpro", "", 200, `"providers":[{"id":"`+made.ID+`","name":"Example"}]`)

	eve := &traveller{open(), ""}
	at.Says = map[string]any{"sub": "7", "email": "eve@example.com", "email_verified": true, "name": "Eve"}
	if to := eve.through(at, made.ID, "sign_in", "/w/example?a=1"); to != "/w/example?a=1" {
		t.Errorf("it ends at %s", to)
	}
	eve.want("GET", "/api/v1/me", "", 200, `"has_password":false,"can_create_workspaces":false,"workspaces":[{"id":"`+dbtest.One)
	eve.want("GET", "/api/v1/me/identities", "", 200, `"name":"Example","enabled":true,"connected_at":"2`)
	eve.want("DELETE", "/api/v1/me/identities/"+made.ID, "", 422, `"last"`)
	eve.want("GET", "/api/v1/admin/providers", "", 403, "forbidden")

	if to := admin.through(at, made.ID, "connect", "/account/security"); to != "/account/security?problem=taken" {
		t.Errorf("one that belongs to somebody else ends at %s", to)
	}
	at.Says["sub"] = "8"
	if to := admin.through(at, made.ID, "connect", "/account/security"); to != "/account/security" {
		t.Errorf("connecting ends at %s", to)
	}
	if to := (&traveller{open(), ""}).back("code=x&state=y"); to != "/sign-in?problem=again" {
		t.Errorf("without a beginning it ends at %s", to)
	}
	stranger := &traveller{open(), ""}
	at.Says["sub"], at.Says["email"] = "9", "mallory@other.test"
	if to := stranger.through(at, made.ID, "sign_in", "/"); to != "/sign-in?problem=unknown" || stranger.cookie != "" {
		t.Errorf("somebody unknown ends at %s with the cookie %q", to, stranger.cookie)
	}
	if text := log.String(); strings.Contains(text, "mallory") || !strings.Contains(text, `"code":"unknown"`) {
		t.Errorf("the log names a person, or not the reason:\n%s", text)
	}

	admin.want("PATCH", one, `{"enabled":false,"default_workspace_id":null}`, 204, "")
	admin.want("GET", "/api/v1/admin/providers", "", 200, `"creates_accounts":true,"default_workspace_id":null,"enabled":false,"people":2`)
	admin.want("GET", "/.well-known/taskpro", "", 200, `"providers":[]`)
	at.Down = true
	admin.want("PATCH", one, `{"enabled":true}`, 204, "")
	stranger.want("POST", "/api/v1/auth/oidc/"+made.ID+"/start", `{"purpose":"sign_in","to":"/"}`, 422, `"unreachable"`)
	exec("update auth.sessions set confirmed_at = now() - interval '11 minutes'")
	for _, line := range [][2]string{{"POST", "/api/v1/admin/providers"}, {"PATCH", one}, {"DELETE", one}} {
		given := map[string]string{"POST": body(at.URL, dbtest.One), "PATCH": `{"enabled":false}`}[line[0]]
		admin.want(line[0], line[1], given, 403, "confirmation_required")
	}
	exec("update auth.sessions set confirmed_at = now()")
	admin.want("DELETE", one, "", 204, "")
	admin.want("DELETE", one, "", 404, "not_found")
}
