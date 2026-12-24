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
	"server/internal/identity/", // written before the queries have their folder in db
	"server/cmd/trysignin/",     // makes the one invented person
}

var sql = regexp.MustCompile("(?i)[\"`]\\s*(select\\s[^\"`]*\\sfrom|insert\\s+into|update\\s+[\\w.]+(\\s+\\w+)?\\s+set|delete\\s+from|(create|alter|drop)\\s+(table|role|index))\\s")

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
			if !slices.ContainsFunc(mayHoldSQL, func(p string) bool { return strings.HasPrefix(folder+"/", p) }) && sql.Match(text) {
				faults = append(faults, fmt.Errorf("%s/%s: SQL belongs to server/internal/db", folder, name))
			}
		}
	}
	return errors.Join(faults...)
}
