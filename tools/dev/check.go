package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
		{"go test", afterEachOther(command(".", "go", "test", "./..."))},
	}},
	{"web", installWeb, []check{
		{"web types", command("web", "npm", "run", "types")},
		{"web lint", command("web", "npm", "run", "lint")},
		{"web test", afterEachOther(command("web", "npm", "run", "test"))},
		{"web build", checkWebBuild},
	}},
	{"app", installApp, []check{
		{"dart format", command("app", "dart", "format", "--output=none", "--set-exit-if-changed", "lib", "test", "integration_test")},
		{"dart analyze", command("app", "flutter", "analyze", "--no-pub")},
		{"app test", afterEachOther(command("app", "flutter", "test", "--no-pub"))},
	}},
}

var installApp = command("app", "flutter", "pub", "get", "--enforce-lockfile")

var large sync.Mutex

// afterEachOther is for the tests, which start databases and browsers. All at once they run into their time limits.
func afterEachOther(run func(string) error) func(string) error {
	return func(root string) error {
		large.Lock()
		defer large.Unlock()
		return run(root)
	}
}

// checkParts runs the groups with these names, or all, and reports all faults, not only the first.
func checkParts(names []string) error {
	chosen := slices.Clone(groups)
	if len(names) > 0 {
		chosen = nil
		for _, name := range names {
			i := slices.IndexFunc(groups, func(g group) bool { return g.name == name })
			if i < 0 {
				return fmt.Errorf("there is no part %q. Expected: repository, server, web or app", name)
			}
			chosen = append(chosen, groups[i])
		}
	}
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
	for _, g := range chosen {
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

// Bytes, compressed. Whoever drags cards gets more than whoever changes a password.
const (
	mostScript = 200_000 // for any page with its frame
	forBoard   = 80_000  // in addition
)

// chunk is a script in Vite's list of what it built.
type chunk struct {
	File           string
	Imports        []string
	DynamicImports []string
	IsDynamicEntry bool // loaded only when it is needed
}

// frameOf names what always comes with a page: the frame around it. Whoever adds a page
// without one, or with another one, says so here. The dialogs for signing in again come a second after the first page.
func frameOf(page string) []string {
	switch strings.TrimSuffix(strings.TrimPrefix(page, "src/routes/"), ".tsx") {
	case "SignIn", "SignedIn", "Setup", "ForgotPassword", "Reset", "MailedAddress", "Invitation", "Start", "NewWorkspace":
		return nil
	}
	if strings.HasPrefix(page, "src/features/account/") || page == "src/routes/Account.tsx" {
		return []string{"src/routes/Account.tsx"}
	}
	if strings.HasPrefix(page, "src/features/admin/") || page == "src/routes/Admin.tsx" {
		return []string{"src/routes/Admin.tsx"}
	}
	return []string{"src/routes/Workspace.tsx"}
}

// pageScripts names the scripts of every page: what index.html asks for, and what each lazy page adds to that.
// Any of them can be the first one. Pages are what the start or src/routes loads later. The editor and other things that a
// page itself loads later are not counted.
func pageScripts(chunks map[string]chunk) map[string][]string {
	needed := func(names ...string) []string {
		var all []string
		seen := map[string]bool{}
		for len(names) > 0 {
			name := names[0]
			names = names[1:]
			if !seen[name] {
				seen[name] = true
				all = append(all, name)
				names = append(names, chunks[name].Imports...)
			}
		}
		return all
	}
	scripts := func(names ...string) []string {
		var files []string
		for _, name := range needed(names...) {
			files = append(files, chunks[name].File)
		}
		return files
	}
	const start = "index.html"
	pages := map[string][]string{start: scripts(start)}
	for name, c := range chunks {
		if c.IsDynamicEntry && strings.HasPrefix(name, "src/routes/") {
			pages[name] = scripts(append([]string{start, name}, frameOf(name)...)...)
		}
	}
	for _, name := range append(needed(start), "src/routes/Admin.tsx") { // which chooses among the pages of the administration
		for _, page := range chunks[name].DynamicImports {
			pages[page] = scripts(append([]string{start, page}, frameOf(page)...)...)
		}
	}
	return pages
}

func checkWebBuild(root string) error {
	if _, err := output(filepath.Join(root, "web"), "npm", "run", "build"); err != nil {
		return err
	}
	var chunks map[string]chunk
	if err := readJSON(filepath.Join(root, "web/dist/.vite/manifest.json"), &chunks); err != nil {
		return err
	}
	if chunks["index.html"].File == "" {
		return errors.New("web/dist/.vite/manifest.json names no script for index.html")
	}
	var faults []error
	for page, scripts := range pageScripts(chunks) {
		if slices.Contains(scripts, "") {
			faults = append(faults, fmt.Errorf("a part of the frame of %s has another name now: correct frameOf in tools/dev/check.go", page))
			continue
		}
		most := mostScript
		if page == "src/routes/ProjectBoard.tsx" {
			most += forBoard
		}
		size, err := packedSize(filepath.Join(root, "web/dist"), scripts)
		if err == nil && size > most {
			err = fmt.Errorf("%s needs %d KB of compressed script, %d are allowed", page, size/1000, most/1000)
		}
		faults = append(faults, err)
	}
	return errors.Join(faults...)
}

func packedSize(folder string, files []string) (int, error) {
	var packed bytes.Buffer
	for _, name := range files {
		script, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			return 0, err
		}
		// The level with which server/internal/http/webapp.go packs.
		w, err := gzip.NewWriterLevel(&packed, gzip.BestCompression)
		if err != nil {
			return 0, err
		}
		if _, err := w.Write(script); err != nil {
			return 0, err
		}
		if err := w.Close(); err != nil {
			return 0, err
		}
	}
	return packed.Len(), nil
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
