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
	for _, args := range [][]string{{"vet", "./..."}, {"test", "./..."}} {
		if _, err := output("go", args...); err != nil {
			faults = append(faults, err)
		}
	}
	faults = append(faults, checkHistory())
	return errors.Join(faults...)
}

func output(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}
