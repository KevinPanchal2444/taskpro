package http

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
)

var promise = flag.Bool("promise", false, "promise what the API is now; only together with a release")

const promised = "../../../api/promised.txt"

// Scripts of other people use the API. What a release has promised stays as it is, and only more may come. A line that is
// gone from the list of today would break a script, and so would something that must be sent from now on.
func TestPromise(t *testing.T) {
	s, _ := newServer()
	source, err := json.Marshal(s.api.OpenAPI())
	if err != nil {
		t.Fatal(err)
	}
	now := promises(t, source)
	if *promise {
		text := "# What scripts can rely on. TestPromise compares it. Written with every release: go test ./server/internal/http -run TestPromise -promise\n" + strings.Join(now, "\n") + "\n"
		if err := os.WriteFile(promised, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file, err := os.ReadFile(promised)
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(strings.TrimSpace(string(file)), "\n")
	for _, fault := range broken(strings.Split(list, "\n"), now) {
		t.Error(fault)
	}
}

func TestBrokenPromises(t *testing.T) {
	was := []string{"GET /a", "GET /a answers name: string", "POST /b", "POST /b takes title: string", "POST /b takes kind: x"}
	for _, c := range []struct {
		change string
		now    []string
		want   int
	}{
		{"nothing", was, 0},
		{"more of everything", append([]string{"GET /c", "GET /c demands x", "GET /a answers size: integer", "POST /b takes kind: y"}, was...), 0},
		{"a field is gone", was[2:], 2},
		{"a field has another type", append([]string{"GET /a answers name: integer"}, slices.Delete(slices.Clone(was), 1, 2)...), 1},
		{"something must be sent from now on", append([]string{"POST /b demands title"}, was...), 1},
		{"a value is no longer taken", was[:4], 1},
		{"something need not be sent any more", []string{"GET /a"}, 0},
	} {
		before := was
		if c.want == 0 && len(c.now) == 1 {
			before = []string{"GET /a", "GET /a demands x"}
		}
		if got := broken(before, c.now); len(got) != c.want {
			t.Errorf("%s: %q, want %d", c.change, got, c.want)
		}
	}
}

func broken(was, now []string) (faults []string) {
	for _, line := range was {
		if !slices.Contains(now, line) && !strings.Contains(line, " demands ") { // what need not be sent any more breaks nothing
			faults = append(faults, "this was promised and is gone: "+line)
		}
	}
	for _, line := range now {
		endpoint, _, demands := strings.Cut(line, " demands ")
		if demands && slices.Contains(was, endpoint) && !slices.Contains(was, line) {
			faults = append(faults, "scripts do not send this yet: "+line)
		}
	}
	return faults
}

// promises writes down everything that a script can rely on, one thing in each line.
func promises(t *testing.T, source []byte) (lines []string) {
	var api struct {
		Paths      map[string]map[string]operation
		Components struct{ Schemas map[string]*schema }
	}
	if err := json.Unmarshal(source, &api); err != nil {
		t.Fatal(err)
	}
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	var walk func(begin, name string, s *schema, sent bool, above []string)
	walk = func(begin, name string, s *schema, sent bool, above []string) {
		if ref := strings.TrimPrefix(s.Ref, "#/components/schemas/"); ref != "" {
			if slices.Contains(above, ref) {
				return
			}
			s, above = api.Components.Schemas[ref], append(slices.Clone(above), ref)
		}
		verb := map[bool]string{true: "takes", false: "answers"}[sent]
		kind := strings.Trim(fmt.Sprint(s.Type), "[]")
		if kind == "<nil>" {
			kind = "anything"
		}
		if name != "" {
			add("%s %s %s: %s", begin, verb, name, strings.TrimSpace(kind+" "+s.Format))
		}
		if sent { // in an answer, a new value may come
			for _, value := range s.Enum {
				add("%s takes %s: %q", begin, name, value)
			}
		}
		for i := range s.AnyOf {
			walk(begin, name, &s.AnyOf[i], sent, above)
		}
		if s.Items != nil {
			walk(begin, name+"[]", s.Items, sent, above)
		}
		for _, field := range slices.Sorted(maps.Keys(s.Properties)) {
			inner := strings.TrimPrefix(name+"."+field, ".")
			if sent && slices.Contains(s.Required, field) {
				add("%s demands %s", begin, inner)
			}
			walk(begin, inner, s.Properties[field], sent, above)
		}
	}
	for path, all := range api.Paths {
		for method, op := range all {
			pattern := strings.ToUpper(method) + " " + path
			scope := access.All().ScopeOfToken(pattern)
			if scope == "" {
				continue
			}
			begin := strings.ToUpper(method) + " " + strings.TrimPrefix(path, "/api/v1/workspaces/{workspace_id}")
			begin = strings.TrimSpace(begin)
			add("%s", begin)
			for _, enough := range []string{"read", "write", "manage"} {
				if access.All().TokenMay(enough, pattern) {
					add("%s is open to the scope %s", begin, enough)
				}
			}
			for _, p := range op.Parameters {
				walk(begin, p.In+" "+p.Name, &p.Schema, true, nil)
				if p.Required {
					add("%s demands %s %s", begin, p.In, p.Name)
				}
			}
			for _, c := range op.RequestBody.Content {
				walk(begin, "", &c.Schema, true, nil)
			}
			for status, answer := range op.Responses {
				for _, c := range answer.Content {
					if strings.HasPrefix(status, "2") {
						walk(begin, "", &c.Schema, false, nil)
					}
				}
			}
		}
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}
