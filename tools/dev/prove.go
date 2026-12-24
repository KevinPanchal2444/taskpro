package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// A breakage is a fault made on purpose. The check must refuse it and say every text in wants, so that a check
// which fails for another reason does not count.
type breakage struct {
	check string
	what  string
	do    func(copy string) error
	wants []string
}

var breakages = []breakage{
	{"authors", "another author", commit("Somebody <somebody@example.com>", "x"), []string{"author is Somebody"}},
	{"authors", "a credit line", commit(owner, "x\n\nCo-"+"Authored-By: Somebody <somebody@example.com>"), []string{"message must not contain"}},
	{"secrets", "a secret that was removed again", secret, []string{"RuleID:", "github-pat"}},
	{"workflows", "an unknown word in a workflow", replace(".github/workflows/check.yaml", "runs-on:", "runs-at:"), []string{"runs-at"}},
	{"colours", "a contrast that is too low", replace("design/tokens.json", `"#0f2226"`, `"#c0c0c0"`), []string{"light: ink on sheet reaches"}},
	{"colours", "a made file changed by hand", replace("web/src/styles/tokens.css", "--ink:", "--ink: red; --was:"), []string{"tokens.css is out of date"}},

	{"go format", "a badly formatted file", write("server/internal/access/broken.go", "package  access\n"), []string{"broken.go"}},
	{"go vet", "a wrong format text", write("server/internal/access/broken.go",
		"package access\n\nimport \"fmt\"\n\nvar _ = fmt.Sprintf(\"%d\", \"x\")\n"), []string{"broken.go", "wrong type"}},
	{"staticcheck", "a sleep of one billionth of a second", write("server/internal/access/broken.go",
		"package access\n\nimport \"time\"\n\nfunc Broken() { time.Sleep(1) }\n"), []string{"broken.go", "SA1004"}},
	{"gosec", "a weak random number", write("server/internal/access/broken.go",
		"package access\n\nimport \"math/rand\"\n\nfunc Broken() int { return rand.Int() }\n"), []string{"broken.go", "G404"}},
	{"imports", "a lower part that uses a higher one, and SQL outside the database", write("server/internal/access/broken.go",
		"package access\n\nimport _ \""+module+"server/internal/identity\"\n\nconst broken = \"delete from tasks where true\"\n"),
		[]string{"server/internal/access may not use server/internal/identity", "broken.go: SQL"}},
	{"imports", "a job that is queued without the change", write("server/internal/jobs/broken.go",
		"package jobs\n\nimport (\n\t\"context\"\n\n\t\"github.com/jackc/pgx/v5\"\n\t\"github.com/riverqueue/river\"\n)\n\n"+
			"func broken(ctx context.Context) { _, _ = river.ClientFromContext[pgx.Tx](ctx).Insert(ctx, nil, nil) }\n"),
		[]string{"broken.go: ClientFromContext", "broken.go: .Insert"}},
	{"go test", "a failing Go test", write("server/internal/access/broken_test.go",
		"package access\n\nimport \"testing\"\n\nfunc TestBroken(t *testing.T) { t.Fatal(\"on purpose\") }\n"), []string{"TestBroken"}},

	{"web types", "a wrong type", write("web/src/broken.ts", "export const broken: number = 'x'\n"), []string{"broken.ts", "TS2322"}},
	{"web lint", "faults of every kind that the linter knows", write("web/src/ui/broken.tsx", `import { useState } from 'react'
import { PageHead } from '../features/navigation/PageHead'

export function Broken({ value }: { value: any }) {
  try {
    if (value) useState(PageHead)
  } catch {}
  return <img src="x" />
}
`), []string{"no-explicit-any", "no-empty", "rules-of-hooks", "alt-text", "no-restricted-imports"}},
	{"web lint", "a text written by hand", write("web/src/ui/broken.tsx", "export const Broken = () => <p>Hello</p>\n"),
		[]string{"broken.tsx", "src/i18n/en.json"}},
	{"web lint", "a colour written by hand", write("web/src/styles/broken.css", ".broken { color: #fff; }\n"),
		[]string{"broken.css", "colours/by-hand"}},
	{"web lint", "classes that do not exist, and one with a colour of its own", write("web/src/ui/broken.tsx",
		"export const Broken = () => <p className=\"bg-blue-500 rounded-contrl bg-[#fff]\" />\n"),
		[]string{`no class "bg-blue-500"`, `no class "rounded-contrl"`, "bg-[#fff]: Colours come from"}},
	{"web lint", "a feature that reaches into another one", write("web/src/features/board/broken.ts",
		"import { today } from '../tasks/dates'\n\nexport const broken = today()\n"), []string{"broken.ts", "no-restricted-imports"}},
	{"web test", "a failing web test", write("web/src/broken.test.ts",
		"import { expect, test } from 'vitest'\n\ntest('broken', () => expect(1).toBe(2))\n"), []string{"broken.test.ts"}},
	{"web build", "a missing file", replace("web/src/main.tsx", "'./styles/base.css'", "'./styles/missing.css'"), []string{"missing.css"}},
	{"web build", "too much script", replace("web/src/main.tsx", "'./styles/base.css'\n",
		"'./styles/base.css'\nconsole.log('"+noise(400_000)+"')\n"), []string{"of compressed script, 200 are allowed"}},

	{"dart format", "a badly formatted file", write("app/lib/broken.dart", "const  broken = 1;\n"), []string{"broken.dart"}},
	{"dart analyze", "a wrong type", write("app/lib/broken.dart", "const int broken = 'x';\n"), []string{"broken.dart", "invalid_assignment"}},
	{"app test", "a failing Dart test", write("app/test/broken_test.dart",
		"import 'package:flutter_test/flutter_test.dart';\n\nvoid main() => test('broken', () => expect(1, 2));\n"), []string{"broken_test.dart"}},
}

