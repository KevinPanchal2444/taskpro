// Package outbound asks other servers at addresses that people have typed. Such an address must not lead to what only this
// server can reach: a database, the page of a router, or the service of a cloud that hands out keys.
package outbound

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked means that an address belongs to an internal network that TASKPRO_ALLOW_PRIVATE_NETS does not name.
var ErrBlocked = errors.New("the address belongs to an internal network")

// ErrAddress means that an address is not one of a web server, or has something in it that does not belong there.
var ErrAddress = errors.New("this is not an address of a web server")

// special holds what is not the public internet, although Go's functions do not say so.
var special = func() (all []netip.Prefix) {
	for _, network := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"64:ff9b::/96", "64:ff9b:1::/48", "2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20", // the first and the last but one hide an address of version 4
	} {
		all = append(all, netip.MustParsePrefix(network))
	}
	return all
}()

var internet6 = netip.MustParsePrefix("2000::/3")

func isPublic(address netip.Addr) bool {
	if !address.IsGlobalUnicast() || address.IsPrivate() || address.Is6() && !internet6.Contains(address) {
		return false
	}
	return !isIn(address, special)
}

func isIn(address netip.Addr, networks []netip.Prefix) bool {
	for _, network := range networks {
		if network.Contains(address) {
			return true
		}
	}
	return false
}

// ReadAddress checks what somebody has typed as the address of a server, and gives it without a slash at the end.
func ReadAddress(text string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(text), "/"))
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", ErrAddress
	}
	return u.String(), nil
}

// NewClient makes a client that connects only to the public internet and to the networks in allowed. It looks at the address
// to which the connection is really made, because a name can lead somewhere else a moment later. Without encryption it goes
// only to the networks in allowed. It follows no redirects: the answer that sends elsewhere is the answer.
func NewClient(allowed []netip.Prefix) *http.Client {
	dial := func(isEncrypted bool) func(ctx context.Context, network, address string) (net.Conn, error) {
		dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
			to, err := netip.ParseAddrPort(address)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrBlocked, err)
			}
			if at := to.Addr().Unmap().WithZone(""); isIn(at, allowed) || isEncrypted && isPublic(at) {
				return nil
			}
			return ErrBlocked
		}}
		return dialer.DialContext
	}
	transport := &http.Transport{ // without the proxy of the environment, which would make the connection instead of us
		DialContext: dial(false), TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 2 * time.Minute, IdleConnTimeout: time.Minute, MaxIdleConnsPerHost: 4,
		MaxResponseHeaderBytes: 1 << 20, ForceAttemptHTTP2: true,
	}
	encrypted := transport.Clone()
	encrypted.DialContext = dial(true)
	return &http.Client{
		Transport:     schemes{plain: transport, encrypted: encrypted},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type schemes struct{ plain, encrypted *http.Transport }

func (s schemes) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" {
		return s.encrypted.RoundTrip(r)
	}
	return s.plain.RoundTrip(r)
}

// CloseIdleConnections is called by the client.
func (s schemes) CloseIdleConnections() {
	s.plain.CloseIdleConnections()
	s.encrypted.CloseIdleConnections()
}
