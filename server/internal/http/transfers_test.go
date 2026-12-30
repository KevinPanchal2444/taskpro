package http

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
)

// pieces is a body that comes in pieces of this size, one every ten seconds.
type pieces struct{ size, left, rest int }

func (p *pieces) Read(b []byte) (int, error) {
	if p.rest == 0 {
		if p.left == 0 {
			return 0, io.EOF
		}
		time.Sleep(10 * time.Second)
		p.left, p.rest = p.left-1, p.size
	}
	n := min(len(b), p.rest)
	p.rest -= n
	return n, nil
}

// A slow upload may take longer than any other request, and so may the work after its last byte. One that is hardly moving
// must not keep its place.
func TestSlowTransfers(t *testing.T) {
	made := httptest.NewTLSServer(nil)
	certificates := made.TLS.Certificates
	made.Close()
	for _, protocol := range []string{"HTTP/1.1", "HTTP/2.0"} {
		synctest.Test(t, func(t *testing.T) {
			s, _ := checked(func() {})
			s.transfer("PUT", "/api/v1/slow", access.Self, &huma.Operation{Responses: map[string]*huma.Response{}}, func(w http.ResponseWriter, r *http.Request, _ db.Who) error {
				if _, err := io.Copy(io.Discard, newSteady(w, r.Body)); err != nil {
					panic(http.ErrAbortHandler)
				}
				select {
				case <-time.After(35 * time.Second):
					w.WriteHeader(http.StatusNoContent)
				case <-r.Context().Done():
				}
				return nil
			})
			network := &memory{conns: make(chan net.Conn), closed: make(chan struct{})}
			dial := func(context.Context, string, string) (net.Conn, error) { return network.dial() }
			transport, config, address := &http.Transport{DisableKeepAlives: true, DialContext: dial}, (*tls.Config)(nil), "http://example.com"
			if protocol == "HTTP/2.0" {
				transport.TLSClientConfig, transport.ForceAttemptHTTP2 = &tls.Config{InsecureSkipVerify: true}, true
				config, address = &tls.Config{Certificates: certificates, NextProtos: []string{"h2"}}, "https://example.com"
			}
			ctx, stop := context.WithCancel(t.Context())
			ended := make(chan error, 1)
			go func() { ended <- s.run(ctx, network, s, config) }()
			send := func(body io.Reader) (*http.Response, error) {
				r, err := http.NewRequest("PUT", address+"/api/v1/slow", body)
				if err != nil {
					t.Fatal(err)
				}
				r.AddCookie(&http.Cookie{Name: cookieName, Value: "ann"})
				return transport.RoundTrip(r)
			}
			if a, err := send(&pieces{size: 100_000, left: 9}); err != nil || a.StatusCode != 204 || a.Proto != protocol {
				t.Errorf("%s, 90 seconds: %v %v", protocol, a, err)
			}
			begun := time.Now()
			if a, err := send(&pieces{size: 1, left: 100}); err == nil && a.StatusCode == 204 || time.Since(begun) > 2*time.Minute {
				t.Errorf("%s, a byte every ten seconds: %v after %v", protocol, a, time.Since(begun))
			}
			transport.CloseIdleConnections()
			stop()
			<-ended
			synctest.Wait()
			if s.transfers.inside != 0 {
				t.Errorf("%s: %d places are still taken", protocol, s.transfers.inside)
			}
		})
	}
}

func TestTransfersWaitForAPlace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		places := queue{most: 40, mostOf: maxTransfersOf, mayWait: 250}
		for range maxTransfersOf {
			if err := places.enter(t.Context(), "ann"); err != nil {
				t.Fatal(err)
			}
		}
		if err := places.enter(t.Context(), "bob"); err != nil {
			t.Fatal("somebody else waits for ann:", err)
		}
		entered := make(chan error)
		go func() { entered <- places.enter(t.Context(), "ann") }()
		synctest.Wait()
		select {
		case err := <-entered:
			t.Fatal("a fourth one is in at once:", err)
		default:
		}
		places.leave("ann")
		if err := <-entered; err != nil {
			t.Error(err)
		}
		// Nobody waits for ever, and not everybody may wait.
		begun := time.Now()
		if err := places.enter(t.Context(), "ann"); err == nil || err.Error() != string(Busy) || time.Since(begun) != transferPatience {
			t.Errorf("%v after %v", err, time.Since(begun))
		}
		ctx, leave := context.WithCancel(t.Context())
		for range 250 { // as many as a browser asks for at once over HTTP/2
			go func() { _ = places.enter(ctx, "ann") }()
		}
		synctest.Wait()
		if n := places.waiting["ann"]; n != 250 {
			t.Errorf("%d wait", n)
		}
		begun = time.Now()
		if err := places.enter(t.Context(), "ann"); err == nil || time.Since(begun) != 0 {
			t.Errorf("one more waits: %v after %v", err, time.Since(begun))
		}
		leave()
		synctest.Wait()
		for range maxTransfersOf {
			places.leave("ann")
		}
		places.leave("bob")
		if places.inside != 0 || len(places.of) != 0 || len(places.waiting) != 0 {
			t.Errorf("something is left: %+v", places.of)
		}
	})
}
