package outbound

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
)

// namesLeadTo answers every question for a name with the address that is in to at that moment.
func namesLeadTo(t *testing.T, to *atomic.Pointer[netip.Addr]) *net.Resolver {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buffer := make([]byte, 1500)
		for {
			_, from, err := conn.ReadFrom(buffer)
			if err != nil {
				return
			}
			end := 12 // the question begins behind the head: the parts of the name, a zero, the type and the class
			for buffer[end] != 0 {
				end += int(buffer[end]) + 1
			}
			end += 5
			out := append([]byte{buffer[0], buffer[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, buffer[12:end]...)
			if binary.BigEndian.Uint16(buffer[end-4:]) == 1 { // an address of version 4, good for 0 seconds
				out[7] = 1
				address := to.Load().As4()
				out = append(append(out, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4), address[:]...)
			}
			_, _ = conn.WriteTo(out, from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", conn.LocalAddr().String())
	}}
}

// A name that leads to an allowed address, and a moment later into the internal network.
func TestNameThatChanges(t *testing.T) { // not parallel: it replaces the resolver of the whole program
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	var to atomic.Pointer[netip.Addr]
	was := net.DefaultResolver
	net.DefaultResolver = namesLeadTo(t, &to)
	defer func() { net.DefaultResolver = was }()

	client := NewClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
	for _, c := range []struct {
		to      string
		allowed bool
	}{{"127.0.0.1", true}, {"127.0.0.2", false}, {"10.0.0.1", false}, {"169.254.169.254", false}, {"127.0.0.1", true}} {
		to.Store(new(netip.MustParseAddr(c.to)))
		client.CloseIdleConnections()
		a, err := client.Get("http://changes.example.com:" + port)
		if err == nil {
			_ = a.Body.Close()
		}
		if c.allowed && err != nil || !c.allowed && !errors.Is(err, ErrBlocked) {
			t.Errorf("the name leads to %s: %v", c.to, err)
		}
	}
	if asked != 2 {
		t.Errorf("%d requests came through", asked)
	}
}
