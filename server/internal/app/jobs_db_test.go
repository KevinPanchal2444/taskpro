package app

import (
	"io"
	"log/slog"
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
				if err := conn.QueryRow(t.Context(), "select state from river.river_job").Scan(&state); err != nil {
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
