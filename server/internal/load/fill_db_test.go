// Package load measures the whole server with the largest planned installation: how long the frequent queries take, what
// they read, and what happens while a hundred people work. It holds only tests. Without flags they are small and fast and
// show that the measurement itself still works. The full one, which takes about 45 minutes and needs Docker:
//
//	go test ./server/internal/load -v -count=1 -timeout 90m -tasks 100000 -runs 40 -for 30m -busy 1m
package load

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/app"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

var (
	size   = flag.Int("tasks", 2000, "how many tasks the workspace has; the plan says 100000")
	runs   = flag.Int("runs", 3, "how often each frequent query is asked")
	length = flag.Duration("for", 8*time.Second, "how long people work at the usual speed")
	busy   = flag.Duration("busy", 2*time.Second, "how long they then work at the highest speed")

	//go:embed testdata/fill.sql
	fillSQL string
)

// isFull says whether the numbers can be compared with the promises of the plan.
func isFull() bool { return *size >= 100_000 }

const (
	serverAddress = "LOAD_TEST_LISTEN"
	site          = "http://localhost:5173"
)

// The test program is also the server, in a process of its own, so that its memory can be measured.
func TestMain(m *testing.M) {
	if listen := os.Getenv(serverAddress); listen != "" {
		fmt.Fprintln(os.Stderr, app.Serve(context.Background(), os.Environ(), os.Stderr, listen, app.Open))
		os.Exit(1)
	}
	dbtest.Main(m)
}

// installation is a server with a full database.
type installation struct {
	*testing.T
	postgres         *dbtest.Server
	conn             *pgx.Conn // of the superuser
	env              []string
	address, metrics string
	client           *http.Client
	stop             func()
}

func install(t *testing.T) *installation {
	t.Helper()
	if testing.Short() {
		t.Skip("needs a database")
	}
	postgres := dbtest.Lasting(t)
	admin := postgres.New(t, "load", db.Migrations())
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("taskpro_owner", "test")
	owner := u.String()
	u.User = nil
	i := &installation{T: t, postgres: postgres, conn: dbtest.Connect(t, admin), address: free(t), metrics: free(t),
		client: &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 300}}}
	i.env = []string{"TASKPRO_URL=" + site, "TASKPRO_SECRET_KEY=" + base64.StdEncoding.EncodeToString(dbtest.Key), "TASKPRO_DB=" + u.String(),
		"TASKPRO_LOG_LEVEL=warn", "TASKPRO_METRICS_ADDR=" + i.metrics}
	if err := app.Migrate(t.Context(), append(i.env, "TASKPRO_DB_OWNER="+owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	// Without triggers and foreign keys, which would take hours.
	i.exec("set session_replication_role = replica; set synchronous_commit = off; set work_mem = '128MB'; set maintenance_work_mem = '512MB'")
	i.exec("create schema load; create function load.size() returns int language sql immutable as 'select " + fmt.Sprint(*size) + "'")
	i.exec(fillSQL)
	i.exec("reset session_replication_role")
	i.exec("vacuum (analyze)")
	took := time.Since(start)
	t.Logf("%d tasks, %d comments, %d events and what belongs to them in %v, %s", i.count("tasks"), i.count("comments"), i.count("events"), took.Round(time.Second), one[string](i, "select pg_size_pretty(pg_database_size('load'))"))
	if isFull() && took > 5*time.Minute {
		t.Error("filling the database takes too long")
	}
	i.start()
	return i
}

func free(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

func (i *installation) exec(sql string) {
	i.Helper()
	if _, err := i.conn.PgConn().Exec(i.Context(), sql).ReadAll(); err != nil {
		i.Fatalf("%.80s: %v", sql, err)
	}
}

func one[T any](i *installation, sql string, args ...any) (value T) {
	i.Helper()
	if err := i.conn.QueryRow(i.Context(), sql, args...).Scan(&value); err != nil {
		i.Fatalf("%s: %v", sql, err)
	}
	return value
}

func (i *installation) count(table string) int {
	i.Helper()
	return one[int](i, "select count(*) from "+table)
}

// start starts the server, or a new one instead of the old one.
func (i *installation) start() {
	i.Helper()
	if i.stop != nil {
		i.stop()
	}
	server := exec.Command(os.Args[0])
	server.Env = append(append(os.Environ(), i.env...), serverAddress+"="+i.address)
	server.Stderr = os.Stderr
	if err := server.Start(); err != nil {
		i.Fatal(err)
	}
	ended := false
	i.stop = func() {
		if !ended {
			ended = true
			_ = server.Process.Kill()
			_ = server.Wait()
		}
	}
	i.Cleanup(i.stop)
	for end := time.Now().Add(20 * time.Second); app.Health(i.Context(), i.address) != nil; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			i.Fatal("the server does not start")
		}
	}
}

// id is what testdata/fill.sql makes from a name.
func id(name string) string { return dbtest.ID(name) }

// refused is an answer that is none.
type refused struct {
	status int
	body   string
}

func (r refused) Error() string { return fmt.Sprintf("%d %.300s", r.status, r.body) }

// request prepares what the web app of a person would send. The path begins inside the workspace.
func (i *installation) request(ctx context.Context, person int, method, path, body string) *http.Request {
	r, err := http.NewRequestWithContext(ctx, method, "http://"+i.address+"/api/v1/workspaces/"+id("workspace")+path, strings.NewReader(body))
	if err != nil {
		panic(err)
	}
	r.Host = strings.TrimPrefix(site, "http://")
	r.Header.Set("Cookie", fmt.Sprintf("__Host-taskpro=token-%d", person))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		r.Header.Set("Idempotency-Key", uuid.NewString())
	}
	return r
}

// ask sends a request and waits for the whole answer.
func (i *installation) ask(ctx context.Context, person int, method, path, body string, answer any) error {
	response, err := i.client.Do(i.request(ctx, person, method, path, body))
	if err != nil {
		return err
	}
	said, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		return refused{response.StatusCode, string(said)}
	}
	if answer == nil {
		return nil
	}
	return json.Unmarshal(said, answer)
}
