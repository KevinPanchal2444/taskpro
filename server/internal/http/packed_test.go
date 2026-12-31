package http

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
)

type longText struct {
	Body struct {
		Text string `json:"text"`
	}
}

// Large answers travel packed, but only to our own pages and to programs. If another website could open an address with
// words of its own and see the size of the packed answer, it could guess what stands beside them.
func TestLargeAnswersArePacked(t *testing.T) {
	s, _ := checked(func() {})
	// It reads, because the server refuses changes from other websites anyway.
	account(s, "GET", "/api/v1/auth/long/{times}", access.Public, func(_ context.Context, in *struct {
		Times int `path:"times"`
	}) (*longText, error) {
		var out longText
		out.Body.Text = strings.Repeat("Check the valves. ", in.Times)
		return &out, nil
	})
	ask := func(times, encoding, site string) (*http.Response, []byte) {
		r := httptest.NewRequest("GET", "/api/v1/auth/long/"+times, nil)
		r.Header.Set("Accept-Encoding", encoding)
		if site != "" {
			r.Header.Set("Sec-Fetch-Site", site)
		}
		a := send(s, r).Result()
		sent, err := io.ReadAll(a.Body)
		if err != nil {
			t.Fatal(err)
		}
		return a, sent
	}
	_, plain := ask("5000", "", "same-origin")
	for _, site := range []string{"same-origin", ""} {
		a, sent := ask("5000", "gzip, deflate, br", site)
		if a.StatusCode != 200 || a.Header.Get("Content-Encoding") != "gzip" || a.Header.Get("Vary") != "Accept-Encoding" || a.Header.Get("Content-Type") != "application/json" || len(sent) > len(plain)/10 {
			t.Fatalf("%q: %d %v, %d bytes", site, a.StatusCode, a.Header, len(sent))
		}
		unpacked, err := gzip.NewReader(bytes.NewReader(sent))
		if err != nil {
			t.Fatal(err)
		}
		if again, err := io.ReadAll(unpacked); err != nil || !bytes.Equal(again, plain) {
			t.Errorf("%q: another answer, %v", site, err)
		}
	}
	for name, a := range map[string]*http.Response{
		"small":                  first(ask("1", "gzip", "same-origin")),
		"cannot unpack":          first(ask("5000", "br", "same-origin")),
		"from another website":   first(ask("5000", "gzip", "cross-site")),
		"from the same site":     first(ask("5000", "gzip", "same-site")),
		"typed into the browser": first(ask("5000", "gzip", "none")),
	} {
		if a.StatusCode != 200 || a.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s: packed", name)
		}
	}
	// Many at once share a few packers, and nobody gets the answer of somebody else.
	var group sync.WaitGroup
	for n := range maxPublic / 2 {
		group.Go(func() {
			a, sent := ask([]string{"200", "3000", "9000"}[n%3], "gzip", "")
			if a.StatusCode != 200 {
				t.Errorf("many at once: %d", a.StatusCode)
				return
			}
			r, err := gzip.NewReader(bytes.NewReader(sent))
			if err != nil {
				t.Error(err)
				return
			}
			if text, err := io.ReadAll(r); err != nil || bytes.Count(text, []byte("valves")) != []int{200, 3000, 9000}[n%3] {
				t.Errorf("another answer: %d bytes, %v", len(text), err)
			}
		})
	}
	group.Wait()
}

func first(a *http.Response, _ []byte) *http.Response { return a }
