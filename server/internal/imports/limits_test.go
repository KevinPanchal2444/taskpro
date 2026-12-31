package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/outbound"
)

// quickly fails if something takes far longer than it needs. What is quadratic takes minutes.
func quickly(t *testing.T, what string, most time.Duration, do func()) {
	t.Helper()
	done := make(chan struct{})
	start := time.Now()
	go func() { defer close(done); do() }()
	select {
	case <-done:
		t.Logf("%s: %v", what, time.Since(start))
	case <-time.After(most):
		t.Errorf("%s takes longer than %v", what, most)
	}
}

func TestTablesThatAreTooMuch(t *testing.T) {
	for name, content := range map[string]string{
		"one line of separators":     strings.Repeat(",", 5e6),
		"the second line":            "Title\n" + strings.Repeat(",", 5e6),
		"line breaks within quotes":  "Title\n" + strings.Repeat(",\"\n\"", 1e6),
		"many lines with many cells": "Title\n" + strings.Repeat(strings.Repeat("x,", 1000)+"\n", 2500),
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := readTable([]byte(content), Format{})
		runtime.ReadMemStats(&after)
		if used := (after.TotalAlloc - before.TotalAlloc) / 1e6; !errors.Is(err, errTooManyColumns) || used > 150 {
			t.Errorf("%s: %v with %d MB", name, err, used)
		}
	}
	long := strings.Repeat("word, ", 15_000)
	if got, err := readTable([]byte("Title,Description\nx,\""+long+"\"\n"), Format{}); err != nil || got.rows[0].cells[1] != long {
		t.Error("a long text with many commas is refused:", err)
	}
	quickly(t, "50,000 equal titles", 10*time.Second, func() {
		c, _, err := openCSV([]byte("Title\n"+strings.Repeat("Same\n", MostRows)), Options{}, Mapping{}, here{}, nil)
		if err != nil || len(c.ids) != MostRows || c.ids["= Same #50000"] != MostRows-1 {
			t.Error(err)
		}
	})
}

func TestMarkupThatIsTooMuch(t *testing.T) {
	for _, part := range []string{" *a", " _a *b", "{{", "[", "|[|", "{quote}", "{x}", "??", "??a ", "!a", "*_-+^~", "{code}", "\\", "h1. *", "{a", "http://", "1http://"} {
		quickly(t, part, 5*time.Second, func() {
			(&wiki{mention: func(string) string { return "" }}).markdown(strings.Repeat(part, longestDescription/len(part)))
			(&wiki{mention: func(string) string { return "" }}).markdown("|" + strings.Repeat(part, longestDescription/len(part)))
		})
	}
	w := &wiki{}
	for n := range 1000 {
		w.markdown(fmt.Sprintf("{macro%d}", n))
	}
	if len(w.unknown) > 20 {
		t.Errorf("%d problems of one text", len(w.unknown))
	}
}

func ofPretended(t *testing.T, answer http.HandlerFunc) *jira {
	s := httptest.NewServer(answer)
	t.Cleanup(s.Close)
	return &jira{asker: newAsker(outbound.NewClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}), s.URL, "x", time.Millisecond), met: map[string]foundPerson{}}
}

