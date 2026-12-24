package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const asvsNumbers = `V1.2.1 V1.2.2 V1.2.3 V1.2.4 V1.2.5 V1.3.1 V1.3.2 V1.5.1 V2.1.1 V2.2.1 V2.2.2 V2.3.1 V3.2.1 V3.2.2 V3.3.1 V3.4.1 V3.4.2
	V3.5.1 V3.5.2 V3.5.3 V4.1.1 V4.4.1 V5.2.1 V5.2.2 V5.3.1 V5.3.2 V6.1.1 V6.2.1 V6.2.2 V6.2.3 V6.2.4 V6.2.5 V6.2.6 V6.2.7 V6.2.8 V6.3.1 V6.3.2
	V6.4.1 V6.4.2 V7.2.1 V7.2.2 V7.2.3 V7.2.4 V7.4.1 V7.4.2 V8.1.1 V8.2.1 V8.2.2 V8.3.1 V9.1.1 V9.1.2 V9.1.3 V9.2.1 V10.4.1 V10.4.2 V10.4.3
	V10.4.4 V10.4.5 V11.3.1 V11.3.2 V11.4.1 V12.1.1 V12.2.1 V12.2.2 V13.4.1 V14.2.1 V14.3.1 V15.1.1 V15.2.1 V15.3.1`

var quoted = regexp.MustCompile("`([^`]+)`")

// The list of ASVS has every number once, leaves open only what the owner accepted, and names only what exists.
func TestASVS(t *testing.T) {
	const root = "../.."
	list, err := os.ReadFile(root + "/docs/security/asvs-level-1.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]int{}
	for line := range strings.Lines(string(list)) {
		if !strings.HasPrefix(line, "| V") {
			continue
		}
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if len(cells) != 5 {
			t.Errorf("not five columns: %s", line)
			continue
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		number, answer, places, tests := cells[0], cells[2], cells[3], cells[4]
		rows[number]++
		switch {
		case strings.HasPrefix(answer, "Met by "):
			if !quoted.MatchString(places) || !quoted.MatchString(tests) && !strings.HasPrefix(tests, "None") {
				t.Errorf("%s names no place, or neither a test nor why there is none", number)
			}
		case strings.HasPrefix(answer, "Not applicable because "):
		case strings.HasPrefix(answer, "Open, accepted by the owner") && number == "V6.2.4":
		default:
			t.Errorf("%s has the answer %q", number, answer)
		}
		for _, name := range quoted.FindAllStringSubmatch(places+tests, -1) {
			if at, test, ok := strings.Cut(name[1], ": "); !ok {
				if _, err := os.Stat(filepath.Join(root, name[1])); err != nil {
					t.Errorf("%s: %v", number, err)
				}
			} else if !hasTest(t, filepath.Join(root, at), test) {
				t.Errorf("%s: there is no test %q in %s", number, test, at)
			}
		}
	}
	for _, number := range strings.Fields(asvsNumbers) {
		if rows[number] != 1 {
			t.Errorf("%s stands there %d times", number, rows[number])
		}
		delete(rows, number)
	}
	for number := range rows {
		t.Errorf("%s is no number of level 1", number)
	}
}

// hasTest looks for a function in the tests of a folder, or for a title in a file of the web app.
func hasTest(t *testing.T, at, name string) bool {
	files := []string{at}
	if !strings.HasSuffix(at, ".ts") && !strings.HasSuffix(at, ".tsx") {
		files, _ = filepath.Glob(at + "/*_test.go")
		name = "\nfunc " + name + "(t *testing.T) {"
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Error(err)
		}
		if strings.Contains(string(content), name) {
			return true
		}
	}
	return false
}
