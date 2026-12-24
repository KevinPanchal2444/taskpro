// Command taskpro is the whole server. What each command does is in the package app.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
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
	if len(args) == 1 {
		switch args[0] {
		case "serve":
			return serve()
		case "health":
			return app.Health(context.Background(), "127.0.0.1:8080")
		case "version":
			info, _ := debug.ReadBuildInfo()
			fmt.Println(info.Main.Version)
			return nil
		}
	}
	return errors.New("usage: taskpro serve | health | version")
}

func serve() error {
	// Windows sends SIGTERM too, when the window is closed or the computer shuts down.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop) // a second signal ends the program at once
	return app.Serve(ctx, os.Environ(), os.Stdout, ":8080", open)
}

func open(context.Context, app.Settings, *slog.Logger) (app.Parts, error) {
	return app.Parts{Close: func() {}}, nil
}
