package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var allowed = []string{"MIT", "BSD-2-Clause", "BSD-3-Clause", "BSD", "ISC", "Apache-2.0", "MPL-2.0"}

// Every other licence is decided for one package, with the reason.
var exceptions = map[string]string{
	"@csstools/color-helpers MIT-0":                  "MIT without the duty to name the author; only in tests",
	"@csstools/css-syntax-patches-for-csstree MIT-0": "MIT without the duty to name the author; only in tests",
	"@fontsource-variable/tiktok-sans OFL-1.1":       "the typeface; may go along with a program, its licence lies beside it in design/fonts",
	"@isaacs/nonrecursive-glob-match BlueOak-1.0.0":  "as free as MIT, asks only to pass on its text; only in the linter",
	"argparse PSF-2.0":                               "the free licence of Python, no duties for our code; only in tests",
	"caniuse-lite CC-BY-4.0":                         "a list of browsers that asks only to name its authors; only in the linter",
	"commonmark-spec CC-BY-SA-4.0":                   "the examples of the Markdown standard, unchanged; only in tests, never given to anybody",
	"github.com/therootcompany/xz CC0-1.0":           "given to everybody without conditions; only in the search for secrets",
	"graceful-fs BlueOak-1.0.0":                      "as free as MIT, asks only to pass on its text; only while the styles are built",
	"isbot Unlicense":                                "given to everybody without conditions",
	"language-subtag-registry CC0-1.0":               "given to everybody without conditions; only in the linter",
	"lru-cache BlueOak-1.0.0":                        "as free as MIT, asks only to pass on its text; only in tests",
	"mdn-data CC0-1.0":                               "given to everybody without conditions; only in tests",
	"minimatch BlueOak-1.0.0":                        "as free as MIT, asks only to pass on its text; only in the linter",
	"tslib 0BSD":                                     "ISC without the duty to name the author",
}

// licenceFault judges a licence as package-lock.json writes it, for example "(MIT OR CC0-1.0)".
func licenceFault(name, licence string) error {
	ok := slices.ContainsFunc(strings.Split(strings.Trim(licence, "()"), " OR "), func(choice string) bool {
		return !slices.ContainsFunc(strings.Split(choice, " AND "), func(l string) bool { return !slices.Contains(allowed, l) })
	})
	if ok || exceptions[name+" "+licence] != "" {
		return nil
	}
	return fmt.Errorf("%s has the licence %q, which nobody has decided on", name, licence)
}

var licenceTexts = []struct {
	name string
	text *regexp.Regexp
}{
	{"MPL-2.0", regexp.MustCompile(`(?i)Mozilla Public License,? (version|v\.) 2\.0`)},
	{"GPL", regexp.MustCompile(`GNU (LESSER |AFFERO )?GENERAL PUBLIC LICENSE`)},
	{"Apache-2.0", regexp.MustCompile(`Apache License,? Version 2\.0`)},
	{"MIT", regexp.MustCompile(`Permission is hereby granted, free of charge`)},
	{"ISC", regexp.MustCompile(`Permission to use, copy, modify, and(/or)? distribute this software`)},
	{"CC0-1.0", regexp.MustCompile(`Creative Commons CC0 1\.0 Universal`)},
	{"BSD", regexp.MustCompile(`Redistribution and use in source and binary forms`)},
}

// licenceIn finds the licence by its wording, because Go and Dart packages do not name it anywhere else.
func licenceIn(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	for _, l := range licenceTexts {
		if l.text.MatchString(text) {
			return l.name
		}
	}
	return "unknown"
}

func checkLicences(root string) error {
	if err := installApp(root); err != nil { // tells where the Dart packages are
		return err
	}
	var dart struct {
		Packages []struct{ Name, RootURI string }
	}
	var npm struct {
		Packages map[string]struct{ License string }
	}
	if err := errors.Join(readJSON(filepath.Join(root, "app/.dart_tool/package_config.json"), &dart),
		readJSON(filepath.Join(root, "web/package-lock.json"), &npm)); err != nil {
		return err
	}
	folders := map[string]string{} // of the packages that say their licence only in a file
	for _, p := range dart.Packages {
		// Packages with another address are this app itself or parts of Flutter.
		if address, err := url.Parse(p.RootURI); err == nil && strings.Contains(address.Path, "/hosted/") {
			folders[p.Name] = address.Path
			if runtime.GOOS == "windows" {
				folders[p.Name] = address.Path[1:] // file:///C:/...
			}
		}
	}
	for folder, packages := range map[string]string{".": "./...", "tools/checks": "tool", "tools/sqlc": "tool"} {
		out, err := output(filepath.Join(root, folder), "go", "list", "-deps", "-test", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}|{{.Dir}}{{end}}{{end}}", packages)
		if err != nil {
			return err
		}
		for _, line := range strings.Fields(out) {
			name, folder, _ := strings.Cut(line, "|")
			folders[name] = folder
		}
	}

	var faults []error
	for name, folder := range folders {
		licence, err := licenceOf(folder)
		faults = append(faults, err, licenceFault(name, licence))
	}
	for folder, p := range npm.Packages {
		if i := strings.LastIndex(folder, "node_modules/"); i >= 0 {
			faults = append(faults, licenceFault(folder[i+len("node_modules/"):], p.License))
		}
	}
	return errors.Join(faults...)
}

func licenceOf(folder string) (string, error) {
	files, err := os.ReadDir(folder)
	for _, file := range files {
		if name := strings.ToUpper(file.Name()); !file.IsDir() && (strings.HasPrefix(name, "LICEN") || strings.HasPrefix(name, "COPYING")) {
			text, err := os.ReadFile(filepath.Join(folder, file.Name()))
			return licenceIn(string(text)), err
		}
	}
	return "none", err
}

func readJSON(file string, into any) error {
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return json.Unmarshal(text, into)
}
