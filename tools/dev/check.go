package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// A check looks at the repository in root, which is a broken copy when "prove" calls it.
type check struct {
	name string
	run  func(root string) error
}

type group struct {
	name    string
	prepare func(root string) error // what the checks need first
	checks  []check
}

var groups = []group{
	{"repository", nil, []check{
		{"authors", checkHistory},
		{"secrets", goTool("gitleaks", "git", "--log-opts=HEAD", "--no-banner", "--no-color", "--redact", "--verbose")},
		{"workflows", goTool("actionlint")},
		// The files made from the colours are up to date, and every contrast is high enough.
		{"colours", command("design", "node", "tokens.mjs", "--check")},
	}},
	{"server", nil, []check{
		{"go format", checkGoFormat},
		{"go vet", command(".", "go", "vet", "./...")},
		{"staticcheck", goTool("staticcheck", "./...")},
		{"gosec", checkGosec},
		{"imports", checkImports},
		{"go test", command(".", "go", "test", "./...")},
	}},
	{"web", installWeb, []check{
		{"web types", command("web", "npm", "run", "types")},
		{"web lint", command("web", "npm", "run", "lint")},
		{"web test", command("web", "npm", "run", "test")},
		{"web build", checkWebBuild},
	}},
	{"app", installApp, []check{
		{"dart format", command("app", "dart", "format", "--output=none", "--set-exit-if-changed", "lib", "test", "integration_test")},
		{"dart analyze", command("app", "flutter", "analyze", "--no-pub")},
		{"app test", command("app", "flutter", "test", "--no-pub")},
	}},
}

var installApp = command("app", "flutter", "pub", "get", "--enforce-lockfile")

// checkAll reports all faults, not only the first.
func checkAll() error {
	var mu sync.Mutex
	var faults []error
	try := func(name string, run func(string) error) bool {
		start := time.Now()
		err := run(".")
		mu.Lock()
		defer mu.Unlock()
		state := "ok"
		if err != nil {
			state = "FAULT"
			faults = append(faults, fmt.Errorf("\n%s: %w", name, err))
		}
		fmt.Printf("%-6s %-16s %5.1f s\n", state, name, time.Since(start).Seconds())
		return err == nil
	}
	var all sync.WaitGroup
	for _, g := range groups {
		all.Go(func() {
			if g.prepare != nil && !try(g.name+" packages", g.prepare) {
				return
			}
			for _, c := range g.checks {
				all.Go(func() { try(c.name, c.run) })
			}
		})
	}
	all.Wait()
	return errors.Join(faults...)
}

// goTool runs a program whose version is fixed in tools/checks/go.mod. Go builds it when it is needed.
func goTool(name string, args ...string) func(string) error {
	return func(root string) error {
		program, err := output(filepath.Join(root, "tools/checks"), "go", "tool", "-n", name)
		if err != nil {
			return err
		}
		_, err = output(root, program, args...)
		return err
	}
}

// checkGosec leaves out tests, because their data is invented and nobody from outside reaches them.
func checkGosec(root string) error {
	out, err := output(root, "go", "list", "./...")
	if err != nil {
		return err
	}
	product, helpers := []string{"-test=false"}, []string{
		"-test=false",
		// G204, G304 and G703 are programs and files whose names come from a variable. Here the names come from this
		// repository or from the person at the keyboard, who may do all this anyway.
		"-exclude=G204,G304,G703",
	}
	for _, name := range strings.Fields(out) {
		if strings.HasPrefix(name, module+"tools/") || strings.HasSuffix(name, "test") {
			helpers = append(helpers, name)
		} else {
			product = append(product, name)
		}
	}
	return errors.Join(goTool("gosec", product...)(root), goTool("gosec", helpers...)(root))
}

func checkGoFormat(root string) error {
	// Folders by name, because packages for the web contain Go files as well.
	folders, err := output(root, "go", "list", "-e", "-f", "{{.Dir}}", "./...")
	if err != nil {
		return err
	}
	out, err := output(root, "gofmt", append([]string{"-l"}, strings.Split(folders, "\n")...)...)
	if err == nil && out != "" {
		err = fmt.Errorf("not formatted, run gofmt -w:\n%s", out)
	}
	return err
}

// installWeb does nothing if the packages are newer than their list, because installing takes longer than all the rest.
func installWeb(root string) error {
	if !isOlder(filepath.Join(root, "web/node_modules/.package-lock.json"), filepath.Join(root, "web/package-lock.json")) {
		return nil
	}
	// Packages may not run programs of their own while they are installed.
	_, err := output(root, "npm", "--prefix", "web", "ci", "--ignore-scripts", "--prefer-offline", "--no-audit", "--no-fund")
	if err != nil && runtime.GOOS == "windows" && (strings.Contains(err.Error(), "EPERM") || strings.Contains(err.Error(), "EBUSY")) {
		return errors.New("web/node_modules is in use: stop the development server of the web app and try again")
	}
	return err
}

const mostScript = 200_000 // bytes for the first page, compressed

var scriptName = regexp.MustCompile(`/assets/[^"]+\.js`)

// checkWebBuild builds the web app and weighs the scripts that index.html asks for.
// shortcut: scripts that a page loads later by itself are not weighed, to be added when the pages are split.
func checkWebBuild(root string) error {
	if _, err := output(filepath.Join(root, "web"), "npm", "run", "build"); err != nil {
		return err
	}
	page, err := os.ReadFile(filepath.Join(root, "web/dist/index.html"))
	if err != nil {
		return err
	}
	names := scriptName.FindAllString(string(page), -1)
	if len(names) == 0 {
		return errors.New("web/dist/index.html asks for no script")
	}
	var packed bytes.Buffer
	for _, name := range names {
		script, err := os.ReadFile(filepath.Join(root, "web/dist", name))
		if err != nil {
			return err
		}
		w := gzip.NewWriter(&packed)
		if _, err := w.Write(script); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
	}
	if packed.Len() > mostScript {
		return fmt.Errorf("the first page needs %d KB of compressed script, %d are allowed", packed.Len()/1000, mostScript/1000)
	}
	return nil
}

// isOlder also says yes when the first file is missing. npm writes its list last, so half an installation counts as none.
func isOlder(made, source string) bool {
	m, err := os.Stat(made)
	if err != nil {
		return true
	}
	s, err := os.Stat(source)
	return err == nil && m.ModTime().Before(s.ModTime())
}
