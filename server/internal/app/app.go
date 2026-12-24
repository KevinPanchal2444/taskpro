// Package app reads the settings, puts the server together, and starts and stops it.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	nethttp "net/http"
	"runtime/debug"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/http"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

// Parts is what the server needs besides HTTP.
type Parts struct {
	Checks []http.Check // all must pass before /readyz says yes
	DB     *db.DB
	Close  func() // called after the last request
}

// Serve runs the server until ctx ends, and then lets running requests finish. Log lines go to out.
func Serve(ctx context.Context, env []string, out io.Writer, address string,
	open func(context.Context, Settings, *slog.Logger) (Parts, error)) error {
	settings, warnings, err := Load(env)
	if err != nil {
		return err
	}
	if settings.TLS != "off" {
		// Without this line, passwords would travel unencrypted although the setting promises the opposite.
		return errors.New("TASKPRO_TLS: this version cannot encrypt connections yet and works only with the value off")
	}
	log := newLog(out, settings, warnings)
	parts, err := open(ctx, settings, log)
	if err != nil {
		return err
	}
	defer parts.Close()
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	log.Info("started", "listen", listener.Addr().String())
	info, _ := debug.ReadBuildInfo()
	server, err := http.New(http.Parts{Log: log, Checks: parts.Checks, DB: parts.DB, Accounts: identity.NewAccounts(parts.DB), URL: settings.URL, Proxies: settings.TrustedProxies, Version: info.Main.Version})
	if err != nil {
		return err
	}
	if err := server.Run(ctx, listener); err != nil {
		return err
	}
	log.Info("stopped")
	return nil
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
