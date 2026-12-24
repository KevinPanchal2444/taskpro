package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"
)

const (
	// The same image as in server/internal/db/dbtest.
	postgres      = "postgres@sha256:5bf055c7e002b432aea71501b03b09c53097f68e4456a87529efb48637fae579"
	webAddress    = "127.0.0.1:5173"
	serverAddress = "127.0.0.1:8089"
)

// up runs the example until Ctrl+C or until one part of it fails, then removes everything it started.
func up() (err error) {
	stopped, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer func() {
		if stopped.Err() != nil { // the faults that follow from stopping are none
			err = nil
			fmt.Println("Stopped.")
		}
	}()
	if err := errors.Join(isFree(webAddress), isFree(serverAddress)); err != nil {
		return err
	}
	fmt.Println("Getting the packages of the web app; the first time this takes minutes ...")
	if err := installWeb("."); err != nil {
		return err
	}
	folder, err := os.MkdirTemp("", "taskpro-up-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	program := filepath.Join(folder, "server.exe") // Windows needs the ending, Linux does not mind
	if _, err := output(".", "go", "build", "-o", program, "./server/cmd/trysignin"); err != nil {
		return err
	}

	fmt.Println("Starting PostgreSQL; the first time Docker loads it ...")
	container := "taskpro-up-" + strings.ToLower(rand.Text()) // so that no other container can be meant
	started := false
	defer func() { // also when the start failed half way
		if _, failed := output(".", "docker", "rm", "--force", "--volumes", container); failed != nil && started {
			fmt.Fprintf(os.Stderr, "The container %s was not removed: %v\n", container, failed)
		}
	}()
	if _, err := output(".", "docker", "run", "--detach", "--rm", "--name", container, "--publish", "127.0.0.1::5432",
		"--tmpfs", "/var/lib/postgresql", "--env", "POSTGRES_PASSWORD=test", postgres); err != nil {
		return fmt.Errorf("PostgreSQL did not start, is Docker running? %w", err)
	}
	started = true
	database, err := output(".", "docker", "port", container, "5432/tcp")
	if err != nil {
		return err
	}
	// While the image prepares itself, PostgreSQL does not answer on the network.
	err = wait(stopped, func() error {
		_, err := output(".", "docker", "exec", container, "pg_isready", "--host", "127.0.0.1")
		return err
	})
	if err != nil {
		return err
	}

	parts, ctx := errgroup.WithContext(stopped)
	parts.Go(func() error {
		return stay(ctx, ".", program, "-listen", serverAddress, "-database", "postgres://postgres:test@"+database+"/postgres?sslmode=disable")
	})
	parts.Go(func() error {
		host, port, _ := net.SplitHostPort(webAddress)
		return stay(ctx, "web", "node", "node_modules/vite/bin/vite.js", "--host", host, "--port", port, "--logLevel", "warn")
	})
	parts.Go(func() error {
		for _, address := range []string{serverAddress, webAddress} {
			if err := wait(ctx, func() error { return answers(address) }); err != nil {
				return err
			}
		}
		fmt.Printf(`
Web app         http://%s   a clickable prototype; its people and tasks are invented
Server          http://%s   signs in the Windows app: cd app, then flutter run -d windows
Sample account  test@example.com, any password

Ctrl+C stops everything.
`, webAddress, serverAddress)
		return nil
	})
	return parts.Wait()
}

// stay runs a part that should not end by itself.
func stay(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s ended: %w", filepath.Base(name), err)
	}
	return fmt.Errorf("%s ended", filepath.Base(name))
}

func wait(ctx context.Context, ready func() error) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		err := ready()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waited for a minute: %w", err)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func answers(address string) error {
	conn, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		return err
	}
	return conn.Close()
}

func isFree(address string) error {
	taken := fmt.Errorf("%s is taken by another program. Stop that program first", address)
	if answers(address) == nil { // Windows lets two programs listen, if one of them listens everywhere
		return taken
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return taken
	}
	return listener.Close()
}
