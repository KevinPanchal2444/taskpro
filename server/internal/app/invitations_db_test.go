package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	nethttp "net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// mailbox takes every mail until the test ends. The settings lead the server to it.
func mailbox(t *testing.T) (settings []string, texts <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	taken := make(chan string, 9)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			takeMail(conn, taken)
			_ = conn.Close()
		}
	}()
	return []string{"TASKPRO_SMTP_URL=smtp://" + listener.Addr().String(), "TASKPRO_MAIL_FROM=tasks@example.com"}, taken
}

// The whole way of an invitation: a real mail arrives, and the link in it lets the person in.
func TestInvitationArrivesByMail(t *testing.T) {
	env, owner, admin := emptyDatabase(t, "app_invitation")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	settings, texts := mailbox(t)
	server := "http://" + serve(t, append(env, settings...))()
	send := func(method, path, cookie, body string) (answer, newCookie string) {
		t.Helper()
		r, err := nethttp.NewRequestWithContext(t.Context(), method, server+"/api/v1"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		r.Host = "tasks.example.com"
		r.Header.Set("Cookie", cookie)
		a, err := nethttp.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Body.Close()
		text, err := io.ReadAll(a.Body)
		if err != nil || a.StatusCode >= 300 {
			t.Fatalf("%s %s: %d %s %v", method, path, a.StatusCode, text, err)
		}
		newCookie, _, _ = strings.Cut(a.Header.Get("Set-Cookie"), ";")
		return string(text), newCookie
	}

	var said strings.Builder
	if err := SetupLink(t.Context(), env, &said); err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(strings.TrimSpace(said.String()), "#")
	_, ann := send("POST", "/setup", "", fmt.Sprintf(`{"token":%q,"name":"Ann Lee","email":"ann@example.com","password":"seven quiet harbours","workspace":{"name":"Blue Door","slug":"blue"}}`, token))
	var workspace string
	if err := dbtest.Connect(t, admin).QueryRow(t.Context(), "select id::text from workspaces").Scan(&workspace); err != nil {
		t.Fatal(err)
	}
	if answer, _ := send("POST", "/workspaces/"+workspace+"/invitations", ann, `{"emails":["bob@example.com"],"role":"member"}`); !strings.Contains(answer, `"result":"sent"`) || !strings.Contains(answer, `"link":null`) {
		t.Errorf("invited: %s", answer)
	}
	var text string
	select {
	case text = <-texts:
	case <-time.After(20 * time.Second):
		t.Fatal("no mail")
	}
	text = strings.ReplaceAll(text, "=\n", "") // long lines are folded
	link := regexp.MustCompile(`https://tasks\.example\.com/invite#(\S+)`).FindStringSubmatch(text)
	if link == nil || !strings.Contains(text, "To: <bob@example.com>") || !strings.Contains(text, "Ann Lee invites you to") {
		t.Fatalf("the mail:\n%s", text)
	}
	if answer, _ := send("POST", "/invitations/show", "", fmt.Sprintf(`{"token":%q}`, link[1])); answer != `{"workspace":"Blue Door","invited_by":"Ann Lee","email":"bob@example.com","role":"member","project":null,"account_exists":false,"signed_in_as":null,"confirm":false}` {
		t.Errorf("shown: %s", answer)
	}
	_, bob := send("POST", "/invitations/accept", "", fmt.Sprintf(`{"token":%q,"account":"new","name":"Bob","password":"violet harbour ladder"}`, link[1]))
	var me struct {
		Email      string
		Workspaces []struct{ Slug, Role string }
	}
	if answer, _ := send("GET", "/me", bob, ""); json.Unmarshal([]byte(answer), &me) != nil || fmt.Sprint(me) != "{bob@example.com [{blue member}]}" {
		t.Errorf("Bob: %s", answer)
	}
}
