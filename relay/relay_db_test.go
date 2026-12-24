package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json/v2"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The same image as in server/internal/db/dbtest, which this program may not use.
const image = "postgres@sha256:5bf055c7e002b432aea71501b03b09c53097f68e4456a87529efb48637fae579"

var (
	container string
	startDB   = sync.OnceValues(startPostgres)
)

func TestMain(m *testing.M) {
	code := m.Run()
	if container != "" {
		if out, err := exec.Command("docker", "rm", "-f", "-v", container).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "container %s was not removed: %s\n", container, out)
		}
	}
	os.Exit(code)
}

func startPostgres() (string, error) {
	out, err := exec.Command("docker", "run", "-d", "-p", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql",
		"-e", "POSTGRES_PASSWORD=test", image, "-c", "fsync=off").Output()
	if err != nil {
		return "", fmt.Errorf("these tests need Docker: %w", err)
	}
	container = strings.TrimSpace(string(out))
	if out, err = exec.Command("docker", "port", container, "5432/tcp").Output(); err != nil {
		return "", err
	}
	url := "postgres://postgres:test@" + strings.Fields(string(out))[0] + "/postgres?sslmode=disable"
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		conn, err := pgx.Connect(ctx, url)
		if err == nil {
			_ = conn.Close(ctx)
			return url, migrate(ctx, url)
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("PostgreSQL did not start: %w", err)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

type fixture struct {
	*testing.T
	relay  *relay
	google *fakeGoogle
}

func setup(t *testing.T) fixture {
	t.Helper()
	if testing.Short() {
		t.Skip("needs a database")
	}
	url, err := startDB()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	g := startGoogle(t)
	f := fixture{t, &relay{store: store{pool}, google: g.google, now: func() time.Time { return noon }}, g}
	f.exec("truncate devices")
	return f
}

func (f fixture) exec(sql string) {
	f.Helper()
	if _, err := f.relay.store.pool.Exec(context.Background(), sql); err != nil {
		f.Fatal(err)
	}
}

func (f fixture) value(sql string) (text string) {
	f.Helper()
	if err := f.relay.store.pool.QueryRow(f.Context(), sql).Scan(&text); err != nil {
		f.Fatal(err)
	}
	return text
}

func (f fixture) register(s server, system, device string) string {
	f.Helper()
	status, body := do(f.relay, httptest.NewRequest("POST", "/v1/devices",
		strings.NewReader(fmt.Sprintf(`{"system":%q,"device":%q,"server_key":%q}`, system, device, s.public()))))
	var out struct {
		Handle string `json:"handle"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || status != 201 {
		f.Fatal(status, body, err)
	}
	if _, err := decode(out.Handle, 32); err != nil {
		f.Fatal(err)
	}
	return out.Handle
}

func (f fixture) push(s server, at time.Time, wantStatus int, want string, handles ...string) {
	f.Helper()
	if status, body := do(f.relay, s.request(messages(handles...), at)); status != wantStatus || body != want {
		f.Errorf("got %d %s, want %d %s", status, body, wantStatus, want)
	}
}

func TestPush(t *testing.T) {
	f := setup(t)
	lines := captureLog(t)
	s, other := newServer(t), newServer(t)
	android, ios, gone := f.register(s, "android", "phone-a"), f.register(s, "ios", "phone-i"), f.register(s, "ios", "gone")
	foreign, busy := f.register(other, "ios", "phone-o"), f.register(s, "ios", "too-many")
	f.exec("update devices set last_used = current_date - 3")

	f.push(s, noon, 200, `{"results":["sent","unknown","unknown","unknown","later","sent"]}`, android, foreign, "none", gone, busy, ios)
	if got := f.google.received(); len(got) != 4 || strings.Contains(strings.Join(got, ""), "phone-o") {
		t.Errorf("Google got %q", got)
	}
	if got := f.value(`select string_agg(device || ' ' || current_date - last_used, ', ' order by device) from devices`); got != "phone-a 0, phone-i 0, phone-o 3, too-many 3" {
		t.Error(got)
	}
	stored := f.value(`select string_agg(d::text, '') from devices d`)
	for _, secret := range []string{android, foreign, s.public(), "phone-", "test-access", notification.String(), "192.0.2.1"} {
		if strings.Contains(lines.String(), secret) {
			t.Errorf("the log contains %s:\n%s", secret, lines)
		}
		if secret != "phone-" && strings.Contains(stored, secret) {
			t.Errorf("the table contains %s", secret)
		}
	}
	if !strings.Contains(lines.String(), `push: map[later:1 sent:2 unknown:3], forgotten 1, faults map[google: 429 "QUOTA_EXCEEDED":1]`) {
		t.Error(lines)
	}
}

// Somebody who learned a handle must not learn from an answer that it exists.
func TestForeignHandleLooksLikeNone(t *testing.T) {
	f := setup(t)
	foreign, s := f.register(newServer(t), "ios", "phone"), newServer(t)
	var answers []string
	for _, handle := range []string{foreign, strings.Repeat("A", 43)} {
		w := httptest.NewRecorder()
		f.relay.routes().ServeHTTP(w, s.request(messages(handle), noon))
		answers = append(answers, fmt.Sprint(w.Code, w.Header(), w.Body))
	}
	if answers[0] != answers[1] || f.google.tokens.Load() != 0 {
		t.Errorf("%q, %d tokens", answers, f.google.tokens.Load())
	}
}

func TestRepeatedRequest(t *testing.T) {
	f := setup(t)
	s := newServer(t)
	handle := f.register(s, "android", "phone")
	const again = `{"error":"This request was here already. Sign it again with a new time."}`
	early, late := noon.Add(-maxAge), noon.Add(maxAge) // both are just allowed
	f.push(s, early, 200, `{"results":["sent"]}`, handle)
	f.push(s, late, 200, `{"results":["sent"]}`, handle)
	f.push(s, early, 409, again, handle)
	f.relay.now = func() time.Time { return noon.Add(2 * maxAge) }
	f.push(s, late, 409, again, handle)
	if n := len(f.google.received()); n != 2 {
		t.Errorf("Google got %d messages", n)
	}
}

// The answer does not tell that a device is known, and both handles work.
func TestSameDeviceTwice(t *testing.T) {
	f := setup(t)
	s := newServer(t)
	first, second := f.register(s, "ios", "gone"), f.register(s, "ios", "gone")
	if first == second {
		t.Error("the same handle")
	}
	f.exec("update devices set device = 'phone'")
	f.push(s, noon, 200, `{"results":["sent","sent"]}`, first, second)
	f.exec("update devices set device = 'gone'")
	f.push(s, noon, 200, `{"results":["unknown"]}`, first)
	if n := f.value("select count(*)::text from devices"); n != "1" {
		t.Errorf("%s rows are left", n)
	}
}

func TestHundredMessages(t *testing.T) {
	f := setup(t)
	s := newServer(t)
	handles := make([]string, 100)
	want := make([]string, 100)
	for i := range handles {
		handles[i], want[i] = f.register(s, "ios", "short-wait"), "sent"
	}
	handles[42], want[42] = "none", "unknown"
	body, err := json.Marshal(map[string][]string{"results": want})
	if err != nil {
		t.Fatal(err)
	}
	f.push(s, noon, 200, string(body), handles...)
	if n := len(f.google.received()); n != 99 || f.google.most != 10 || f.google.tokens.Load() != 1 {
		t.Errorf("%d messages, %d at once, %d tokens", n, f.google.most, f.google.tokens.Load())
	}
}

func TestNoToken(t *testing.T) {
	f := setup(t)
	s := newServer(t)
	bad := "{}"
	f.google.tokenAnswer.Store(&bad)
	f.push(s, noon, 200, `{"results":["unknown","later"]}`, "none", f.register(s, "ios", "phone"))
	if n := len(f.google.received()); n != 0 {
		t.Errorf("%d messages without a token", n)
	}
}

// Google withdraws the token. This request is not tried again, the next one works.
func TestTokenWithdrawn(t *testing.T) {
	f := setup(t)
	s := newServer(t)
	withdrawn, phone := f.register(s, "ios", "withdrawn"), f.register(s, "ios", "phone")
	f.push(s, noon, 200, `{"results":["later"]}`, withdrawn)
	f.push(s, noon, 200, `{"results":["sent"]}`, phone)
	if f.google.tokens.Load() != 2 || len(f.google.received()) != 2 {
		t.Errorf("%d tokens, %d messages", f.google.tokens.Load(), len(f.google.received()))
	}
}

func TestFaultsOfTheDatabase(t *testing.T) {
	f := setup(t)
	lines := captureLog(t)
	s := newServer(t)
	handle, gone := f.register(s, "ios", "phone"), f.register(s, "ios", "gone")

	f.exec("alter table devices rename to away")
	f.push(s, noon, 503, `{"error":"Try again later."}`, handle)
	if status, _ := do(f.relay, httptest.NewRequest("POST", "/v1/devices", strings.NewReader(`{"system":"ios","device":"d","server_key":"`+s.public()+`"}`))); status != 503 {
		t.Error(status)
	}
	f.exec("alter table away rename to devices")

	// The same request may come again, because nothing was sent. Now only writing fails, after the messages went out.
	f.exec(`update devices set last_used = current_date - 1;
		create function refuse() returns trigger language plpgsql as $$ begin raise 'phone'; end $$;
		create trigger refuse before update or delete on devices for each row execute function refuse()`)
	defer f.exec("drop function refuse cascade")
	f.push(s, noon, 200, `{"results":["sent","unknown"]}`, handle, gone)
	f.push(s, noon.Add(time.Second), 200, `{"results":["sent"]}`, handle)
	if !strings.Contains(lines.String(), "push: find: SQL 42P01") || !strings.Contains(lines.String(), "register: SQL 42P01") ||
		!strings.Contains(lines.String(), "finish: SQL P0001:1") || strings.Contains(lines.String(), "phone") {
		t.Error(lines)
	}
}

// The customer's server hangs up while Google is slow. What was learned until then is kept.
func TestServerHangsUp(t *testing.T) {
	f := setup(t)
	s := newServer(t)
	handles := []string{f.register(s, "ios", "gone")}
	for range 30 {
		handles = append(handles, f.register(s, "ios", "slow"))
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan string)
	go func() {
		_, body := do(f.relay, s.request(messages(handles...), noon).WithContext(ctx))
		done <- body
	}()
	waitFor(t, func() bool { return len(f.google.received()) >= 11 })
	cancel()
	var out struct {
		Results []string `json:"results"`
	}
	if err := json.Unmarshal([]byte(<-done), &out); err != nil || len(out.Results) != 31 || out.Results[0] != unknown || slices.Contains(out.Results, sent) {
		t.Error(err, out)
	}
	if n := f.value("select count(*)::text from devices"); n != "30" {
		t.Errorf("%s devices are left", n)
	}
	if n := len(f.google.received()); n != 11 {
		t.Errorf("Google got %d messages", n)
	}
}

func TestStartAndStop(t *testing.T) {
	setup(t)
	lines := captureLog(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "account.json")
	if err := os.WriteFile(file, account(t, key), 0o600); err != nil {
		t.Fatal(err)
	}
	url, _ := startDB()
	t.Setenv("TASKPRO_RELAY_LISTEN", "127.0.0.1:0")
	for _, missing := range []string{"TASKPRO_RELAY_DATABASE", "TASKPRO_RELAY_GOOGLE"} {
		t.Setenv("TASKPRO_RELAY_DATABASE", url)
		t.Setenv("TASKPRO_RELAY_GOOGLE", file)
		t.Setenv(missing, "")
		if err := run(t.Context()); err == nil || !strings.Contains(err.Error(), missing) {
			t.Errorf("without %s: %v", missing, err)
		}
	}
	t.Setenv("TASKPRO_RELAY_GOOGLE", file)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := run(ctx); err != nil || !strings.Contains(lines.String(), "stopping") {
		t.Error(err, lines)
	}
}
