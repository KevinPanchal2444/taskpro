// Command dev holds the helper commands for work on this repository.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "check":
		return check()
	case len(args) == 2 && args[0] == "message":
		return checkNewCommit(args[1])
	}
	return errors.New("usage: go run ./tools/dev check")
}

// check runs everything the pipeline runs and reports all faults, not only the first.
func check() error {
	var faults []error
	if out, err := output("gofmt", "-l", "."); err != nil {
		faults = append(faults, err)
	} else if out != "" {
		faults = append(faults, fmt.Errorf("not formatted, run gofmt -w:\n%s", out))
	}
	others := make(chan error)
	go func() { others <- checkWeb() }()
	go func() { others <- checkApp() }()
	for _, args := range [][]string{{"vet", "./..."}, {"test", "./..."}} {
		if _, err := output("go", args...); err != nil {
			faults = append(faults, err)
		}
	}
	faults = append(faults, checkHistory(), <-others, <-others)
	return errors.Join(faults...)
}

func checkWeb() error {
	// The files made from the colours are up to date, and every contrast is high enough.
	if _, err := output("node", "design/tokens.mjs", "--check"); err != nil {
		return err
	}
	// Packages may not run programs of their own while they are installed.
	if _, err := output("npm", "--prefix", "web", "ci", "--ignore-scripts", "--no-audit", "--no-fund"); err != nil {
		return err
	}
	var faults []error
	for _, script := range []string{"types", "test", "build"} {
		if _, err := output("npm", "--prefix", "web", "run", script); err != nil {
			faults = append(faults, err)
		}
	}
	return errors.Join(faults...)
}

func checkApp() error {
	var faults []error
	for _, args := range [][]string{
		{"pub", "get", "--enforce-lockfile"},
		{"format", "--output=none", "--set-exit-if-changed", "lib", "test", "integration_test"},
		{"analyze"},
		{"test"},
	} {
		name := "flutter"
		if args[0] == "format" {
			name = "dart"
		}
		cmd := exec.Command(name, args...)
		cmd.Dir = "app"
		if out, err := cmd.CombinedOutput(); err != nil {
			faults = append(faults, fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, out))
		}
	}
	return errors.Join(faults...)
}

func output(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}
