package app

import (
	"bufio"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/acme"
)

// office stands for Let's Encrypt. It really asks the server for the proof, but does not look at signatures.
type office struct {
	*httptest.Server
	offers           string          // the kind of proof
	plain, encrypted string          // where the server listens
	challenge        nethttp.Handler // answers instead of plain, if it is there
	key              *ecdsa.PrivateKey
	root             *x509.Certificate

	mu      sync.Mutex
	proved  bool
	orders  int
	contact string
	issued  []byte
}

func newOffice(t *testing.T) *office {
	o := &office{}
	var err error
	if o.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "trial authority"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	content, err := x509.CreateCertificate(rand.Reader, template, template, o.key.Public(), o.key)
	if err != nil {
		t.Fatal(err)
	}
	if o.root, err = x509.ParseCertificate(content); err != nil {
		t.Fatal(err)
	}
	o.Server = httptest.NewServer(o)
	t.Cleanup(o.Close)
	return o
}

// certificate signs one for tasks.example.com, as PEM.
func (o *office) certificate(t *testing.T, serial int64, key crypto.PublicKey) []byte {
	template := &x509.Certificate{SerialNumber: big.NewInt(serial), DNSNames: []string{"tasks.example.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour)}
	content, err := x509.CreateCertificate(rand.Reader, template, o.root, key, o.key)
	if err != nil {
		t.Error(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: content})
}

func (o *office) ServeHTTP(w nethttp.ResponseWriter, r *nethttp.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var signed struct{ Payload string }
	_ = json.NewDecoder(r.Body).Decode(&signed)
	content, _ := base64.RawURLEncoding.DecodeString(signed.Payload)
	var payload struct {
		Contact []string
		CSR     string
	}
	_ = json.Unmarshal(content, &payload)
	answer := func(status int, v map[string]any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	order := func(status int) {
		state := map[bool]string{false: "pending", true: "ready"}[o.proved]
		if o.issued != nil {
			state = "valid"
		}
		w.Header().Set("Location", o.URL+"/order")
		answer(status, map[string]any{"status": state, "authorizations": []string{o.URL + "/proof"}, "finalize": o.URL + "/finish", "certificate": o.URL + "/certificate"})
	}
	challenge := map[string]any{"type": o.offers, "url": o.URL + "/check", "token": "token", "status": "pending"}
	w.Header().Set("Replay-Nonce", "x")
	switch r.URL.Path {
	case "/":
		answer(200, map[string]any{"newNonce": o.URL + "/nonce", "newAccount": o.URL + "/account", "newOrder": o.URL + "/new"})
	case "/account":
		o.contact = strings.Join(payload.Contact, " ")
		w.Header().Set("Location", o.URL+"/account/1")
		answer(201, map[string]any{"status": "valid"})
	case "/new":
		o.orders++
		o.proved, o.issued = false, nil
		order(201)
	case "/order":
		order(200)
	case "/proof":
		answer(200, map[string]any{"status": map[bool]string{false: "pending", true: "valid"}[o.proved],
			"identifier": map[string]string{"type": "dns", "value": "tasks.example.com"}, "challenges": []any{challenge}})
	case "/check":
		o.proved = o.proof()
		answer(200, challenge)
	case "/finish":
		request, _ := base64.RawURLEncoding.DecodeString(payload.CSR)
		if csr, err := x509.ParseCertificateRequest(request); err == nil {
			o.issued = o.certificate(nil, 7, csr.PublicKey)
		}
		order(200)
	case "/certificate":
		_, _ = w.Write(o.issued)
	}
}

func (o *office) proof() bool {
	if o.offers == "tls-alpn-01" {
		conn, err := tls.Dial("tcp", o.encrypted, &tls.Config{ServerName: "tasks.example.com", NextProtos: []string{acme.ALPNProto}, InsecureSkipVerify: true})
		if err != nil {
			return false
		}
		defer conn.Close()
		return conn.ConnectionState().NegotiatedProtocol == acme.ALPNProto
	}
	request, _ := nethttp.NewRequest("GET", "http://"+o.plain+"/.well-known/acme-challenge/token", nil)
	request.Host = "tasks.example.com"
	if o.challenge != nil {
		answer := httptest.NewRecorder()
		o.challenge.ServeHTTP(answer, request)
		return strings.HasPrefix(answer.Body.String(), "token.")
	}
	answer, err := nethttp.DefaultClient.Do(request)
	if err != nil {
		return false
	}
	defer answer.Body.Close()
	content, _ := io.ReadAll(answer.Body)
	return strings.HasPrefix(string(content), "token.")
}

func TestFetchesACertificate(t *testing.T) {
	defer func(a, f string, c *acme.Client) { encryptedAddress, tlsFolder, authority = a, f, c }(encryptedAddress, tlsFolder, authority)
	encryptedAddress = "127.0.0.1:0"
	for offers, want := range map[string]string{"http-01": "the certificate is there", "tls-alpn-01": "the certificate is there", "dns-01": "no certificate: "} {
		t.Run(offers, func(t *testing.T) {
			o := newOffice(t)
			o.offers = offers
			tlsFolder = filepath.Join(t.TempDir(), "tls")
			for start := range 2 {
				// It keeps the key of the account, so each start needs its own.
				authority = &acme.Client{DirectoryURL: o.URL + "/"}
				ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
				log, out := io.Pipe()
				ended := make(chan error, 1)
				go func() {
					ended <- Serve(ctx, needed("TASKPRO_ACME_EMAIL=admin@example.com"), out, "127.0.0.1:0", func(context.Context, Settings, *slog.Logger) (Parts, error) {
						return Parts{Close: func() {}}, nil
					})
					out.Close()
				}()
				lines := bufio.NewScanner(log)
				lines.Scan()
				o.mu.Lock()
				var at struct{ Listen, Encrypted string }
				if err := json.Unmarshal(lines.Bytes(), &at); err != nil {
					t.Fatal(lines.Text(), err)
				}
				o.plain, o.encrypted = at.Listen, at.Encrypted
				o.mu.Unlock()
				for lines.Scan() && !strings.Contains(lines.Text(), "certificate") { // nobody has visited the server yet
				}
				if !strings.Contains(lines.Text(), want) {
					t.Errorf("start %d: %s", start, lines.Text())
				}
				go func() { _, _ = io.Copy(io.Discard, log) }()
				if offers != "dns-01" {
					visit(t, o, at.Encrypted)
					other := &tls.Config{ServerName: "other.example.com", InsecureSkipVerify: true}
					if _, err := tls.Dial("tcp", at.Encrypted, other); err == nil {
						t.Error("a certificate for a foreign name")
					}
					if err := Health(t.Context(), at.Listen); err != nil {
						t.Error(err)
					}
					o.mu.Lock()
					if o.orders != 1 || o.contact != "mailto:admin@example.com" { // the second start finds the first one's in the folder
						t.Errorf("start %d: %d orders, contact %q", start, o.orders, o.contact)
					}
					o.mu.Unlock()
				}
				stop()
				if err := <-ended; err != nil {
					t.Error(err)
				}
			}
		})
	}
}

// inside gives a request to the office without a network, so that the time of a test can run ahead.
type inside struct{ o *office }

func (i inside) RoundTrip(r *nethttp.Request) (*nethttp.Response, error) {
	if r.Body == nil {
		r.Body = nethttp.NoBody
	}
	answer := httptest.NewRecorder()
	i.o.ServeHTTP(answer, r)
	return answer.Result(), nil
}

// The authority refuses from the second month on. The log says why, every day of the last three weeks, until it works again.
func TestRenewsTheCertificate(t *testing.T) {
	defer func(f string, c *acme.Client) { tlsFolder, authority = f, c }(tlsFolder, authority)
	tlsFolder = t.TempDir()
	o := newOffice(t)
	synctest.Test(t, func(t *testing.T) {
		const day = 24 * time.Hour
		authority = &acme.Client{DirectoryURL: o.URL + "/", HTTPClient: &nethttp.Client{Transport: inside{o}}}
		var out record
		c, err := findCertificates(t.Context(), Settings{URL: "https://tasks.example.com", TLS: "auto"}, slog.New(slog.NewTextHandler(&out, nil)))
		if err != nil {
			t.Fatal(err)
		}
		o.challenge, o.offers = c.challenge, "http-01"

		// The second manager alone: it orders once, and leaves the next renewal to the first one, which nobody has asked yet.
		key, _ := x509.MarshalECPrivateKey(o.key)
		present := append(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: key}), o.certificate(t, 1, o.key.Public())...)
		name := filepath.Join(tlsFolder, "tasks.example.com")
		if err := os.WriteFile(name, present, 0o600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(70 * day)
		c.renew()
		time.Sleep(62 * day)
		o.mu.Lock()
		if said := out.take(); o.orders != 1 || !strings.Contains(said, "the certificate was renewed") {
			t.Errorf("%d orders: %s", o.orders, said)
		}
		o.mu.Unlock()
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go c.keep(ctx)
		time.Sleep(time.Hour)
		if said := out.take(); !strings.Contains(said, "the certificate is there") {
			t.Fatal(said)
		}
		o.mu.Lock()
		o.offers = "dns-01"
		o.mu.Unlock()
		time.Sleep(68 * day)
		if said := out.take(); said != "" {
			t.Errorf("before it is late: %s", said)
		}
		time.Sleep(3 * day)
		if said := out.take(); strings.Count(said, "\n") != 3 || strings.Count(said, "the certificate cannot be renewed") != 3 || !strings.Contains(said, "no viable challenge type found") {
			t.Errorf("three days: %s", said)
		}

		// The daily try alone brings a new one, which the server then has.
		o.mu.Lock()
		o.offers = "http-01"
		o.mu.Unlock()
		c.renew()
		if said := out.take(); !strings.Contains(said, "the certificate was renewed") {
			t.Error(said)
		}
		time.Sleep(day)
		got, err := c.config.GetCertificate(&tls.ClientHelloInfo{ServerName: "tasks.example.com", CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}})
		if err != nil || time.Until(got.Leaf.NotAfter) < 88*day {
			t.Errorf("the server has %v, %v", got, err)
		}
		if said := out.take(); said != "" {
			t.Errorf("afterwards: %s", said)
		}
	})
}

func visit(t *testing.T, o *office, address string) {
	t.Helper()
	trust := x509.NewCertPool()
	trust.AddCert(o.root)
	client := &nethttp.Client{Transport: &nethttp.Transport{
		TLSClientConfig: &tls.Config{RootCAs: trust}, ForceAttemptHTTP2: true, DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp", address)
		},
	}}
	answer, err := client.Get("https://tasks.example.com/readyz")
	if err != nil {
		t.Error(err)
		return
	}
	answer.Body.Close()
	if answer.StatusCode != 200 || answer.ProtoMajor != 2 {
		t.Errorf("%s %s", answer.Status, answer.Proto)
	}
}

