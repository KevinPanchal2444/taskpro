package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const module = "github.com/KevinPanchal2444/taskpro/"

// The parts of the server from the bottom to the top. Each uses only what stands before it. Every folder that is not
// named is a feature; features may use each other, because Go itself refuses circles.
var layers = []string{"access", "crypto", "db", "feed", "feature", "jobs", "http", "app"}

var mayHoldSQL = []string{
	"server/internal/db/", "server/internal/feed/", "relay/", "tools/",
	"server/internal/identity/apps.go", // written before the queries have their folder in db
	"server/cmd/trysignin/",            // makes the one invented person
}

var sql = regexp.MustCompile("(?i)[\"`]\\s*(select\\s[^\"`]*\\sfrom|insert\\s+into|update\\s+[\\w.]+(\\s+\\w+)?\\s+set|delete\\s+from|(create|alter|drop)\\s+(table|role|index))\\s")

// A job is queued only by Tx.Queue of the package db, inside the transaction of the change. Everything else of River
// that queues, or that leads to a client or a connection, is refused.
var besideTheQueue = regexp.MustCompile(`"github\.com/riverqueue/river|\bClientFromContext|\bNewClient\b|\.Driver\(|\.Worker\(|\.Insert(Many|ManyFast)?(Tx)?\b`)

// mayQueue tells whether River may appear like this in a package.
func mayQueue(folder, found string) bool {
	switch folder {
	case "server/internal/db":
		return found == `"github.com/riverqueue/river` || found == "NewClient" || found == ".InsertTx"
	case "server/internal/jobs":
		return found == `"github.com/riverqueue/river` || found == ".Worker("
	}
	return found == "NewClient" // of something else, because River itself cannot be imported
}

// mayUse tells whether the first package may use the second. Both are folders of the repository.
func mayUse(from, to string) bool {
	if strings.Split(from, "/")[0] != strings.Split(to, "/")[0] || strings.HasSuffix(to, "test") {
		return false // server and relay share no code, and only tests use the helpers for tests
	}
	place := func(folder string) int {
		part, inside := strings.CutPrefix(folder, "server/internal/")
		if !inside {
			return len(layers) // a program uses everything
		}
		if i := slices.Index(layers, strings.Split(part, "/")[0]); i >= 0 {
			return i
		}
		return slices.Index(layers, "feature")
	}
	return place(from) >= place(to)
}

func checkImports(root string) error {
	out, err := output(root, "go", "list", "-e", "-f", "{{.ImportPath}}|{{.Dir}}|{{join .Imports \" \"}}|{{join .GoFiles \" \"}}", "./...")
	if err != nil {
		return err
	}
	var faults []error
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "|")
		folder := strings.TrimPrefix(f[0], module)
		for _, used := range strings.Fields(f[2]) {
			if used, own := strings.CutPrefix(used, module); own && !mayUse(folder, used) {
				faults = append(faults, fmt.Errorf("%s may not use %s", folder, used))
			}
		}
		for _, name := range strings.Fields(f[3]) {
			text, err := os.ReadFile(filepath.Join(f[1], name))
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(mayHoldSQL, func(p string) bool { return strings.HasPrefix(folder+"/"+name, p) }) && sql.Match(text) {
				faults = append(faults, fmt.Errorf("%s/%s: SQL belongs to server/internal/db", folder, name))
			}
			if !strings.HasPrefix(folder, "server/") {
				continue
			}
			for _, found := range besideTheQueue.FindAllString(string(text), -1) {
				if !mayQueue(folder, found) {
					faults = append(faults, fmt.Errorf("%s/%s: %s goes past Tx.Queue of server/internal/db, which queues a job with the change that causes it", folder, name, found))
				}
			}
		}
	}
	return errors.Join(faults...)
}
