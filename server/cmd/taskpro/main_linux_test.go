package main

import (
	"context"
	"encoding/base64"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

const asProgram = "RUN_AS_PROGRAM=1"

func TestMain(m *testing.M) {
	if os.Getenv("RUN_AS_PROGRAM") != "" {
		main()
		return
	}
	dbtest.Main(m)
}

// The program itself with a real environment and a real signal, which the tests of the package app do not reach.
// Only on Linux, where it runs in earnest: Windows cannot send a signal to one program.
func TestProgram(t *testing.T) {
	u, err := url.Parse(dbtest.New(t, "program", db.Migrations()))
	if err != nil {
		t.Fatal(err)
	}
	u.User = nil
	server := "TASKPRO_DB=" + u.String()
	u.User = url.UserPassword("taskpro_owner", "test")
	owner := "TASKPRO_DB_OWNER=" + u.String()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	program := func(command string, more ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, os.Args[0], command)
		c.Env = append([]string{asProgram, "TASKPRO_URL=https://tasks.example.com", "TASKPRO_TLS=off", server,
			"TASKPRO_SECRET_KEY=" + base64.StdEncoding.EncodeToString(make([]byte, 32))}, more...)
		return c
	}
	if out, err := program("migrate").CombinedOutput(); err == nil || !strings.Contains(string(out), "TASKPRO_DB_OWNER: missing") {
		t.Errorf("migrate without the owner: %v %s", err, out)
	}
	if out, err := program("migrate", owner).CombinedOutput(); err != nil {
		t.Fatalf("migrate: %v %s", err, out)
	}
	var log strings.Builder
	serve := program("serve")
	serve.Stdout, serve.Stderr = &log, &log
	if err := serve.Start(); err != nil {
		t.Fatal(err)
	}
	for program("health").Run() != nil {
		if ctx.Err() != nil {
			t.Fatal("the server does not answer")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := serve.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := serve.Wait(); err != nil || !strings.Contains(log.String(), `"msg":"stopped"`) {
		t.Errorf("after SIGTERM: %v %s", err, &log)
	}
}
