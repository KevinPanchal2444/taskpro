package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestTokens(t *testing.T) {
	open, exec, log := office(t, "http_tokens")
	ann := open()
	ann.signIn(annsPassword)
	wish := func(scope string) string {
		return fmt.Sprintf(`{"workspace_id":%q,"name":"Nightly list","scope":%q,"days":30}`, dbtest.One, scope)
	}
	made := func(scope string) *browser {
		var got struct{ Token string }
		if err := json.Unmarshal(ann.want("POST", "/api/v1/me/tokens", wish(scope), 200, `{"token":"tp_`).Body.Bytes(), &got); err != nil || len(got.Token) != 46 {
			t.Fatalf("%q %v", got.Token, err)
		}
		script := open()
		script.cookie = "Bearer " + got.Token
		return script
	}
	read, write := made("read"), made("write")
	ann.want("POST", "/api/v1/me/tokens", wish("everything"), 422, `"field":"scope"`)
	ann.want("GET", "/api/v1/me/tokens", "", 200, `"name":"Nightly list","scope":"write","workspace":"One"`)

	tasks := inside + dbtest.One + "/tasks"
	newTask := fmt.Sprintf(`{"project_id":%q,"title":"From a script"}`, dbtest.ID("open"))
	read.want("GET", inside+dbtest.One, "", 200, `"name":"One"`)
	read.want("POST", tasks, newTask, 403, `"detail":"This API token has the scope read, and this needs write"`)
	write.want("POST", tasks, newTask, 200, `"title":"From a script"`)
	write.want("GET", inside+dbtest.One+"/changes?since=100", "", 200, `"via":"token"`)
	write.want("PATCH", inside+dbtest.One, `{"name":"Mine"}`, 403, `needs manage"`)
	// Ann is an admin in Two and a member in Three, but this token is not for them.
	write.want("GET", inside+dbtest.Two, "", 404, `"detail":"An API token works only in the workspace for which it was made"`)
	for _, path := range []string{"/api/v1/me", "/api/v1/me/tokens", "/api/v1/admin/providers"} {
		write.want("GET", path, "", 403, `"detail":"No API token can do this`)
	}
	write.want("PUT", "/api/v1/me/avatar", "x", 403, `"detail":"No API token can do this`)
	ann.want("GET", "/api/v1/me/tokens", "", 200, `"last_used_on":"20`)

	// Whatever else stands in the header: a wrong token is refused even beside a good cookie, and the password of a proxy is not ours.
	ask := func(authorization, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", inside+dbtest.One, nil)
		r.Header.Set("Authorization", authorization)
		r.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
		return send(ann.s, r)
	}
	good := strings.TrimPrefix(read.cookie, "Bearer ")
	for _, c := range []struct {
		authorization, cookie string
		status                int
	}{
		{"Basic eDp5", ann.cookie, 200}, {"bearer " + good, "", 200}, {"Bearer " + good, "nonsense", 200}, {"Bearer tp_x", ann.cookie, 401}, {"Bearer " + ann.cookie, "", 401},
		{"Bearer", ann.cookie, 401}, {"Basic eDp5", good, 401}, {good, "", 401},
	} {
		if a := ask(c.authorization, c.cookie); a.Code != c.status {
			t.Errorf("%.12q and the cookie %.5q: %d, want %d", c.authorization, c.cookie, a.Code, c.status)
		}
	}

	exec("update workspaces set members_create_tokens = false where id = $1", dbtest.One)
	read.want("GET", inside+dbtest.One, "", 401, `"not_signed_in"`)
	ann.want("POST", "/api/v1/me/tokens", wish("read"), 403, `"forbidden"`)
	ann.want("GET", "/api/v1/me/tokens", "", 200, `"works":false`)
	exec("update workspaces set members_create_tokens = true where id = $1", dbtest.One)
	read.want("GET", inside+dbtest.One, "", 200, "")
	exec("update workspace_members set removed_at = now() where workspace_id = $1 and user_id = $2", dbtest.One, dbtest.ID("both"))
	read.want("GET", inside+dbtest.One, "", 401, `"not_signed_in"`)
	if strings.Contains(log.String(), good) || strings.Contains(log.String(), good[3:]) {
		t.Error("the log contains a token")
	}
}

// Half as much as a person, for each token on its own.
func TestLimitOfAToken(t *testing.T) {
	as, conn := world(t, "http_token_limit")
	if _, err := conn.Exec(t.Context(), `insert into auth.api_tokens (user_id, workspace_id, name, token_hash, scopes, expires_at)
		select t.id('owner'), $1, 'x', sha256(convert_to('tp_' || n, 'UTF8')), '{read}', now() + interval '1 hour' from generate_series(1, 2) n`, dbtest.One); err != nil {
		t.Fatal(err)
	}
	first := as("Bearer tp_1")
	for range perMinuteOfToken {
		if a := first.send("GET", inside+dbtest.One, ""); a.Code != 200 {
			t.Fatal(a.Code, a.Body)
		}
	}
	first.want("GET", inside+dbtest.One, "", 429, `"too_many_requests"`)
	as("Bearer tp_2").want("GET", inside+dbtest.One, "", 200, "")
}
