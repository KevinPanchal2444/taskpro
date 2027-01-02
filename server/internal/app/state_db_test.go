package app

import (
	"crypto/x509"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestBackupProblem(t *testing.T) {
	ago := func(hours int) time.Time { return time.Now().Add(-time.Duration(hours) * time.Hour) }
	for want, last := range map[string]backupNote{
		"not_yet": {},
		"none":    {setupAt: ago(1)},
		"":        {at: ago(20), setupAt: ago(1000), tried: ago(100)},
		"old":     {at: ago(27), setupAt: ago(1000), tried: ago(100)},
		"future":  {at: ago(-1), setupAt: ago(1000)},
		"untried": {at: ago(20), setupAt: ago(1000), missing: 2},
		"missing": {at: ago(20), setupAt: ago(100), missing: 2},
	} {
		if got := last.problem(); got != want {
			t.Errorf("%+v: %q, want %q", last, got, want)
		}
	}
}

// What the page about the state says, and what the administrators get a mail about.
func TestStateOfTheInstallation(t *testing.T) {
	if testing.Short() {
		t.Skip("needs a database")
	}
	defer func(files string, trusted *x509.CertPool) { filesFolder, authorities = files, trusted }(filesFolder, authorities)
	filesFolder, authorities = t.TempDir(), x509.NewCertPool()
	admin := dbtest.New(t, "state", db.Migrations())
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("taskpro_owner", "test")
	owner := "TASKPRO_DB_OWNER=" + u.String()
	u.User = nil
	day := 24 * time.Hour
	load := func(until time.Time, more ...string) Settings {
		t.Helper()
		certificate, key := certificateFiles(t, time.Now().Add(-day), until, "tasks.example.com")
		settings, _, err := Load(append(needed("TASKPRO_DB="+u.String(), "TASKPRO_URL=https://tasks.example.com", "TASKPRO_TLS=files", "TASKPRO_TLS_CERT="+certificate, "TASKPRO_TLS_KEY="+key), more...))
		if err != nil {
			t.Fatal(err)
		}
		return settings
	}
	if err := Migrate(t.Context(), append(needed("TASKPRO_DB="+u.String()), owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	good := load(time.Now().Add(90*day), "TASKPRO_SMTP_URL=smtp://mail.example.com", "TASKPRO_MAIL_FROM=tasks@example.com")
	database, err := db.Open(t.Context(), good.DB, []byte(good.SecretKey.Reveal()))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	conn := dbtest.Connect(t, admin)
	exec := func(sql string) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	look := func(when string, settings Settings, state, troubles string) {
		t.Helper()
		sender, err := newSender(settings, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, item := range statusOf(settings, database, sender)(t.Context()) {
			if item.What != "storage" { // another disk on each computer, and on Windows nobody knows
				got = append(got, strings.TrimRight(fmt.Sprintf("%s %s %s %d", item.What, item.State, item.Problem, item.Count), " "))
			} else if (item.Problem == "unreadable") != (runtime.GOOS != "linux") {
				t.Errorf("%s: %+v", when, item)
			}
		}
		if is := strings.Join(got, ", "); is != state {
			t.Errorf("%s:\n%s, want\n%s", when, is, state)
		}
		found, err := troublesOf(settings, database, sender)(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if is := strings.ReplaceAll(strings.Trim(fmt.Sprint(found), "[]"), "space_low", ""); strings.TrimSpace(is) != troubles {
			t.Errorf("%s: mails about %s, want %s", when, is, troubles)
		}
	}
	exec("insert into auth.instance_settings default values on conflict do nothing")
	look("before the set-up", good, "database ok  0, mail ok  0, jobs ok  0, backup warn not_yet 0, certificate ok  0", "")
	exec("update auth.instance_settings set setup_completed_at = now() - interval '49 hours'")
	look("without a backup", load(time.Now().Add(10*day), "TASKPRO_SMTP_URL=smtp://mail.example.com", "TASKPRO_MAIL_FROM=tasks@example.com"),
		"database ok  0, mail ok  0, jobs ok  0, backup wrong none 0, certificate warn soon 0", "backup_old certificate_ends")
	exec("update auth.instance_settings set last_backup_at = now() - interval '30 hours', last_backup_bytes = 5")
	look("after one bad night", good, "database ok  0, mail ok  0, jobs ok  0, backup wrong old 0, certificate ok  0", "")
	exec("update auth.instance_settings set last_backup_at = now()")
	exec(`insert into river.river_job (kind, queue, state, attempt, max_attempts, args, finalized_at, errors) values ('send_mail', 'now', 'cancelled', 1, 25, '{}', now(),
		array[jsonb_build_object('at', now(), 'error', 'JobCancelError: mail.example.com:25 refuses the password (535)')])`)
	look("after a fault", good, "database ok  0, mail wrong failing 0, jobs warn failed 1, backup ok  0, certificate ok  0", "")
	exec("insert into river.river_job (kind, queue, state, max_attempts, args, scheduled_at) values ('import', 'slow', 'available', 5, '{}', now() - interval '1 hour')")
	exec("insert into river.river_job (kind, queue, state, max_attempts, args, scheduled_at) values ('send_mail', 'now', 'available', 5, '{}', now() - interval '6 minutes')")
	look("while nobody works", load(time.Now().Add(-time.Hour)), "database ok  0, mail warn none 1, jobs wrong late 2, backup ok  0, certificate wrong ended 0", "")
}
