package app

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/http"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/jobs"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
	"github.com/KevinPanchal2444/taskpro/server/internal/outbound"
	"github.com/KevinPanchal2444/taskpro/server/internal/webhooks"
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
	if err == nil {
		parts.Files, err = store(settings)
	}
	parts.Status = statusOf(settings, database, sender)
	parts.Imports = &imports.Service{DB: database, Files: parts.Files, MaxFile: settings.MaxFile, HasRoom: hasRoom, SecretKey: []byte(settings.SecretKey.Reveal()), Log: log, Pause: 100 * time.Millisecond,
		Outside: outbound.NewClient(settings.PrivateNets)}
	parts.Webhooks = &webhooks.Service{DB: database, Outside: outbound.NewClient(settings.PrivateNets), SecretKey: []byte(settings.SecretKey.Reveal()), Log: log}
	parts.Exports = &exports.Service{DB: database, Files: parts.Files, HasRoom: hasRoom, Log: log, Pause: 100 * time.Millisecond}
	if err == nil && settings.Role != "web" {
		var stop func()
		if stop, err = jobs.Start(ctx, database, sender, parts.Files, []byte(settings.SecretKey.Reveal()), parts.Imports, parts.Exports, troublesOf(settings, database, sender), log); err == nil {
			sending, end := context.WithCancel(ctx)
			ended := make(chan struct{})
			go func() { parts.Webhooks.Run(sending); close(ended) }()
			parts.Close = func() { end(); stop(); <-ended; database.Close() }
		}
	}
	if err != nil {
		database.Close()
		return Parts{}, err
	}
	if err := logSetup(ctx, settings, database, log); err != nil {
		parts.Close()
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
