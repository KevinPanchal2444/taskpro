package http

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	programs "os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	standard "github.com/standard-webhooks/standard-webhooks/libraries/go"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

func TestReferencePage(t *testing.T) {
	s, _ := newServer()
	a := get(s, "/api/docs")
	page := a.Body.String()
	if a.Code != 200 || a.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatal(a.Code, a.Header(), page)
	}
	for endpoint := range access.All().Endpoints {
		method, path, _ := strings.Cut(endpoint, " ")
		short, ours := strings.CutPrefix(path, inWorkspace)
		shown := strings.Contains(page, "<code>"+method+" "+short+"</code>")
		reached := access.All().ScopeOfToken(endpoint) != ""
		if ours && shown != reached {
			t.Errorf("%s: a token reaches it: %v, the page shows it: %v", endpoint, reached, shown)
		}
		if reached && summaries[endpoint] == "" {
			t.Errorf("reference/summaries.json has no sentence for %s", endpoint)
		}
	}
	for endpoint := range summaries {
		if access.All().ScopeOfToken(endpoint) == "" || access.All().Endpoints[endpoint] == nil {
			t.Errorf("reference/summaries.json has a sentence for %s, which no token reaches", endpoint)
		}
	}
	ids := map[string]bool{}
	for _, id := range regexp.MustCompile(` id="([^"]+)"`).FindAllStringSubmatch(page, -1) {
		if ids[id[1]] {
			t.Errorf("two places have the name %q", id[1])
		}
		ids[id[1]] = true
	}
	for _, to := range regexp.MustCompile(`href="#([^"]+)"`).FindAllStringSubmatch(page, -1) {
		if !ids[to[1]] {
			t.Errorf("a link leads to %q, which is not on the page", to[1])
		}
	}
	if len(ids) < 100 || strings.Contains(page, "<no value>") || strings.Contains(page, "ZgotmplZ") || !strings.Contains(page, `<a href="#TaskItem">TaskItem</a>`) {
		t.Errorf("%d places, and the page looks broken", len(ids))
	}
	for path, part := range map[string]string{"/api/docs.css": "color-scheme", "/api/v1/openapi.json": `"openapi":"3.1`} {
		if a := get(s, path); a.Code != 200 || !strings.Contains(a.Body.String(), part) {
			t.Errorf("%s: %d %.200s", path, a.Code, a.Body)
		}
	}
	r := httptest.NewRequest("GET", "/api/docs", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	if a := send(s, r); a.Header().Get("Content-Encoding") != "gzip" || a.Body.Len() > len(page)/4 {
		t.Errorf("packed: %d of %d bytes", a.Body.Len(), len(page))
	}
}