// record is a log that several write to.
type record struct {
	mu   sync.Mutex
	text strings.Builder
}

func (r *record) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.text.Write(p)
}

// take gives what was written since the last time.
func (r *record) take() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	defer r.text.Reset()
	return r.text.String()
}

func TestCertificateFilesChange(t *testing.T) {
	o := newOffice(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	first, second := string(o.certificate(t, 1, key.Public())), string(o.certificate(t, 2, key.Public()))
	foreign := string(o.certificate(t, 3, o.key.Public()))
	settings := Settings{URL: "https://tasks.example.com", TLS: "files", TLSCert: file(t, first),
		TLSKey: file(t, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})))}
	synctest.Test(t, func(t *testing.T) {
		var out record
		c, err := findCertificates(t.Context(), settings, slog.New(slog.NewTextHandler(&out, nil)))
		if err != nil {
			t.Fatal(err)
		}
		const used, refused = "the new certificate is in use", "the new certificate cannot be used, the old one stays"
		for _, step := range []struct {
			what, content string // empty: the file is missing
			serial        int64
			says          string
		}{
			{"nothing", first, 1, ""},
			{"another certificate", second, 2, used},
			{"one that does not fit the key", foreign, 2, refused},
			{"half a file", first[:100], 2, refused},
			{"no file", "", 2, refused},
			{"the same again", second, 2, used},
			{"the first one", first, 1, used},
		} {
			if step.content == "" {
				err = os.Remove(settings.TLSCert)
			} else {
				err = os.WriteFile(settings.TLSCert, []byte(step.content), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Minute)
			synctest.Wait()
			got, err := c.config.GetCertificate(nil)
			if err != nil || got.Leaf.SerialNumber.Int64() != step.serial {
				t.Errorf("%s: certificate %v, not %d", step.what, got.Leaf.SerialNumber, step.serial)
			}
			said := out.take()
			if lines := strings.Count(said, "\n"); !strings.Contains(said, step.says) || lines != min(1, len(step.says)) {
				t.Errorf("%s: %d lines in the log:\n%s", step.what, lines, said)
			}
		}
	})
}

func TestVersionsOfTLS(t *testing.T) {
	o := newOffice(t)
	secret, err := x509.MarshalPKCS8PrivateKey(o.key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := findCertificates(t.Context(), Settings{URL: "https://tasks.example.com", TLS: "files", TLSCert: file(t, string(o.certificate(t, 1, o.key.Public()))),
		TLSKey: file(t, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})))}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	for newest, want := range map[uint16]uint16{tls.VersionTLS11: 0, tls.VersionTLS12: tls.VersionTLS12, tls.VersionTLS13: tls.VersionTLS13} {
		here, there := net.Pipe()
		go func() { _ = tls.Server(there, c.config).Handshake(); _ = there.Close() }()
		client := tls.Client(here, &tls.Config{MinVersion: tls.VersionTLS10, MaxVersion: newest, InsecureSkipVerify: true})
		err := client.Handshake()
		if got := client.ConnectionState().Version; got != want || (err == nil) != (want != 0) {
			t.Errorf("a client up to %s gets %s: %v", tls.VersionName(newest), tls.VersionName(got), err)
		}
		_ = here.Close()
	}
}
