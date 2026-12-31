package outbound

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestIsPublic(t *testing.T) {
	for address, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "185.199.108.153": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "169.254.169.254": false, "100.100.100.200": false, "0.0.0.0": false, "0.1.2.3": false,
		"224.0.0.1": false, "255.255.255.255": false, "192.0.0.192": false, "198.18.0.1": false, "203.0.113.5": false,
		"::1": false, "::": false, "fd00:ec2::254": false, "fe80::1": false, "ff02::1": false, "64:ff9b::7f00:1": false, "2002:7f00:1::": false, "2001:db8::1": false, "::7f00:1": false, "fec0::1": false,
	} {
		if got := isPublic(netip.MustParseAddr(address)); got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
}

func TestReadAddress(t *testing.T) {
	for text, want := range map[string]string{
		" https://jira.example.com/ ": "https://jira.example.com", "https://example.com:8443/jira/": "https://example.com:8443/jira", "http://jira": "http://jira",
		"jira.example.com": "", "ftp://example.com": "", "file:///etc/passwd": "", "https://a:b@example.com": "", "https://example.com?x=1": "", "https://example.com/#x": "", "https://": "", "https:example.com": "", "": "",
	} {
		if got, err := ReadAddress(text); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", text, got, err)
		}
	}
}

// Every way in which an address can lead to this computer itself.
func TestInternalAddressesAreRefused(t *testing.T) {
	asked := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "/secret", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "secret")
	})
	plain, encrypted := httptest.NewServer(handler), httptest.NewTLSServer(handler)
	defer plain.Close()
	defer encrypted.Close()
	_, port, _ := strings.Cut(strings.TrimPrefix(plain.URL, "http://"), ":")
	t.Setenv("HTTP_PROXY", plain.URL)
	t.Setenv("HTTPS_PROXY", plain.URL)
	blocked := NewClient(nil)
	for _, address := range []string{
		plain.URL, encrypted.URL, "http://localhost:" + port, "https://localhost:" + port, "http://127.1:" + port, "http://2130706433:" + port, "http://0x7f.1:" + port, "http://0:" + port,
		"http://[::1]:" + port, "http://[::ffff:127.0.0.1]:" + port, "http://[::]:" + port,
	} {
		if a, err := blocked.Get(address); err == nil {
			_ = a.Body.Close()
			t.Errorf("%s was asked", address)
		} else if !errors.Is(err, ErrBlocked) && !strings.Contains(err.Error(), "no such host") && !strings.Contains(err.Error(), "lookup") {
			t.Errorf("%s: %v", address, err)
		}
	}
	if asked != 0 {
		t.Fatalf("%d requests came through", asked)
	}

	allowed := NewClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")})
	for path, want := range map[string]int{"/": 200, "/away": 302} {
		a, err := allowed.Get(plain.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = a.Body.Close()
		if a.StatusCode != want {
			t.Errorf("%s: %d", path, a.StatusCode)
		}
	}
	if asked != 2 {
		t.Errorf("a redirect was followed, or a proxy asked: %d requests", asked)
	}
	if _, err := NewClient([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}).Get(plain.URL); !errors.Is(err, ErrBlocked) {
		t.Error("another network is allowed too", err)
	}
	if _, err := blocked.Get("http://8.8.8.8:1"); !errors.Is(err, ErrBlocked) {
		t.Error("goes without encryption into the internet:", err)
	}
}