// Every example on the page runs here against a real server, as somebody would run it.
func TestExamples(t *testing.T) {
	d, admin := dbtest.Open(t, "http_examples")
	dbtest.Fill(t, admin)
	conn := dbtest.Connect(t, admin)
	s, err := New(Parts{Log: slog.New(slog.DiscardHandler), DB: d, Accounts: identity.NewAccounts(d, dbtest.Key), URL: "http://127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	const token = identity.TokenMark + "example"
	if _, err := conn.Exec(t.Context(), `insert into auth.api_tokens (user_id, workspace_id, name, token_hash, scopes, expires_at)
		values ($1, $2, 'x', sha256(convert_to($3, 'UTF8')), '{write}', now() + interval '1 hour')`, dbtest.ID("owner"), dbtest.One, token); err != nil {
		t.Fatal(err)
	}
	// The list of projects has 50 on a page, and the one that the examples look for is not among the first.
	if _, err := conn.Exec(t.Context(), `insert into projects (id, workspace_id, key, name, visibility, created_by)
		select ('00000000-0000-4000-8000-' || lpad(n::text, 12, '0'))::uuid, $1, 'AA' || n, 'AA ' || n, 'workspace', $2 from generate_series(1, 60) n`, dbtest.One, dbtest.ID("owner")); err != nil {
		t.Fatal(err)
	}
	key := value[string](t, conn, "select key from projects where id = $1", dbtest.ID("open"))
	made := func() string {
		return value[string](t, conn, `select coalesce(string_agg(concat_ws('|', title, due_date, priority), ', ' order by number), '') from tasks where title like 'Replace the%' or title like 'Öl%'`)
	}
	const table = "\ufefftitle,due_date,priority\r\n\"Replace the filter, and clean it\",2027-03-01,3\r\nÖl wechseln,,\r\n"
	const both = "Replace the filter, and clean it|2027-03-01|3, Öl wechseln|0"
	powershell := "pwsh"
	if _, err := programs.LookPath(powershell); err != nil {
		powershell = "powershell"
	}
	for _, e := range []struct {
		file, want string
		twice      string // what is there after a second run
		command    []string
	}{
		{"one_task.sh", "Replace the water filter|2027-03-01|0", "", []string{"bash"}},
		{"from_table.py", both, both, []string{"python3"}},
		{"from_table.ps1", both, "", []string{powershell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File"}},
	} {
		t.Run(e.file, func(t *testing.T) {
			if _, err := programs.LookPath(e.command[0]); err != nil && e.command[0] == "python3" {
				e.command[0] = "python"
			}
			if _, err := programs.LookPath(e.command[0]); err != nil {
				if os.Getenv("CI") != "" {
					t.Fatal(err)
				}
				t.Skip(err)
			}
			place := t.TempDir()
			if err := os.WriteFile(filepath.Join(place, "tasks.csv"), []byte(table), 0o600); err != nil {
				t.Fatal(err)
			}
			file, err := filepath.Abs("reference/examples/" + e.file)
			if err != nil {
				t.Fatal(err)
			}
			run := func(token string) (string, error) {
				command := programs.CommandContext(t.Context(), e.command[0], append(e.command[1:], filepath.ToSlash(file))...)
				command.Dir = place
				command.Env = append(os.Environ(), "SERVER="+server.URL, "WORKSPACE="+dbtest.One, "TOKEN="+token, "PROJECT="+key, "PYTHONIOENCODING=utf-8")
				out, err := command.CombinedOutput()
				return string(out), err
			}
			if out, err := run(token); err != nil || made() != e.want || !strings.Contains(out, key+"-") {
				t.Errorf("made %q, want %q: %v\n%s", made(), e.want, err, out)
			}
			if e.twice != "" {
				if out, err := run(token); err != nil || made() != e.twice {
					t.Errorf("the second run made %q: %v\n%s", made(), err, out)
				}
			}
			if out, err := run("tp_wrong"); err == nil {
				t.Errorf("with a wrong token it says that all is well:\n%s", out)
			}
			if _, err := conn.Exec(t.Context(), "delete from tasks where title like 'Replace the%' or title like 'Öl%'"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The receiver of the page takes what is signed, also with two signatures, and nothing else.
func TestExampleReceiver(t *testing.T) {
	python := "python3"
	if _, err := programs.LookPath(python); err != nil {
		python = "python"
	}
	if _, err := programs.LookPath(python); err != nil && os.Getenv("CI") == "" {
		t.Skip(err)
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	secret := "whsec_" + base64.StdEncoding.EncodeToString([]byte("a secret that only this test uses"))
	other := "whsec_" + base64.StdEncoding.EncodeToString([]byte("the old secret of this test"))
	_, port, _ := strings.Cut(address, ":")
	var out bytes.Buffer
	command := programs.Command(python, "reference/examples/receive.py")
	command.Env = append(os.Environ(), "SECRET="+secret, "PORT="+port)
	command.Stdout, command.Stderr = &out, &out
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	stop := sync.OnceFunc(func() { _ = command.Process.Kill(); _ = command.Wait() })
	t.Cleanup(stop)
	body := `{"type":"task.created","data":{"task":{"key":"OPS-1"}}}`
	ask := func(id, body, signature string, at time.Time) int {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			r, err := http.NewRequestWithContext(t.Context(), "POST", "http://"+address, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			r.Header = http.Header{"Webhook-Id": {id}, "Webhook-Timestamp": {fmt.Sprint(at.Unix())}, "Webhook-Signature": {signature}}
			a, err := http.DefaultClient.Do(r)
			if err == nil {
				_ = a.Body.Close()
				return a.StatusCode
			}
			if time.Now().After(end) {
				t.Fatal(err, out.String())
			}
		}
	}
	sign := func(secret, id string, at time.Time) string {
		w, err := standard.NewWebhook(secret)
		if err != nil {
			t.Fatal(err)
		}
		signature, err := w.Sign(id, at, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return signature
	}
	now := time.Now()
	for _, c := range []struct {
		what, id, body, signature string
		at                        time.Time
		want                      int
	}{
		{"a message", "a", body, sign(secret, "a", now), now, 204},
		{"the same again", "a", body, sign(secret, "a", now), now, 204},
		{"two signatures", "b", body, sign(other, "b", now) + " " + sign(secret, "b", now), now, 204},
		{"another secret", "c", body, sign(other, "c", now), now, 401},
		{"another body", "d", body + " ", sign(secret, "d", now), now, 401},
		{"another id", "e", body, sign(secret, "a", now), now, 401},
		{"an old message", "f", body, sign(secret, "f", now.Add(-time.Hour)), now.Add(-time.Hour), 401},
		{"no signature", "g", body, "", now, 401},
	} {
		if got := ask(c.id, c.body, c.signature, c.at); got != c.want {
			t.Errorf("%s: %d, want %d", c.what, got, c.want)
		}
	}
	stop()
	if got := strings.Count(out.String(), `task.created {"key": "OPS-1"}`); got != 2 {
		t.Errorf("it told of %d messages, want 2:\n%s", got, out.String())
	}
}
