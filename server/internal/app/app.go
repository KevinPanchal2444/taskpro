// Package app reads the settings, puts the server together, and starts and stops it.
package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	nethttp "net/http"
	"runtime/debug"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/http"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/outbound"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
	"github.com/KevinPanchal2444/taskpro/server/internal/webhooks"
)

// Parts is what the server needs besides HTTP.
type Parts struct {
	Checks   []http.Check // all must pass before /readyz says yes
	DB       *db.DB
	Files    storage.Store
	Imports  *imports.Service
	Exports  *exports.Service
	Webhooks *webhooks.Service
	Status   func(context.Context) []http.PartState
	Close    func() // called after the last request
}

var version string // the image sets it when it is built

// Version is the version of this program.
func Version() string {
	if version != "" {
		return version
	}
	info, _ := debug.ReadBuildInfo()
	return info.Main.Version
}

// Serve runs the server until ctx ends, and then lets running requests finish. Log lines go to out.
func Serve(ctx context.Context, env []string, out io.Writer, address string,
	open func(context.Context, Settings, *slog.Logger) (Parts, error)) error {
	settings, warnings, err := Load(env)
	if err != nil {
		return err
	}
	log := newLog(out, settings, warnings)
	certificates, err := findCertificates(ctx, settings, log)
	if err != nil {
		return err
	}
	parts, err := open(ctx, settings, log)
	if err != nil {
		return err
	}
	defer parts.Close()
	if settings.MetricsAddr != "" {
		stop, err := serveMeasurements(settings, parts.DB, log)
		if err != nil {
			return fmt.Errorf("TASKPRO_METRICS_ADDR: %w", err)
		}
		defer stop()
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	accounts := identity.NewAccounts(parts.DB, []byte(settings.SecretKey.Reveal()))
	accounts.Outside, accounts.URL = outbound.NewClient(settings.PrivateNets), settings.URL
	server, err := http.New(http.Parts{Log: log, Checks: parts.Checks, DB: parts.DB, Accounts: accounts, Mails: settings.SMTPURL.Reveal() != "",
		Files: parts.Files, Imports: parts.Imports, Webhooks: parts.Webhooks, Status: parts.Status, MaxFile: settings.MaxFile, HasRoom: hasRoom, URL: settings.URL, Proxies: settings.TrustedProxies, Version: Version()})
	if err != nil {
		return err
	}
	if err := certificates.run(ctx, server, listener); err != nil {
		return err
	}
	log.Info("stopped")
	return nil
}

// leastRoom stays free on the disk, because the database may lie there too.
const leastRoom = 1e9

func hasRoom(bytes int64) bool {
	free, _, err := storage.Space(filesFolder)
	return err != nil || free >= leastRoom+uint64(bytes) // #nosec G115 -- a size is never negative
}

func newLog(out io.Writer, settings Settings, warnings []string) *slog.Logger {
	log := slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: settings.LogLevel}))
	for _, warning := range warnings {
		log.Warn(warning)
	}
	return log
}

// Health asks a server on this machine whether it runs.
func Health(ctx context.Context, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := nethttp.NewRequestWithContext(ctx, "GET", "http://"+address+"/healthz", nil)
	if err != nil {
		return err
	}
	answer, err := nethttp.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != nethttp.StatusOK {
		return fmt.Errorf("the server answers with status %d", answer.StatusCode)
	}
	return nil
}
