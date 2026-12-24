package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/http"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/jobs"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// After a restart of the machine Docker starts the containers in any order. Tests shorten it.
var databaseWait = 2 * time.Minute

// Open puts together what the server needs besides HTTP.
func Open(ctx context.Context, settings Settings, log *slog.Logger) (Parts, error) {
	database, err := openDatabase(ctx, settings, log)
	if err != nil {
		return Parts{}, err
	}
	parts := Parts{Checks: []http.Check{{Name: "database", Run: database.CheckVersion}}, DB: database, Close: database.Close}
	sender, err := newSender(settings, log)
	if err == nil && settings.Role != "web" {
		var stop func()
		if stop, err = jobs.Start(ctx, database, sender, []byte(settings.SecretKey.Reveal()), log); err == nil {
			parts.Close = func() { stop(); database.Close() }
		}
	}
	if err != nil {
		database.Close()
		return Parts{}, err
	}
	if state, err := jobs.ReadMailState(ctx, database, sender); err == nil {
		log.Info("mail", "server", state.Server, "works", state.Works(), "waiting", state.Waiting, "failed", state.Failed, "last_fault", state.LastFault)
	}
	return parts, nil
}

// newSender returns nil if there is no mail server. Everything else works without one.
func newSender(settings Settings, log *slog.Logger) (*mail.Sender, error) {
	if settings.SMTPURL.Reveal() == "" {
		log.Warn("no mail server: no mail is sent until TASKPRO_SMTP_URL is set")
		return nil, nil
	}
	installation, err := url.Parse(settings.URL)
	if err != nil {
		return nil, err
	}
	return mail.NewSender(settings.SMTPURL.Reveal(), settings.MailFrom, installation)
}

func openDatabase(ctx context.Context, settings Settings, log *slog.Logger) (*db.DB, error) {
	end := time.Now().Add(databaseWait)
	for told := false; ; told = true {
		database, err := db.Open(ctx, settings.DB, []byte(settings.SecretKey.Reveal()))
		if !errors.Is(err, db.ErrNotThere) || time.Now().After(end) {
			return database, err
		}
		if !told {
			log.Warn("waiting for the database", "error", err.Error())
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// Migrate brings the database up to date and gives the server's roles their passwords. It runs before each start of
// the server, as the owner of the tables.
func Migrate(ctx context.Context, env []string, out io.Writer) error {
	settings, warnings, err := LoadForOwner(env)
	if err != nil {
		return err
	}
	log := newLog(out, settings, warnings)
	if err := db.Migrate(ctx, settings.DBOwner.Reveal(), db.Migrations()); err != nil {
		return err
	}
	if err := db.SetPasswords(ctx, settings.DBOwner.Reveal(), []byte(settings.SecretKey.Reveal())); err != nil {
		return err
	}
	log.Info("the database is up to date")
	return nil
}

// PasswordLink writes a link for a new password to out, for when mail does not work.
func PasswordLink(ctx context.Context, env []string, address string, out io.Writer) error {
	settings, warnings, err := Load(env)
	if err != nil {
		return err
	}
	installation, err := url.Parse(settings.URL)
	if err != nil {
		return err
	}
	database, err := openDatabase(ctx, settings, newLog(out, settings, warnings))
	if err != nil {
		return err
	}
	defer database.Close()
	token, err := identity.NewAccounts(database, []byte(settings.SecretKey.Reveal())).PasswordLink(ctx, address)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "This link sets a new password for %s, once and within an hour:\n%s\n", address, mail.Link(installation, mail.ResetPassword, token))
	return err
}
