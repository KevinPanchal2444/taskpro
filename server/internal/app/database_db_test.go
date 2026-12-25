package app

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	nethttp "net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// emptyDatabase gives the settings for a database without tables: those of the server, and the one for its owner.
func emptyDatabase(t *testing.T, name string) (server []string, owner, admin string) {
	t.Helper()
	admin = dbtest.New(t, name+"_other", db.Migrations())
	if _, err := dbtest.Connect(t, admin).Exec(t.Context(), "create database "+name+" owner taskpro_owner"); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	admin = u.String()
	u.User = url.UserPassword("taskpro_owner", "test")
	owner = "TASKPRO_DB_OWNER=" + u.String()
	u.User = nil
	server = needed("TASKPRO_TLS=off")
	for i := range server {
		if strings.HasPrefix(server[i], "TASKPRO_DB=") {
			server[i] = "TASKPRO_DB=" + u.String()
		}
	}
	return server, owner, admin
}

// serve runs the server as the program does, until the test ends. The function waits for its line "started".
func serve(t *testing.T, env []string) (started func() string) {
	t.Helper()
	started, stop := serveUntil(t, env)
	t.Cleanup(stop)
	return started
}

// serveUntil runs the server until stop is called.
func serveUntil(t *testing.T, env []string) (started func() string, stop func()) {
	t.Helper()
	ctx, end := context.WithCancel(context.WithoutCancel(t.Context()))
	log, out := io.Pipe()
	address, ended := make(chan string, 1), make(chan error, 1)
	go func() { ended <- Serve(ctx, env, out, "127.0.0.1:0", Open); out.Close() }()
	go func() {
		defer close(address)
		for lines := bufio.NewScanner(log); lines.Scan(); {
			var line struct{ Msg, Listen string }
			if json.Unmarshal(lines.Bytes(), &line) == nil && line.Msg == "started" {
				address <- line.Listen
			}
		}
	}()
	return func() string { return <-address }, func() {
		end()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	}
}

// getReady asks under the name in the settings, as a proxy does.
func getReady(address string) (*nethttp.Response, error) {
	request, err := nethttp.NewRequest("GET", "http://"+address+"/readyz", nil)
	if err != nil {
		return nil, err
	}
	request.Host = "tasks.example.com"
	return nethttp.DefaultClient.Do(request)
}

func ready(t *testing.T, address string) int {
	t.Helper()
	answer, err := getReady(address)
	if err != nil {
		t.Fatal(err)
	}
	answer.Body.Close()
	return answer.StatusCode
}

func TestMigrateThenServe(t *testing.T) {
	env, owner, admin := emptyDatabase(t, "app_first_start")
	short, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := Serve(short, env, io.Discard, "127.0.0.1:0", Open); err == nil || !strings.Contains(err.Error(), "run `taskpro migrate`") {
		t.Fatalf("without migrate: %v", err)
	}
	for range 2 { // it runs at every start
		if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	address := serve(t, env)()
	if status := ready(t, address); status != 200 {
		t.Errorf("/readyz says %d", status)
	}
	if _, err := dbtest.Connect(t, admin).Exec(t.Context(), "insert into goose_db_version (version_id, is_applied) values (9999, true)"); err != nil {
		t.Fatal(err)
	}
	status := ready(t, address) // for a second it is the old answer
	for end := time.Now().Add(5 * time.Second); status != 503 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		status = ready(t, address)
	}
	if status != 503 {
		t.Errorf("/readyz says %d for a version of the database that the server does not know", status)
	}
}

// After a restart of the machine Docker starts the containers in any order.
func TestWaitsForTheDatabase(t *testing.T) {
	env, owner, admin := emptyDatabase(t, "app_late")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	door := free.Addr().String()
	free.Close()
	for i := range env {
		env[i] = strings.Replace(env[i], u.Host, door, 1)
	}
	started := serve(t, env)
	time.Sleep(1500 * time.Millisecond) // nobody listens yet
	listener, err := net.Listen("tcp", door)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go forward(listener, u.Host, &sync.RWMutex{})
	if status := ready(t, started()); status != 200 {
		t.Errorf("/readyz says %d", status)
	}
}

// forward passes connections on to the database. While somebody holds the lock nothing gets through, as in a network that
// has gone away without a word.
func forward(listener net.Listener, database string, hanging *sync.RWMutex) {
	for {
		from, err := listener.Accept()
		if err != nil {
			return
		}
		to, err := net.Dial("tcp", database)
		if err != nil {
			from.Close()
			return
		}
		go func() { _, _ = io.Copy(slowly{to, hanging}, from); to.Close() }()
		go func() { _, _ = io.Copy(slowly{from, hanging}, to); from.Close() }()
	}
}

type slowly struct {
	to      io.Writer
	hanging *sync.RWMutex
}

func (s slowly) Write(p []byte) (int, error) {
	s.hanging.RLock()
	defer s.hanging.RUnlock()
	return s.to.Write(p)
}

func TestDoesNotWaitForever(t *testing.T) {
	defer func(before time.Duration) { databaseWait = before }(databaseWait)
	databaseWait = 1200 * time.Millisecond
	start := time.Now()
	err := Serve(t.Context(), needed("TASKPRO_TLS=off", "TASKPRO_DB=postgres://127.0.0.1:1/taskpro"), io.Discard, "127.0.0.1:0", Open)
	if took := time.Since(start); err == nil || !strings.Contains(err.Error(), "127.0.0.1:1") || took < databaseWait || took > 10*time.Second {
		t.Errorf("%v after %v", err, took)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	databaseWait = time.Minute
	start = time.Now()
	if err := Serve(ctx, needed("TASKPRO_TLS=off", "TASKPRO_DB=postgres://127.0.0.1:1/taskpro"), io.Discard, "127.0.0.1:0", Open); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("a stop while waiting: %v after %v", err, time.Since(start))
	}
}

// For an administrator who is locked out while no mail works.
func TestPasswordLink(t *testing.T) {
	env, owner, admin := emptyDatabase(t, "password_link")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	conn := dbtest.Connect(t, admin)
	if _, err := conn.Exec(t.Context(), "insert into auth.users (email, name) values ('ann@example.com', 'Ann')"); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := PasswordLink(t.Context(), env, "nobody@example.com", &out); err == nil || strings.Contains(out.String(), "#") {
		t.Errorf("without an account: %v %s", err, &out)
	}
	if err := PasswordLink(t.Context(), env, "Ann@example.com", &out); err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(strings.TrimSpace(out.String()), "https://tasks.example.com/reset#")
	settings, _, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(t.Context(), settings.DB, []byte(settings.SecretKey.Reveal()))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	client := identity.Client{IP: netip.MustParseAddr("192.0.2.1")}
	if err := identity.NewAccounts(database, []byte(settings.SecretKey.Reveal())).ResetPassword(t.Context(), client, token, "violet harbour ladder"); err != nil {
		t.Errorf("the link does not work: %v\n%s", err, &out)
	}
	var origin string
	if err := conn.QueryRow(t.Context(), "select user_agent from auth.security_events where kind = 'password_link' and ip is null").Scan(&origin); err != nil || origin != "command line" {
		t.Errorf("the security log names %q as the origin, %v", origin, err)
	}
}
