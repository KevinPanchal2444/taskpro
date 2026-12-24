package dbtest

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Tools gives this test pg_dump and pg_restore, which few computers have. They are copies of the test's own program:
// Main sees their names, and runs the real ones inside the container of the database.
func Tools(t *testing.T) {
	t.Helper()
	startShared(t)
	program, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	for _, name := range []string{"pg_dump", "pg_restore"} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(folder, name), program, 0o700); err != nil { // #nosec G306 -- a program must be executable
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DBTEST_CONTAINER", shared.container) // for a call without an address
}

// runTool is the whole program if it was called as one of the tools.
func runTool() {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if name != "pg_dump" && name != "pg_restore" {
		return
	}
	container, args := os.Getenv("DBTEST_CONTAINER"), os.Args[1:]
	for i, arg := range args {
		if address, ok := strings.CutPrefix(arg, "--dbname="); ok {
			u, err := url.Parse(address)
			if err != nil {
				panic(err)
			}
			// A filter of docker finds no port that Docker has chosen itself.
			all, err := docker("ps", "--format", "{{.ID}} {{.Ports}}")
			if err != nil {
				panic(err)
			}
			for line := range strings.Lines(all) {
				if strings.Contains(line, ":"+u.Port()+"->") {
					container = strings.Fields(line)[0]
				}
			}
			u.Host = "127.0.0.1:5432"
			args[i] = "--dbname=" + u.String()
		}
	}
	cmd := exec.Command("docker", append([]string{"exec", "-i", "-e", "PGPASSWORD", container, name}, args...)...) // #nosec G702 -- only the program of a test comes here
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if name == "pg_dump" && os.Getenv("DBTEST_HALF") != "" { // for a test: a dump that is cut off, without any fault
		cmd.Stdout = nil
		dump, _ := cmd.Output()
		_, _ = os.Stdout.Write(dump[:len(dump)/2])
		os.Exit(0)
	}
	if cmd.Run() != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// Empty makes a database without tables on the server that all tests share, as `taskpro init` does, and returns the
// address for its owner.
func Empty(t *testing.T, name string) (owner string) {
	t.Helper()
	startShared(t)
	return shared.Empty(t, name)
}

// Empty is like the function Empty, on this server.
func (s *Server) Empty(t *testing.T, name string) (owner string) {
	t.Helper()
	if _, err := Connect(t, s.url("postgres", "postgres")).Exec(context.Background(), "create database "+name+" owner taskpro_owner"); err != nil {
		t.Fatal(err)
	}
	return s.url("taskpro_owner", name)
}

// Admin is the address of the same database for the superuser.
func Admin(t *testing.T, owner string) string {
	t.Helper()
	u, err := url.Parse(owner)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("postgres", "test")
	return u.String()
}
