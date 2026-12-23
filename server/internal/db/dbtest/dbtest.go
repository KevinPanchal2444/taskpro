// Package dbtest gives tests a real PostgreSQL in a container of its own.
package dbtest

import (
	"context"
	"fmt"
	"io/fs"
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

var (
	container string
	address   string
	startOnce sync.Once
	startErr  error
	// Migrations change roles, which all databases share. Two at once would collide.
	migrating sync.Mutex
)

// Main runs the tests of a package and removes the container afterwards.
func Main(m *testing.M) {
	code := m.Run()
	if container != "" {
		if out, err := exec.Command("docker", "rm", "-f", "-v", container).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "container %s was not removed: %s\n", container, out)
		}
	}
	os.Exit(code)
}

// New makes an empty database, migrates it as an owner without special rights, and returns the address
// for the superuser, who can switch to every role.
func New(t *testing.T, name string, migrations fs.FS) string {
	t.Helper()
	if testing.Short() {
		t.Skip("needs a database")
	}
	startOnce.Do(func() { startErr = start() })
	if startErr != nil {
		t.Fatal(startErr)
	}
	migrating.Lock()
	defer migrating.Unlock()
	ctx := context.Background()
	admin := Connect(t, url("postgres", "postgres"))
	if _, err := admin.Exec(ctx, "create database "+name+" owner taskpro_owner"); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, url("taskpro_owner", name), migrations); err != nil {
		t.Fatalf("migrate %s: %v", name, err)
	}
	return url("postgres", name)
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

func url(user, database string) string {
	return fmt.Sprintf("postgres://%s:test@%s/%s?sslmode=disable", user, address, database)
}

func start() error {
	// The data lies in memory and is gone with the container, so it need not survive a power cut.
	out, err := docker("run", "-d", "-p", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql", "-e", "POSTGRES_PASSWORD=test",
		image, "-c", "fsync=off", "-c", "jit=off")
	if err != nil {
		return fmt.Errorf("these tests need Docker: %w", err)
	}
	container = out
	if out, err = docker("port", container, "5432/tcp"); err != nil {
		return err
	}
	address = strings.Fields(out)[0]
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		conn, err := pgx.Connect(ctx, url("postgres", "postgres"))
		if err == nil {
			defer conn.Close(ctx)
			_, err = conn.Exec(ctx, "create role taskpro_owner login createdb createrole password 'test'")
			return err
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
