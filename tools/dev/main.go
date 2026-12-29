// Command dev holds the helper commands for work on this repository.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const usage = `usage: go run ./tools/dev <command>

  up      start the example and show where it runs
  check   run every check that needs no network, or only those of some parts: check repository server web app
  gen     make schema.sql, the Go code of the queries, the guide's page about permissions, api/openapi.json and the types
          of the web app again
  holes   look for known holes and forbidden licences, needs a network
  images  look for known holes in the systems inside our image and that of PostgreSQL, needs Docker and a network
  prove   break each check on purpose, in a copy, and see that it refuses`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	commands := map[string]func() error{"up": up, "holes": holes, "images": images, "prove": prove, "gen": generate}
	switch {
	case len(args) > 0 && args[0] == "check":
		return checkParts(args[1:])
	case len(args) == 1 && commands[args[0]] != nil:
		return commands[args[0]]()
	case len(args) == 2 && args[0] == "message": // called by .githooks/commit-msg
		return checkNewCommit(args[1])
	}
	return errors.New(usage)
}

// generate makes the committed files that come from others: the guide's page about permissions from permissions.json,
// schema.sql from the migrations, Go code from schema.sql and the queries, api/openapi.json from the endpoints, and from
// that the types of the web app. Tests compare them.
func generate() error {
	if _, err := output(".", "go", "test", "./server/internal/access", "-count=1", "-run", "^TestGuide$", "-update"); err != nil {
		return err
	}
	if _, err := output(".", "go", "test", "./server/internal/db", "-count=1", "-run", "^TestSchema$", "-update"); err != nil {
		return err
	}
	if _, err := output(".", "go", "-C", "tools/sqlc", "tool", "sqlc", "generate", "-f", "../../server/sqlc.yaml"); err != nil {
		return err
	}
	if _, err := output(".", "go", "test", "./server/internal/http", "-count=1", "-run", "^TestDescription$", "-update"); err != nil {
		return err
	}
	_, err := output(".", "node", "web/src/api/makeTypes.ts")
	return err
}

// output runs a program in dir and returns its answer. A fault contains the answer and what else the program said.
func output(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var out, rest strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &rest
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w\n%s%s", name, strings.Join(args, " "), err, &rest, &out)
	}
	return strings.TrimSpace(out.String()), nil
}

// command is a check that a program makes, in a folder of the repository.
func command(folder, name string, args ...string) func(string) error {
	return func(root string) error {
		_, err := output(filepath.Join(root, folder), name, args...)
		return err
	}
}
