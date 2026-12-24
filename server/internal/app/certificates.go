package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	nethttp "net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"github.com/KevinPanchal2444/taskpro/server/internal/http"
)

// Tests replace them.
var (
	encryptedAddress = ":8443"
	tlsFolder        = "/data/tls"
	authority        *acme.Client // nil: Let's Encrypt
)

const lookAgain = 30 * time.Second // the guide promises a minute

type certificates struct {
	settings  Settings
	log       *slog.Logger
	config    *tls.Config     // nil: something in front of the server encrypts
	challenge nethttp.Handler // answers the authority; only for auto
	fetch     func()          // only for auto
}

func findCertificates(ctx context.Context, settings Settings, log *slog.Logger) (*certificates, error) {
	c := &certificates{settings: settings, log: log}
	if settings.TLS == "off" {
		return c, nil
	}
	address, err := url.Parse(settings.URL)
	if err != nil {
		return nil, err
	}
	if address.Scheme != "https" {
		return nil, errors.New("TASKPRO_TLS: an address with http:// in TASKPRO_URL works only with the value off")
	}
	// The oldest version that Go's servers accept by themselves: every supported browser and app knows it.
	c.config = &tls.Config{MinVersion: tls.VersionTLS12}
	if settings.TLS == "files" {
		p := &pair{certificate: settings.TLSCert, key: settings.TLSKey}
		if _, err := p.read(); err != nil {
			return nil, fmt.Errorf("TASKPRO_TLS_CERT and TASKPRO_TLS_KEY: the files cannot be used (%w). "+
				"Expected: a certificate with those of its authority below it, and its key, both as PEM", err)
		}
		c.config.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return p.current.Load(), nil }
		go p.watch(ctx, log)
		return c, nil
	}
	host := address.Hostname()
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") {
		return nil, errors.New("TASKPRO_TLS: auto needs a name in TASKPRO_URL that the internet knows, such as tasks.example.com. Expected here: files or off")
	}
	manager := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		Cache:      autocert.DirCache(tlsFolder),
		HostPolicy: autocert.HostWhitelist(host),
		Client:     authority,
		Email:      settings.ACMEEmail,
	}
	c.config.GetCertificate, c.config.NextProtos = manager.GetCertificate, []string{acme.ALPNProto}
	c.challenge = manager.HTTPHandler(nil)
	c.fetch = func() {
		// Asks like a browser of today. autocert would keep a fault to itself, and it renews only what was asked for once.
		_, err := manager.GetCertificate(&tls.ClientHelloInfo{ServerName: host,
			CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}})
		if err != nil {
			log.Error("no certificate: the name in TASKPRO_URL must lead to this machine, and ports 80 and 443 must be open to the internet. "+
				"The next visitor starts another try, at most one a minute", "error", err.Error())
			return
		}
		log.Info("the certificate is there")
	}
	return c, nil
}

// run answers requests until ctx ends.
func (c *certificates) run(ctx context.Context, server *http.Server, plain net.Listener) error {
	if c.config == nil {
		c.log.Info("started", "listen", plain.Addr().String())
		return server.Run(ctx, plain)
	}
	encrypted, err := net.Listen("tcp", encryptedAddress) // #nosec G102 -- it is meant to be reached from everywhere
	if err != nil {
		_ = plain.Close()
		return err
	}
	c.log.Info("started", "listen", plain.Addr().String(), "encrypted", encrypted.Addr().String())
	if c.fetch != nil {
		go c.fetch()
	}
	return server.RunEncrypted(ctx, plain, encrypted, c.config, c.challenge, c.settings.URL)
}

// pair is a certificate and its key in files that others replace.
type pair struct {
	certificate, key string
	current          atomic.Pointer[tls.Certificate]
	seen             string // what the files contained, or why they could not be read
}

func (p *pair) watch(ctx context.Context, log *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(lookAgain):
		}
		if changed, err := p.read(); err != nil {
			log.Error("the new certificate cannot be used, the old one stays", "error", err.Error())
		} else if changed {
			log.Info("the new certificate is in use")
		}
	}
}

// read reports each content of the files, and each fault, only once.
func (p *pair) read() (changed bool, err error) {
	certificate, fault1 := os.ReadFile(p.certificate)
	key, fault2 := os.ReadFile(p.key)
	seen := string(certificate) + string(key)
	if err = errors.Join(fault1, fault2); err != nil {
		seen = err.Error()
	}
	if seen == p.seen {
		return false, nil
	}
	p.seen = seen
	if err != nil {
		return false, err
	}
	fresh, err := tls.X509KeyPair(certificate, key)
	if err != nil {
		return false, err
	}
	p.current.Store(&fresh)
	return true, nil
}