// A server that somebody has typed the address of can answer whatever it wants.
func TestJiraThatNeverEnds(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	last := 0
	endless := ofPretended(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/comment") {
			_, _ = fmt.Fprint(w, `{"total":1000000000,"comments":[`+strings.Repeat(`{"id":"1","body":"x"},`, 999)+`{"id":"1","body":"x"}]}`)
			return
		}
		var some searched
		for range 1000 {
			last++
			some.Issues = append(some.Issues, jiraIssue{ID: fmt.Sprint(last), Key: fmt.Sprint("OPS-", last)})
		}
		some.Total = last + 1
		_ = json.NewEncoder(w).Encode(some)
	})
	if _, err := endless.issuesOf(ctx, "OPS", nil); !errors.Is(err, Failure("jira_too_much")) || last > MostRows+1000 {
		t.Errorf("%v after %d issues", err, last)
	}
	if i, err := endless.item(ctx, jiraIssue{ID: "1", Key: "OPS-1"}); err != nil {
		t.Error(err)
	} else if len(i.Comments) != 0 {
		t.Error("comments that nobody has asked for")
	}
	i, err := endless.item(ctx, jiraIssue{ID: "1", Key: "OPS-1", Fields: map[string]json.RawMessage{"comment": json.RawMessage(`{"total":1000000000}`)}})
	if err != nil || len(i.Comments) > 5000 || len(i.Problems) != 1 || i.Problems[0].Code != "too_many_comments" {
		t.Errorf("%d comments, %v %v", len(i.Comments), i.Problems, err)
	}

	piece := strings.Repeat("x", 1e6) // once, because what the pretended Jira takes is counted too
	large := ofPretended(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"x":"`)
		for range 300 {
			_, _ = io.WriteString(w, piece)
		}
		_, _ = fmt.Fprint(w, `"}`)
	})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	var out map[string]string
	err = large.ask(ctx, "GET", "/", nil, &out)
	runtime.ReadMemStats(&after)
	if used := (after.TotalAlloc - before.TotalAlloc) / 1e6; !errors.Is(err, Failure("jira_too_much")) || used > 200 {
		t.Errorf("%v with %d MB", err, used)
	}

	var said struct{ A, B string }
	zero := ofPretended(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `{"a":"x\u0000y","b":"C:\\u0000"}`) })
	if err := zero.ask(ctx, "GET", "/", nil, &said); err != nil || said.A != "xy" || said.B != `C:\u0000` {
		t.Errorf("%q %v", said, err)
	}
}

// Whatever Jira sends is counted, not only what stands in the fields.
func TestJiraWithLargeAnswers(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Minute) // the search for races makes it some 20 times slower
	defer stop()
	pages := 0
	keys := ofPretended(t, func(w http.ResponseWriter, _ *http.Request) {
		pages++
		_, _ = fmt.Fprintf(w, `{"total":1000000,"issues":[{"id":"%d","key":"%s"}]}`, pages, strings.Repeat("x", 30e6))
	})
	if _, err := keys.issuesOf(ctx, "OPS", nil); !errors.Is(err, Failure("jira_too_much")) || pages > 20 {
		t.Errorf("%v after %d pages", err, pages)
	}

	// One issue whose comments alone are too much, and one that is too much in any case.
	body := strings.Repeat("x", 40_000)
	large := ofPretended(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/comment") {
			var from, most int
			_, _ = fmt.Sscan(r.FormValue("startAt"), &from)
			_, _ = fmt.Sscan(r.FormValue("maxResults"), &most)
			var all []map[string]string
			for n := from; n < min(from+most, 900); n++ {
				all = append(all, map[string]string{"id": fmt.Sprint(n), "body": body})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"total": 900, "comments": all})
			return
		}
		var asked struct {
			JQL    string
			Fields []string
		}
		_ = json.NewDecoder(r.Body).Decode(&asked)
		var some searched
		for _, id := range []string{"1", "2", "3"} {
			if !strings.Contains(asked.JQL, id) {
				continue
			}
			i := jiraIssue{ID: id, Key: "OPS-" + id, Fields: map[string]json.RawMessage{"summary": json.RawMessage(`"Task"`)}}
			if id == "3" || id == "2" && strings.Contains(strings.Join(asked.Fields, " "), "comment") {
				i.Fields["description"] = json.RawMessage(`"` + strings.Repeat("x", 33e6) + `"`)
			}
			some.Issues = append(some.Issues, i)
		}
		some.Total = len(some.Issues)
		_ = json.NewEncoder(w).Encode(some)
	})
	items, err := large.items(ctx, []string{"1", "2", "3"})
	if err != nil || len(items) != 2 || len(items[1].Comments) != 900 || len(items[1].Problems) != 0 {
		t.Errorf("%d items %v", len(items), err)
	}
}
