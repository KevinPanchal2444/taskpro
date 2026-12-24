package app

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// Without a mail server the server starts and says so, and only the roles that run jobs take one.
func TestRolesAndNoMailServer(t *testing.T) {
	env, owner, admin := emptyDatabase(t, "app_roles")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	conn := dbtest.Connect(t, admin)
	for role, want := range map[string]string{"web": "available", "worker": "cancelled", "all": "cancelled"} {
		t.Run(role, func(t *testing.T) {
			settings, _, err := Load(append(env, "TASKPRO_ROLE="+role))
			if err != nil {
				t.Fatal(err)
			}
			database, err := db.Open(t.Context(), settings.DB, []byte(settings.SecretKey.Reveal()))
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			if _, err := conn.Exec(t.Context(), "delete from river.river_job"); err != nil {
				t.Fatal(err)
			}
			if err := database.Auth(t.Context(), func(tx *db.Tx) error { return tx.Queue(t.Context(), mail.Job{Mail: mail.Test, ID: uuid.New()}) }); err != nil {
				t.Fatal(err)
			}
			var log strings.Builder
			parts, err := Open(t.Context(), settings, slog.New(slog.NewJSONHandler(&log, nil)))
			if err != nil {
				t.Fatal(err)
			}
			for _, check := range parts.Checks {
				if err := check.Run(t.Context()); err != nil {
					t.Errorf("%s: %v", check.Name, err)
				}
			}
			state := ""
			for end := time.Now().Add(3 * time.Second); state != "cancelled" && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
				if err := conn.QueryRow(t.Context(), "select state from river.river_job where kind = 'send_mail'").Scan(&state); err != nil {
					t.Fatal(err)
				}
			}
			parts.Close()
			if state != want {
				t.Errorf("the job is %s, want %s", state, want)
			}
			if strings.Count(log.String(), "no mail server: no mail is sent") != 1 || !strings.Contains(log.String(), `"msg":"mail","server":false,"works":false`) {
				t.Error(&log)
			}
		})
	}
}

// takeMail is a mail server for one connection. The texts of the mails go to texts.
func takeMail(conn net.Conn, texts chan<- string) {
	fmt.Fprint(conn, "220 ready\r\n")
	for in := textproto.NewReader(bufio.NewReader(conn)); ; {
		line, err := in.ReadLine()
		if err != nil {
			return
		}
		if line != "DATA" {
			fmt.Fprint(conn, "250 fine\r\n")
			continue
		}
		fmt.Fprint(conn, "354 go on\r\n")
		text, err := io.ReadAll(in.DotReader())
		if err != nil {
			return
		}
		texts <- string(text)
		fmt.Fprint(conn, "250 taken\r\n")
	}
}

// A whole server with a mail server: the link leads to this installation, and a stop gives the job back.
func TestMailAndStop(t *testing.T) {
	env, owner, admin := emptyDatabase(t, "app_mail")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	texts, silent := make(chan string, 9), make(chan bool, 9)
	go func() { // the first mail is taken; after that the mail server says nothing
		for first := true; ; first = false {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			if !first {
				silent <- true
				continue
			}
			takeMail(conn, texts)
		}
	}()
	settings, _, err := Load(append(env, "TASKPRO_SMTP_URL=smtp://"+listener.Addr().String(), "TASKPRO_MAIL_FROM=tasks@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, end := context.WithCancel(t.Context())
	defer end()
	parts, err := Open(ctx, settings, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			parts.Close()
		}
	}()
	database, err := db.Open(t.Context(), settings.DB, []byte(settings.SecretKey.Reveal()))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	person, conn := uuid.New(), dbtest.Connect(t, admin)
	if _, err := conn.Exec(t.Context(), "insert into auth.users (id, email, name) values ($1, 'ann@x.test', 'Ann')", person); err != nil {
		t.Fatal(err)
	}
	queue := func() {
		if err := database.Auth(t.Context(), func(tx *db.Tx) error { return tx.Queue(t.Context(), mail.Job{Mail: mail.Test, ID: person}) }); err != nil {
			t.Fatal(err)
		}
	}
	queue()
	select {
	case text := <-texts:
		if !strings.Contains(text, "https://tasks.example.com/") {
			t.Errorf("no link to this installation:\n%s", text)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no mail")
	}
	queue()
	select {
	case <-silent:
	case <-time.After(20 * time.Second):
		t.Fatal("no second mail")
	}
	start := time.Now()
	end()
	time.Sleep(6 * time.Second) // requests that still run
	parts.Close()
	closed = true
	if took := time.Since(start); took > 13*time.Second {
		t.Errorf("the 10 seconds of the job began only after the requests: %v", took)
	}
	var state string
	if err := conn.QueryRow(t.Context(), "select state from river.river_job where kind = 'send_mail' order by id desc limit 1").Scan(&state); err != nil || state != "available" {
		t.Errorf("after the stop the job is %s, %v", state, err)
	}
}
