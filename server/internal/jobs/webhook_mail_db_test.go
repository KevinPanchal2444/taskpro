package jobs

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// The mail names the project, which may be private. So it goes only to somebody who still looks after the webhook.
func TestMailAboutAWebhook(t *testing.T) {
	d, admin := dbtest.Open(t, "jobs_webhook_mail")
	dbtest.Fill(t, admin)
	conn := dbtest.Connect(t, admin)
	exec := func(sql string, values ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, values...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	w := &sendMail{database: d}
	for _, c := range []struct {
		name, by, project, slug string // project is a value of SQL
		until                   string // what ends the right to look after it
	}{
		{"of a private project", "pman", "t.id('priv')", "one/p/PRF", "delete from project_members where user_id = t.id('pman')"},
		{"of the workspace", "admin", "null", "one", "update workspace_members set role = 'member', role_id = null where user_id = t.id('admin')"},
	} {
		hook := uuid.New()
		exec("insert into webhooks (id, workspace_id, project_id, url, secret_sealed, event_kinds, enabled, created_by) values ($1, $2, "+c.project+", 'https://hidden.test/secret', 'x', '{task.created}', false, t.id('"+c.by+"'))", hook, dbtest.One)
		m, _, err := w.load(t.Context(), mail.Job{Mail: mail.WebhookOff, ID: hook})
		if err != nil || m.Slug != c.slug || m.Receiver != "hidden.test" || m.To == "" {
			t.Errorf("%s: %q %q %q, %v", c.name, m.To, m.Slug, m.Receiver, err)
		}
		exec(c.until)
		_, _, err = w.load(t.Context(), mail.Job{Mail: mail.WebhookOff, ID: hook})
		if _, ok := errors.AsType[notNeeded](err); !ok {
			t.Errorf("%s: a mail to somebody who no longer looks after it: %v", c.name, err)
		}
	}
}

// An owner who was deactivated hears of a new one too, and somebody whose account is deleted does not.
func TestMailAboutANewOwner(t *testing.T) {
	d, admin := dbtest.Open(t, "jobs_owner_mail")
	dbtest.Fill(t, admin)
	conn := dbtest.Connect(t, admin)
	job := mail.Job{Mail: mail.OwnerNamed, ID: uuid.MustParse(dbtest.ID("owner")), Workspace: uuid.MustParse(dbtest.One), Owner: uuid.MustParse(dbtest.ID("admin"))}
	for _, column := range []string{"deactivated_at", "deleted_at"} {
		if _, err := conn.Exec(t.Context(), "update auth.users set "+column+" = now() where id = $1", job.ID); err != nil {
			t.Fatal(err)
		}
		m, _, err := (&sendMail{database: d}).load(t.Context(), job)
		if _, no := errors.AsType[notNeeded](err); no != (column == "deleted_at") || !no && (m.Person != "admin" || m.Workspace != "One" || m.Slug != "one" || m.To != "owner@x.test") {
			t.Errorf("%s: %+v %v", column, m, err)
		}
	}
}
