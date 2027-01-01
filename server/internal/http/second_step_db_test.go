package http

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestSecondStep(t *testing.T) {
	open, exec, _ := office(t, "http_second_step")
	ann := open()
	ann.signIn(annsPassword)
	ann.want("GET", "/api/v1/me/totp", "", 200, `{"on_since":null,"recovery_codes_left":0,"required":false}`)
	var offered struct{ Secret, Address, QR string }
	if err := json.Unmarshal(ann.want("POST", "/api/v1/me/totp", "", 200, `"qr_size":`).Body.Bytes(), &offered); err != nil {
		t.Fatal(err)
	}
	// The next code, and the one after it, are as good as the present one. Each works once.
	code := func(later time.Duration) string {
		code, err := totp.GenerateCode(offered.Secret, time.Now().Add(later))
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"code":%q}`, code)
	}
	ann.want("POST", "/api/v1/me/totp/activate", `{"code":"x"}`, 422, `"wrong"`)
	var got struct {
		Codes []string `json:"recovery_codes"`
	}
	if err := json.Unmarshal(ann.want("POST", "/api/v1/me/totp/activate", code(-30*time.Second), 200, `"recovery_codes":["`).Body.Bytes(), &got); err != nil || len(got.Codes) != 10 {
		t.Fatal(got, err)
	}
	ann.want("GET", "/api/v1/me/totp", "", 200, `,"recovery_codes_left":10,"required":false}`)

	half := open()
	half.want("POST", "/api/v1/auth/sign-in", fmt.Sprintf(`{"email":"ann@example.com","password":%q}`, annsPassword), 200, `{"needs":"code"}`)
	// The second run of the matrix: every endpoint that somebody must be signed in for, with a session that lacks the code.
	tried := 0
	for endpoint, needs := range access.All().Endpoints {
		if needs[0] == access.Public {
			continue
		}
		method, path, _ := strings.Cut(endpoint, " ")
		path = strings.Replace(path, "{workspace_id}", dbtest.One, 1)
		path = regexp.MustCompile(`\{\w+\}`).ReplaceAllString(path, dbtest.ID("pub"))
		body := ""
		if method != "GET" {
			body = "{}"
		}
		half.want(method, path, body, 401, `"not_signed_in"`)
		tried++
	}
	if tried < 100 {
		t.Errorf("only %d endpoints", tried)
	}
	half.want("POST", "/api/v1/auth/totp", `{"code":"000"}`, 422, `"wrong"`)
	half.want("POST", "/api/v1/auth/totp/set-up", "", 422, `"on"`)
	before := half.cookie
	half.want("POST", "/api/v1/auth/totp", code(0), 200, `{"recovery_codes":`)
	if half.cookie == before {
		t.Error("the cookie is the same as before the code")
	}
	half.want("GET", "/api/v1/me", "", 200, `"ann@example.com"`)
	half.want("POST", "/api/v1/auth/totp", code(30*time.Second), 422, `"again"`)

	stranger := open()
	stranger.want("POST", "/api/v1/auth/totp", code(30*time.Second), 422, `"again"`)
	stranger.want("POST", "/api/v1/auth/totp/set-up", "", 422, `"again"`)
	stranger.want("DELETE", "/api/v1/auth/totp", "", 204, "")
	stranger.want("POST", "/api/v1/auth/sign-in", fmt.Sprintf(`{"email":"ann@example.com","password":%q}`, annsPassword), 200, `{"needs":"code"}`)
	stranger.want("DELETE", "/api/v1/auth/totp", "", 204, "")
	stranger.want("POST", "/api/v1/auth/totp", code(30*time.Second), 422, `"again"`)

	ann.want("POST", "/api/v1/me/recovery-codes", "", 200, `"recovery_codes":["`)
	exec("update auth.sessions set confirmed_at = now() - interval '11 minutes'")
	for _, line := range [][2]string{{"POST", "/me/totp"}, {"DELETE", "/me/totp"}, {"POST", "/me/recovery-codes"}} {
		ann.want(line[0], "/api/v1"+line[1], "", 403, "confirmation_required")
	}
	exec("update auth.sessions set confirmed_at = now()")
	ann.want("DELETE", "/api/v1/me/totp", "", 204, "")
	ann.want("DELETE", "/api/v1/me/totp", "", 404, "not_found")
	ann.want("POST", "/api/v1/me/recovery-codes", "", 404, "not_found")

	exec("update auth.instance_settings set totp_required = true")
	half.want("POST", "/api/v1/auth/sign-in", fmt.Sprintf(`{"email":"ann@example.com","password":%q}`, annsPassword), 200, `{"needs":"set_up"}`)
	half.want("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	if err := json.Unmarshal(half.want("POST", "/api/v1/auth/totp/set-up", "", 200, `"secret":`).Body.Bytes(), &offered); err != nil {
		t.Fatal(err)
	}
	half.want("POST", "/api/v1/auth/totp", code(0), 200, `{"recovery_codes":["`)
	half.want("GET", "/api/v1/me/totp", "", 200, `"required":true`)
}
