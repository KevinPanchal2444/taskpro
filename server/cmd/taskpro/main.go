// Command taskpro is the whole server. What each command does is in the package app.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/KevinPanchal2444/taskpro/server/internal/app"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	// Windows sends SIGTERM too, when the window is closed or the computer shuts down.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop) // a second signal ends the program at once
	if len(args) == 1 {
		switch args[0] {
		case "serve":
			return app.Serve(ctx, os.Environ(), os.Stdout, ":8080", app.Open)
		case "migrate":
			return app.Migrate(ctx, os.Environ(), os.Stdout)
		case "backup":
			return app.Backup(ctx, os.Environ(), "", os.Stdout)
		case "health":
			return app.Health(ctx, "127.0.0.1:8080")
		case "version":
			fmt.Println(app.Version())
			return nil
		}
	}
	if len(args) == 1 && args[0] == "doctor" {
		return app.Doctor(ctx, os.Environ(), "", os.Stdout)
	}
	if len(args) == 3 && args[0] == "doctor" && args[1] == "--only" {
		return app.Doctor(ctx, os.Environ(), args[2], os.Stdout)
	}
	if len(args) == 3 && args[0] == "backup" && args[1] == "--every" {
		return app.Backup(ctx, os.Environ(), args[2], os.Stdout)
	}
	if len(args) == 2 && args[0] == "restore" || len(args) == 3 && args[0] == "restore" && args[2] == "--replace" {
		return app.Restore(ctx, os.Environ(), args[1], len(args) == 3, os.Stdin, os.Stdout)
	}
	if len(args) == 2 && args[0] == "admin" && args[1] == "setup-link" {
		return app.SetupLink(ctx, os.Environ(), os.Stdout)
	}
	if len(args) == 3 && args[0] == "admin" && args[1] == "make-admin" {
		return app.MakeAdmin(ctx, os.Environ(), args[2], os.Stdout)
	}
	if len(args) == 3 && args[0] == "init" && args[1] == "--url" {
		return app.Init(".", args[2], os.Stdout)
	}
	if len(args) == 3 && args[0] == "admin" && args[1] == "password-link" {
		return app.PasswordLink(ctx, os.Environ(), args[2], os.Stdout)
	}
	if len(args) == 3 && args[0] == "admin" && args[1] == "reset-totp" {
		return app.ResetSecondStep(ctx, os.Environ(), args[2], os.Stdout)
	}
	if len(args) == 2 && args[0] == "admin" && args[1] == "rotate-key" {
		return app.RotateKey(ctx, os.Environ(), os.Stdin, os.Stdout)
	}
	return errors.New("usage: taskpro init --url https://tasks.example.com | serve | migrate | backup [--every 24h] | restore latest [--replace] | doctor [--only mail] | health | version | admin setup-link | admin password-link ann@example.com | admin make-admin ann@example.com | admin reset-totp ann@example.com | admin rotate-key")
}