// noise is text that cannot be made much smaller.
func noise(length int) string {
	var text strings.Builder
	for text.Len() < length {
		text.WriteString(rand.Text())
	}
	return text.String()
}

// prove shows that every check bites. Each group of checks gets a copy of its own; the copies are worked on side by side.
func prove() error {
	// With this set, git would work on the real repository instead of the copies, and throw away what is not committed.
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" {
		return errors.New("unset GIT_DIR and GIT_WORK_TREE first")
	}
	stopped, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	folder, err := os.MkdirTemp("", "taskpro-prove-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)

	var mu sync.Mutex
	var faults []error
	report := func(check, what string, start time.Time, err error) {
		mu.Lock()
		defer mu.Unlock()
		state := "refused"
		if err != nil {
			state = "FAULT"
			faults = append(faults, fmt.Errorf("\n%s, %s: %w", check, what, err))
		}
		fmt.Printf("%-8s %-13s %-66s %5.1f s\n", state, check, what, time.Since(start).Seconds())
	}
	var all sync.WaitGroup
	for _, g := range groups {
		all.Go(func() {
			start, root := time.Now(), filepath.Join(folder, g.name)
			err := copyRepository(root)
			if err == nil && g.prepare != nil {
				err = g.prepare(root)
			}
			if err != nil {
				report(g.name, "making the copy", start, err)
				return
			}
			for _, c := range g.checks {
				proved := false
				for _, b := range breakages {
					if b.check == c.name && stopped.Err() == nil {
						start, proved = time.Now(), true
						report(b.check, b.what, start, tryBreakage(root, c, b))
					}
				}
				if !proved && stopped.Err() == nil {
					report(c.name, "", time.Now(), errors.New("nothing was tried"))
				}
			}
		})
	}
	all.Wait()
	return errors.Join(faults...)
}

func tryBreakage(root string, c check, b breakage) error {
	before, err := output(root, "git", "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if err := b.do(root); err != nil {
		return err
	}
	refusal := c.run(root)
	if _, err := output(root, "git", "reset", "--quiet", "--hard", before); err != nil {
		return err
	}
	if _, err := output(root, "git", "clean", "--quiet", "--force", "-d"); err != nil {
		return err
	}
	if refusal == nil {
		return errors.New("was NOT refused")
	}
	for _, want := range b.wants {
		if !strings.Contains(refusal.Error(), want) {
			return fmt.Errorf("was refused without %q: %w", want, refusal)
		}
	}
	return nil
}

// copyRepository copies the history and the files as they are now, also those that are not committed.
func copyRepository(to string) error {
	if _, err := output(".", "git", "clone", "--quiet", "--no-checkout", ".", to); err != nil {
		return err
	}
	files, err := output(".", "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	for _, name := range strings.Split(strings.Trim(files, "\x00"), "\x00") {
		text, err := os.ReadFile(name)
		if errors.Is(err, os.ErrNotExist) {
			continue // deleted, but not committed yet
		}
		if err != nil {
			return err
		}
		if err := write(name, string(text))(to); err != nil {
			return err
		}
	}
	return commit(owner, "The files as they are now")(to)
}

func write(name, text string) func(string) error {
	return func(root string) error {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			return err
		}
		return os.WriteFile(file, []byte(text), 0o600)
	}
}

func replace(name, old, new string) func(string) error {
	return func(root string) error {
		text, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return err
		}
		if !strings.Contains(string(text), old) {
			return fmt.Errorf("%s has no %s any more, change this breakage", name, old)
		}
		return write(name, strings.Replace(string(text), old, new, 1))(root)
	}
}

// commit saves everything in a copy. The names are given for this one command, so no settings are changed.
func commit(author, message string) func(string) error {
	return func(root string) error {
		if _, err := output(root, "git", "add", "--all"); err != nil {
			return err
		}
		name, address, _ := strings.Cut(strings.TrimSuffix(owner, ">"), " <")
		_, err := output(root, "git", "-c", "user.name="+name, "-c", "user.email="+address, "-c", "commit.gpgsign=false", "-c", "core.hooksPath=.git/hooks",
			"commit", "--quiet", "--allow-empty", "--author", author, "--message", message)
		return err
	}
}

// secret makes a key that nobody has, commits it and removes it again: the history still holds it.
func secret(root string) error {
	key := "gh" + "p_" + (rand.Text() + rand.Text())[:36]
	return errors.Join(
		write("key.txt", key+"\n")(root), commit(owner, "x")(root),
		os.Remove(filepath.Join(root, "key.txt")), commit(owner, "y")(root))
}
