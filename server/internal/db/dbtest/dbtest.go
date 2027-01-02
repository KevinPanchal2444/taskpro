// Package dbtest gives tests a real PostgreSQL in a container of its own.
package dbtest

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
)

// The official image postgres:18, fixed by its hash.
const image = "postgres@sha256:5bf055c7e002b432aea71501b03b09c53097f68e4456a87529efb48637fae579"

// Server is a PostgreSQL in a container.
type Server struct {
	container string
	address   string
	// Migrations change roles, which all databases share. Two at once would collide.
	migrating sync.Mutex
}

var (
	shared    *Server
	startOnce sync.Once
	startErr  error
)

// The address of a server that another program has started with Address, so that several can use one.
const sharedAddress = "TASKPRO_TEST_DB"

// Address starts the server and says where it is, for other programs that get it in TASKPRO_TEST_DB.
func Address(t *testing.T) string {
	t.Helper()
	startShared(t)
	return shared.address
}

// Alone lets nobody else change the roles of the server until done is called, not even another program.
func Alone(t *testing.T) (done func()) {
	t.Helper()
	startShared(t)
	conn := Connect(t, shared.url("postgres", "postgres"))
	if _, err := conn.Exec(t.Context(), "select pg_advisory_lock(1)"); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := conn.Close(t.Context()); err != nil {
			t.Error(err)
		}
	}
}

// Main runs the tests of a package and removes the container afterwards.
func Main(m *testing.M) {
	runTool()
	code := m.Run()
	if shared != nil {
		shared.remove()
	}
	os.Exit(code)
}

// New makes an empty database, migrates it as an owner without special rights, and returns the address
// for the superuser, who can switch to every role.
func New(t *testing.T, name string, migrations fs.FS) string {
	t.Helper()
	startShared(t)
	return shared.New(t, name, migrations)
}

func startShared(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("needs a database")
	}
	startOnce.Do(func() {
		if address := os.Getenv(sharedAddress); address != "" {
			shared = &Server{address: address}
			return
		}
		// The data lies in memory and is gone with the container, so it need not survive a power cut.
		shared, startErr = start([]string{"-p", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql"}, "-c", "fsync=off",
			"-c", "max_connections=200") // four servers of the browser tests share it, each with up to 33
	})
	if startErr != nil {
		t.Fatal(startErr)
	}
}

// Lasting starts a server of its own that writes to the disk like a real one, with the processors, memory and settings
// of a machine with 8 GB. It can be restarted.
func Lasting(t *testing.T) *Server {
	t.Helper()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String() // chosen here, because Docker would choose another one at each start
	_ = free.Close()
	s, err := start([]string{"-p", address + ":5432", "--cpus", "4", "--memory", "5g", "--shm-size", "1g"},
		"-c", "shared_buffers=1GB", "-c", "effective_cache_size=3GB", "-c", "random_page_cost=1.1", "-c", "max_connections=50",
		// Without the collector all connections write into one pipe, and long lines of two of them get mixed.
		"-c", "logging_collector=on", "-c", "log_directory="+logs, "-c", "log_filename=postgres.log", "-c", "log_rotation_age=0", "-c", "log_rotation_size=0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.remove)
	return s
}

// Restart stops the server, politely or by killing it in the middle of its work, starts it and waits until it answers.
// It is not a power cut: what the server handed to the operating system is still written.
func (s *Server) Restart(kill bool) error {
	how := []string{"stop", s.container}
	if kill {
		how[0] = "kill"
	}
	if _, err := docker(how...); err != nil {
		return err
	}
	if _, err := docker("start", s.container); err != nil {
		return err
	}
	return s.first(func(context.Context, *pgx.Conn) error { return nil })
}

// New is like the function New, on this server.
func (s *Server) New(t *testing.T, name string, migrations fs.FS) string {
	t.Helper()
	s.migrating.Lock()
	defer s.migrating.Unlock()
	ctx := context.Background()
	admin := Connect(t, s.url("postgres", "postgres"))
	if _, err := admin.Exec(ctx, "create database "+name+" owner taskpro_owner"); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, s.url("taskpro_owner", name), migrations); err != nil {
		t.Fatalf("migrate %s: %v", name, err)
	}
	return s.url("postgres", name)
}

// Key is the secret key of the installations in tests.
var Key = bytes.Repeat([]byte{7}, 32)

// Open makes an empty database and opens it as the server does. It also returns the address for the superuser.
func Open(t *testing.T, name string) (d *db.DB, admin string) {
	t.Helper()
	admin = New(t, name, db.Migrations())
	shared.migrating.Lock() // two databases of one server cannot set the password of the same role at the same moment
	err := db.SetPasswords(t.Context(), shared.url("taskpro_owner", name), Key)
	shared.migrating.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	d, err = db.Open(t.Context(), fmt.Sprintf("postgres://%s/%s?sslmode=disable", shared.address, name), Key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d, admin
}

// Look connects the superuser to a database that Open has made.
func Look(t *testing.T, name string) *pgx.Conn {
	t.Helper()
	return Connect(t, shared.url("postgres", name))
}

// Connect opens a connection that is closed when the test ends.
func Connect(t *testing.T, url string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

const logs = "/tmp/log"

// Log is what a server made by Lasting has written.
func (s *Server) Log() (string, error) {
	out, err := docker("exec", s.container, "cat", logs+"/postgres.log")
	return out + "\n", err // docker takes the last one away, and the last entry would not be whole
}

func (s *Server) url(user, database string) string {
	return fmt.Sprintf("postgres://%s:test@%s/%s?sslmode=disable", user, s.address, database)
}

func (s *Server) remove() {
	if s.container == "" {
		return // it belongs to another program
	}
	if _, err := docker("rm", "-f", "-v", s.container); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func start(options []string, settings ...string) (*Server, error) {
	run := append([]string{"run", "-d", "-e", "POSTGRES_PASSWORD=test"}, options...)
	out, err := docker(append(append(run, image, "-c", "jit=off"), settings...)...)
	if err != nil {
		return nil, fmt.Errorf("these tests need Docker: %w", err)
	}
	s := &Server{container: out}
	if err := s.prepare(); err != nil {
		s.remove()
		return nil, err
	}
	return s, nil
}

// prepare waits until the server answers and makes the role that owns the databases.
func (s *Server) prepare() error {
	out, err := docker("port", s.container, "5432/tcp")
	if err != nil {
		return err
	}
	s.address = strings.Fields(out)[0]
	return s.first(func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "create role taskpro_owner login createdb createrole password 'test'")
		return err
	})
}

// first does something with the first connection that succeeds.
func (s *Server) first(do func(context.Context, *pgx.Conn) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		conn, err := pgx.Connect(ctx, s.url("postgres", "postgres"))
		if err == nil {
			defer conn.Close(ctx)
			return do(ctx, conn)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("PostgreSQL did not start: %w", err)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func docker(args ...string) (string, error) {
	cmd := exec.Command("docker", args...)
	var fault strings.Builder
	cmd.Stderr = &fault
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", args[0], err, fault.String())
	}
	return strings.TrimSpace(string(out)), nil
}
