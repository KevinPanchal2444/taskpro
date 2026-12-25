package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/http"
)

func TestStopLosesNoRequest(t *testing.T) {
	const many = 50
	finish := make(chan struct{})
	slow := http.Check{Name: "slow", Run: func(context.Context) error { <-finish; return nil }}
	// All of them wait for one check, so the check itself cannot count them.
	waiting := func() int {
		all := make([]byte, 4<<20)
		return strings.Count(string(all[:runtime.Stack(all, true)]), "http.(*Server).isReady(")
	}
	ctx, stop := context.WithCancel(t.Context())
	log, out := io.Pipe()
	ended := make(chan error, 1)
	waitingAtClose := -1
	go func() {
		err := Serve(ctx, needed("TASKPRO_TLS=off"), out, "127.0.0.1:0", func(context.Context, Settings, *slog.Logger) (Parts, error) {
			return Parts{Checks: []http.Check{slow}, Close: func() { waitingAtClose = waiting() }}, nil
		})
		out.Close()
		ended <- err
	}()
	lines := bufio.NewScanner(log)
	lines.Scan()
	var started struct{ Listen string }
	if err := json.Unmarshal(lines.Bytes(), &started); err != nil || started.Listen == "" {
		t.Fatal(lines.Text(), err)
	}
	stopping, finished := make(chan struct{}), make(chan int)
	go func() {
		requests := 0
		for lines.Scan() {
			if strings.Contains(lines.Text(), `"msg":"stopping"`) {
				close(stopping)
			}
			if strings.Contains(lines.Text(), `"route":"GET /readyz","status":200`) {
				requests++
			}
		}
		finished <- requests
	}()
	if err := Health(t.Context(), started.Listen); err != nil {
		t.Error(err)
	}

	answers := make(chan error, many)
	for range many {
		go func() {
			answer, err := getReady(started.Listen)
			if err == nil {
				var body []byte
				body, err = io.ReadAll(answer.Body)
				answer.Body.Close()
				if err == nil && (answer.StatusCode != 200 || string(body) != "ok\n") {
					err = errors.New(answer.Status)
				}
			}
			answers <- err
		}()
	}
	for deadline := time.Now().Add(20 * time.Second); waiting() < many; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d requests have arrived", waiting(), many)
		}
	}
	stop()
	<-stopping
	for deadline := time.Now().Add(5 * time.Second); Health(t.Context(), started.Listen) == nil; { // new requests are refused soon
		if time.Now().After(deadline) {
			t.Fatal("still takes new requests")
		}
	}
	close(finish)
	for range many {
		if err := <-answers; err != nil {
			t.Error(err)
		}
	}
	if err := <-ended; err != nil {
		t.Error(err)
	}
	if n := <-finished; n != many {
		t.Errorf("%d of %d requests in the log", n, many)
	}
	if waitingAtClose != 0 {
		t.Errorf("connections were closed while %d requests were in progress", waitingAtClose)
	}
}

func TestServeRefusesToStart(t *testing.T) {
	broken, some := errors.New("no database"), file(t, "x")
	for name, test := range map[string]struct {
		env     []string
		address string
		want    string
		opened  bool
	}{
		"wrong setting":        {needed("TASKPRO_ROLE=x"), "127.0.0.1:0", "TASKPRO_ROLE: wrong value", false},
		"no name to fetch for": {needed("TASKPRO_URL=https://192.0.2.7"), "127.0.0.1:0", "TASKPRO_TLS: auto needs a name", false},
		"encrypted http":       {needed("TASKPRO_URL=http://localhost", "TASKPRO_TLS=files", "TASKPRO_TLS_CERT="+some, "TASKPRO_TLS_KEY="+some), "127.0.0.1:0", "TASKPRO_TLS: an address with http://", false},
		"files that are none":  {needed("TASKPRO_TLS=files", "TASKPRO_TLS_CERT="+some, "TASKPRO_TLS_KEY="+some), "127.0.0.1:0", "TASKPRO_TLS_CERT and TASKPRO_TLS_KEY", false},
		"part fails":           {needed("TASKPRO_TLS=off"), "127.0.0.1:0", "no database", true},
		"wrong address":        {needed("TASKPRO_TLS=off"), "127.0.0.1:99999", "listen tcp", true},
		"wrong measurements":   {needed("TASKPRO_TLS=off", "TASKPRO_METRICS_ADDR=192.0.2.1:9464"), "127.0.0.1:0", "TASKPRO_METRICS_ADDR: listen tcp", true},
	} {
		opened, closed := false, false
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err := Serve(ctx, test.env, io.Discard, test.address, func(context.Context, Settings, *slog.Logger) (Parts, error) {
			opened = true
			if name == "part fails" {
				return Parts{}, broken
			}
			return Parts{Close: func() { closed = true }}, nil
		})
		cancel()
		if err == nil || !strings.Contains(err.Error(), test.want) || opened != test.opened || closed != (test.opened && name != "part fails") {
			t.Errorf("%s: %v, opened %v, closed %v", name, err, opened, closed)
		}
	}
}

func TestLogOfTheStart(t *testing.T) {
	for level, want := range map[string]bool{"info": true, "error": false} {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		var out strings.Builder
		err := Serve(ctx, needed("TASKPRO_TLS=off", "TASKPRO_LOG_LEVEL="+level), &out, "127.0.0.1:0", func(context.Context, Settings, *slog.Logger) (Parts, error) {
			return Parts{Close: func() {}}, nil
		})
		if err != nil || strings.Contains(out.String(), "started") != want {
			t.Errorf("%s: %v %s", level, err, out.String())
		}
	}
}

func TestHealth(t *testing.T) {
	sick := httptest.NewServer(nethttp.NotFoundHandler())
	defer sick.Close()
	if err := Health(t.Context(), sick.Listener.Addr().String()); err == nil {
		t.Error("a server that answers 404 is not healthy")
	}
	if err := Health(t.Context(), "127.0.0.1:1"); err == nil {
		t.Error("nothing listens there")
	}
}
