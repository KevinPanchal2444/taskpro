package load

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"
)

// How long somebody waits at most, in 95 of 100 cases, to hear that the server is busy.
const mostRefusal = 50 * time.Millisecond

// surplus asks for far more at once than the server takes, as on the smallest machine, which has two processors. What is too
// much must be refused quickly, and the rest answered.
func (i *installation) surplus() {
	const all, people = 1000, 100
	i.env = append(i.env, "GOMAXPROCS=2")
	i.start()
	defer func() {
		i.env = i.env[:len(i.env)-1]
		i.start()
	}()
	at := func(do func(n int)) {
		var group sync.WaitGroup
		for n := range all {
			group.Go(func() { do(n) })
		}
		group.Wait()
	}
	// Every connection is open before, so that only the server is measured. Little by little, because Windows refuses so many at once.
	i.client.Transport.(*http.Transport).MaxIdleConnsPerHost = all
	i.client.Transport.(*http.Transport).MaxIdleConns = all
	var opened []*http.Response
	for range all {
		answer, err := i.client.Get("http://" + i.address + "/healthz")
		if err != nil {
			i.Fatal(err)
		}
		opened = append(opened, answer)
	}
	for _, answer := range opened {
		_, _ = io.Copy(io.Discard, answer.Body)
		_ = answer.Body.Close()
	}
	var mu sync.Mutex
	var answered, refusals times
	for range 3 {
		at(func(n int) {
			// From the moment at which the server can read it. A thousand at once also take a while to be sent from here.
			var sent, heard time.Time
			ctx := httptrace.WithClientTrace(i.Context(), &httptrace.ClientTrace{
				WroteRequest:         func(httptrace.WroteRequestInfo) { sent = time.Now() },
				GotFirstResponseByte: func() { heard = time.Now() },
			})
			err := i.ask(ctx, 1+n%people, "GET", "/people?limit=200", "", nil)
			took := heard.Sub(sent)
			mu.Lock()
			defer mu.Unlock()
			r, is := errors.AsType[refused](err)
			switch {
			case err == nil:
				answered.add(took)
			case is && r.status == http.StatusServiceUnavailable:
				refusals.add(took)
			default:
				i.Errorf("too many at once: %v", err)
			}
		})
	}
	i.Logf("three times %d requests at once, two processors: %d answered: %v; %d refused: %v", all, answered.len(), &answered, refusals.len(), &refusals)
	if answered.len() == 0 || refusals.len() == 0 {
		i.Error("nothing was answered, or nothing refused")
	}
	if isFull() && refusals.within(95) > mostRefusal {
		i.Errorf("a refusal takes too long: %v", &refusals)
	}
}
