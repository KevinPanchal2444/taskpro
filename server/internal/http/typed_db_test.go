package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
)

// Signs that mean something in JSON, HTML and SQL come back as they were typed, and change nothing else.
func TestTextAsTyped(t *testing.T) {
	open, _, _ := office(t, "http_text")
	ann := open()
	ann.signIn(annsPassword)
	const name = `","is_instance_admin":true,"x":"</script><b>\ ', is_instance_admin = true --`
	var me struct {
		Name  string
		Admin bool `json:"is_instance_admin"`
	}
	a := ann.want("PATCH", "/api/v1/me", fmt.Sprintf(`{"name":%q}`, name), 200, "")
	if err := json.Unmarshal(a.Body.Bytes(), &me); err != nil || me.Name != name || me.Admin {
		t.Errorf("%s %v", a.Body, err)
	}
}

// Nothing of a password is changed or cut off, neither when it is set nor when somebody signs in.
func TestPasswordAsTyped(t *testing.T) {
	open, exec, _ := office(t, "http_typed")
	ann, id := open(), uuid.New()
	ann.s.Mails = true
	ann.want("POST", "/api/v1/auth/password/forgot", `{"email":"ann@example.com"}`, 204, "")
	exec("update auth.email_tokens set id = $1", id)
	typed := " Kettle  Örbit " + strings.Repeat("lantern ", 40)
	ann.want("POST", "/api/v1/auth/password/reset", fmt.Sprintf(`{"token":%q,"password":%q}`, signed(t, crypto.LinkReset, id.String()), typed), 204, "")
	for name, other := range map[string]string{"small letters": strings.ToLower(typed), "no space in front": typed[1:], "no space at the end": typed[:len(typed)-1],
		"one space less": strings.Replace(typed, "  ", " ", 1), "another way to write Ö": strings.Replace(typed, "Ö", "O\u0308", 1)} {
		if a := open().send("POST", "/api/v1/auth/sign-in", fmt.Sprintf(`{"email":"ann@example.com","password":%q}`, other)); a.Code != 422 {
			t.Errorf("%s: %d %s", name, a.Code, a.Body)
		}
	}
	ann.signIn(typed)
}
