package http

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
)

func TestEveryEndpointHasItsEntry(t *testing.T) {
	s, _ := newServer()
	written := access.All().Endpoints
	for pattern, needs := range s.endpoints {
		if entry, ok := written[pattern]; !ok {
			t.Errorf("access/permissions.json has no entry for the endpoint %q, which needs %q", pattern, needs)
		} else if !slices.Equal(needs, entry) {
			t.Errorf("%s needs %q, but access/permissions.json says %q", pattern, needs, entry)
		}
	}
	for pattern := range written {
		if _, ok := s.endpoints[pattern]; !ok {
			t.Errorf("access/permissions.json names the endpoint %q, which the server does not have", pattern)
		}
	}
}

// An endpoint that does not go through Server.handle would be missing in the comparison above.
func TestOnlyHandleRegistersEndpoints(t *testing.T) {
	registers := regexp.MustCompile(`.*(\bNewServeMux\b|\.Handle(Func)?\b).*`)
	var found []string
	err := fs.WalkDir(os.DirFS("../.."), ".", func(path string, _ fs.DirEntry, err error) error {
		// trysignin is a program of its own for trying things out, and no part of the server.
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasPrefix(path, "cmd/trysignin/") {
			return err
		}
		source, err := os.ReadFile(filepath.Join("../..", path))
		for _, line := range registers.FindAllString(string(source), -1) {
			if strings.Contains(line, ".Handle(ctx, record)") { // a line for the log
				continue
			}
			found = append(found, path+": "+strings.TrimSpace(line))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	const file = "internal/http/server.go: "
	if want := []string{
		file + "s := &Server{Parts: parts, mux: http.NewServeMux(), endpoints: map[string][]access.Permission{},",
		file + `s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { Fail(w, r, Fault{Code: NotFound}) }) // everything else`,
		file + "s.mux.HandleFunc(pattern, handler)",
	}; !slices.Equal(found, want) {
		t.Errorf("endpoints are registered with Server.handle only. Expected these lines and no others:\n%s\nfound:\n%s", strings.Join(want, "\n"), strings.Join(found, "\n"))
	}
}

func TestAnswersOfPermissions(t *testing.T) {
	for err, status := range map[error]int{access.ErrHidden: 404, access.ErrForbidden: 403} {
		s, log := newServer()
		s.mux.HandleFunc("GET /fault", func(w http.ResponseWriter, r *http.Request) { Fail(w, r, fmt.Errorf("wrapped: %w", err)) })
		if a := get(s, "/fault"); a.Code != status || strings.Contains(log.String(), `"level":"ERROR"`) {
			t.Errorf("%v: %d %s", err, a.Code, log)
		}
	}
}
