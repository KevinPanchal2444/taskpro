// Package deploy tests the examples for proxies in the guide, with the real programs.
package deploy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	examples = "../docs/admin/en/proxies/"
	alpine   = "alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e" // as in the Dockerfile
	nginx    = "nginx:1.30.9-alpine@sha256:83cc137be6094da4a311e2882a048eb15d463ff06250f4c05dd611d27468bdce"
	caddy    = "caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0"
	traefik  = "traefik:3.8.3@sha256:1b619d8d1a5b81c0669c88bb131d09e8fbf578f5105e6d4bc516121ef7db0a09"
)

func TestProxies(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker")
	}
	folder := t.TempDir()
	behind := filepath.Join(folder, "behind")
	build := exec.Command("go", "build", "-o", behind, "./testdata/behind")
	build.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	trust := makeCertificate(t, folder)
	// Reading the examples here tells Go to run the test again when one of them has changed.
	example := func(name string) string {
		content, err := os.ReadFile(examples + name)
		if err != nil {
			t.Fatal(err)
		}
		// Caddy would fetch a certificate from the internet. This line is the only difference to an example.
		const site = "tasks.example.com {\n"
		if name == "Caddyfile" {
			content = bytes.Replace(content, []byte(site), []byte(site+"\ttls /etc/ssl/taskpro/tasks.crt /etc/ssl/taskpro/tasks.key\n"), 1)
		}
		path := filepath.Join(folder, filepath.Base(name))
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	for name, proxy := range map[string]struct {
		image string
		files map[string]string
	}{
		"nginx":   {nginx, map[string]string{example("nginx.conf"): "/etc/nginx/conf.d/taskpro.conf"}},
		"caddy":   {caddy, map[string]string{example("Caddyfile"): "/etc/caddy/Caddyfile"}},
		"traefik": {traefik, map[string]string{example("traefik/traefik.yaml"): "/etc/traefik/traefik.yaml", example("traefik/taskpro.yaml"): "/etc/traefik/dynamic/taskpro.yaml"}},
	} {
		t.Run(name, func(t *testing.T) {
			// The proxy shares the network of the server, so it finds it at 127.0.0.1:8080, as on one machine.
			server := start(t, "-p", "127.0.0.1::443", "-p", "127.0.0.1::80", "-v", behind+":/behind:ro", alpine, "/behind")
			options := []string{"--network", "container:" + server, "-v", folder + ":/etc/ssl/taskpro:ro"}
			for from, to := range proxy.files {
				options = append(options, "-v", from+":"+to+":ro")
			}
			container := start(t, append(options, proxy.image)...)
			client := &http.Client{
				Timeout:       time.Minute,
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
				Transport: &http.Transport{
					TLSClientConfig: &tls.Config{RootCAs: trust}, ForceAttemptHTTP2: true, DisableKeepAlives: true,
					DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
						_, port, _ := net.SplitHostPort(address)
						return new(net.Dialer).DialContext(ctx, "tcp", strings.Fields(docker(t, "port", server, port+"/tcp"))[0])
					},
				},
			}
			defer func() {
				if t.Failed() {
					said, _ := exec.Command("docker", "logs", container).CombinedOutput()
					t.Logf("%s", said)
				}
			}()

			to := ""
			for end := time.Now().Add(30 * time.Second); to == "" && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
				if answer, err := client.Get("http://tasks.example.com/p/WEB-1"); err == nil { // it has started
					answer.Body.Close()
					to = answer.Header.Get("Location")
				}
			}
			if to != "https://tasks.example.com/p/WEB-1" {
				t.Fatalf("without encryption one is sent to %q", to)
			}
			upload(t, client)
			stream(t, client)
		})
	}
}

func upload(t *testing.T, client *http.Client) {
	content := make([]byte, 50<<20)
	_, _ = rand.Read(content)
	request, err := http.NewRequest("POST", "https://tasks.example.com/upload", bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	answer, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	said, err := io.ReadAll(answer.Body)
	arrived := strings.Fields(string(said))
	if err != nil || answer.StatusCode != 200 || len(arrived) != 4 {
		t.Fatalf("50 MB: %s %.300s %v", answer.Status, said, err)
	}
	if want := fmt.Sprintf("%x", sha256.Sum256(content)); arrived[0] != want {
		t.Error("50 MB arrived changed")
	}
	if _, err := netip.ParseAddr(arrived[3]); err != nil || arrived[1] != "tasks.example.com" || arrived[2] != "https" {
		t.Errorf("the server learns %q about the request", arrived[1:])
	}
}

func stream(t *testing.T, client *http.Client) {
	answer, err := client.Get("https://tasks.example.com/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	last := time.Now()
	lines := bufio.NewScanner(answer.Body)
	for i := range 4 {
		if !lines.Scan() {
			t.Fatalf("the stream ended after %d lines: %v", i, lines.Err())
		}
		if pause := time.Since(last); i > 0 && (pause < 500*time.Millisecond || pause > 2*time.Second) {
			t.Errorf("line %d came %v after the one before, not a second", i, pause)
		}
		last = time.Now()
	}
}

// makeCertificate writes tasks.crt and tasks.key.
func makeCertificate(t *testing.T, folder string) *x509.CertPool {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"tasks.example.com"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	content, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: content})
	for name, content := range map[string][]byte{"tasks.crt": certificate, "tasks.key": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})} {
		if err := os.WriteFile(filepath.Join(folder, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	trust := x509.NewCertPool()
	trust.AppendCertsFromPEM(certificate)
	return trust
}

// start runs a container until the test ends.
func start(t *testing.T, options ...string) string {
	container := docker(t, append([]string{"run", "-d"}, options...)...)
	t.Cleanup(func() { docker(t, "rm", "-f", "-v", container) })
	return container
}

func docker(t *testing.T, args ...string) string {
	t.Helper()
	command := exec.Command("docker", args...)
	var rest strings.Builder // the first time it tells here how it loads the image
	command.Stderr = &rest
	out, err := command.Output()
	if err != nil {
		t.Fatalf("docker %s: %v %s", args[0], err, &rest)
	}
	return strings.TrimSpace(string(out))
}
