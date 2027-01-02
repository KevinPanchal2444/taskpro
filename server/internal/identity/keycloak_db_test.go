package identity

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/identity/providertest"
)

// The version that the guide names.
const keycloakImage = "quay.io/keycloak/keycloak:26.8.4@sha256:d6fa62cdbf02f731d58ecc23d26dc90d3696a7bd839d6452189ad19b454bb165"

// All other tests pretend the provider. This one signs in with a real one, set up as the guide says. It fetches
// Keycloak, so it runs only where somebody asks for it.
func TestKeycloak(t *testing.T) {
	if os.Getenv("TASKPRO_TRY_KEYCLOAK") == "" {
		t.Skip("set TASKPRO_TRY_KEYCLOAK=1 to fetch Keycloak and sign in with it")
	}
	c := &company{people(t, "keycloak"), providertest.New(t), [16]byte{}}
	c.now, c.clock = time.Now, time.Now()
	c.Outside, c.URL = c.at.Client(), "https://tasks.example.com"
	issuer := startKeycloak(t, c)

	s, end := c.administrator()
	p := Provider{Name: "Keycloak", Issuer: issuer, ClientID: providertest.ClientID, ClientSecret: "wrong", Domains: []string{"example.com"}, CreatesAccounts: true, Enabled: true}
	id, err := c.AddProvider(t.Context(), from(here), s, p)
	end()
	if err != nil {
		t.Fatal(err)
	}
	c.id = id
	for _, line := range [][2]string{{"wrong", "wrong_secret"}, {providertest.Secret, ""}} {
		c.seal(line[0])
		tried, err := c.TryProvider(t.Context(), id)
		if err != nil || len(tried) != 4 {
			t.Fatal(tried, err)
		}
		for i, one := range tried {
			if want := []string{"", "", "", line[1]}[i]; one.Problem != want {
				t.Errorf("with the secret %q, %s: %q %s, want %q", line[0], one.What, one.Problem, one.Detail, want)
			}
		}
	}

	visitor := c.visitor()
	sign := func(purpose, token, name string) (SignedOn, error) {
		t.Helper()
		address, cookie := c.leave(id, purpose, token)
		return c.back(cookie, token, visitor.signIn(address, name))
	}
	done, err := sign(ToSignIn, "", "ann")
	c.ends("somebody with a password", done, err, "unknown")
	visitor = c.visitor()
	c.exec("update auth.users set password_hash = null")
	done, err = sign(ToSignIn, "", "ann")
	c.ends("somebody with an account", done, err, "ann@example.com")
	token := done.Token
	c.exec("update auth.sessions set confirmed_at = now() - interval '1 hour'")
	if err := c.Confirmed(c.session(token)); !errors.Is(err, ErrUnconfirmed) {
		t.Fatal(err)
	}
	// Keycloak still knows Ann, and has to ask for her password again all the same.
	done, err = sign(ToConfirm, token, "ann")
	c.ends("confirming", done, err, "ann@example.com")
	if visitor.asked != 2 {
		t.Errorf("Keycloak asked %d times for a password, want 2", visitor.asked)
	}
	if err := c.Confirmed(c.session(done.Token)); err != nil {
		t.Error(err)
	}
	visitor = c.visitor()
	done, err = sign(ToSignIn, "", "new")
	c.ends("somebody new", done, err, "new@example.com")
	visitor = c.visitor()
	done, err = sign(ToSignIn, "", "unproved")
	c.ends("an address that nobody has confirmed", done, err, "unknown")
}

// startKeycloak starts one with the certificate of the pretended provider, which is for 127.0.0.1, and gives its issuer.
func startKeycloak(t *testing.T, c *company) string {
	t.Helper()
	person := func(name string, proved bool) map[string]any {
		return map[string]any{
			"username": name, "email": name + "@example.com", "emailVerified": proved, "enabled": true, "firstName": name, "lastName": "Example",
			"credentials": []any{map[string]any{"type": "password", "value": password}},
		}
	}
	realm, err := json.Marshal(map[string]any{
		"realm": "example", "enabled": true,
		"users": []any{person("ann", true), person("new", true), person("unproved", false)},
		"clients": []any{map[string]any{
			"clientId": providertest.ClientID, "secret": providertest.Secret, "enabled": true, "protocol": "openid-connect",
			"publicClient": false, "standardFlowEnabled": true, "directAccessGrantsEnabled": false, "redirectUris": []string{c.URL + ReturnPath},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	certificate := c.at.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	for name, content := range map[string][]byte{
		"realm.json": realm,
		"tls.crt":    pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]}),
		"tls.key":    pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}),
	} {
		if err := os.WriteFile(filepath.Join(folder, name), content, 0o644); err != nil { // #nosec G306 -- the user in the container has to read it
			t.Fatal(err)
		}
	}
	docker := func(args ...string) string {
		t.Helper()
		var fault bytes.Buffer
		cmd := exec.Command("docker", args...)
		cmd.Stderr = &fault
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("docker %s: %v %s", args[0], err, &fault)
		}
		return strings.TrimSpace(string(out))
	}
	container := docker("run", "-d", "-p", "127.0.0.1::8443", "-v", folder+":/opt/keycloak/data/import:ro", keycloakImage, "start-dev", "--import-realm",
		"--https-certificate-file=/opt/keycloak/data/import/tls.crt", "--https-certificate-key-file=/opt/keycloak/data/import/tls.key")
	t.Cleanup(func() {
		if t.Failed() {
			if log, err := exec.Command("docker", "logs", "--tail", "60", container).CombinedOutput(); err == nil {
				t.Logf("Keycloak says:\n%s", log)
			}
		}
		if err := exec.Command("docker", "rm", "-f", "-v", container).Run(); err != nil {
			t.Error(err)
		}
	})
	issuer := "https://" + strings.Fields(docker("port", container, "8443/tcp"))[0] + "/realms/example"
	for end := time.Now().Add(3 * time.Minute); ; time.Sleep(time.Second) {
		answer, err := c.Outside.Get(issuer + "/.well-known/openid-configuration")
		if err == nil {
			_ = answer.Body.Close()
			if answer.StatusCode == http.StatusOK {
				return issuer
			}
			err = errors.New(answer.Status)
		}
		if time.Now().After(end) {
			t.Fatalf("Keycloak did not start: %v", err)
		}
	}
}

// visitor is a browser that fills in the form of Keycloak.
type visitor struct {
	*company
	http  http.Client
	asked int
}

func (c *company) visitor() *visitor {
	jar, err := cookiejar.New(nil)
	if err != nil {
		c.Fatal(err)
	}
	v := &visitor{company: c}
	v.http = http.Client{Transport: c.Outside.Transport, Jar: jar, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(r.URL.String(), c.URL) {
			return http.ErrUseLastResponse // there is no Taskpro at this address
		}
		return nil
	}}
	return v
}

var formOfKeycloak = regexp.MustCompile(`<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`)

// signIn gives what Keycloak says to Taskpro in the end.
func (v *visitor) signIn(address, name string) url.Values {
	v.Helper()
	answer, err := v.http.Get(address)
	for range 3 {
		if err != nil {
			v.Fatal(err)
		}
		content, readErr := io.ReadAll(answer.Body)
		_ = answer.Body.Close()
		if readErr != nil {
			v.Fatal(readErr)
		}
		if to, err := answer.Location(); err == nil {
			return to.Query()
		}
		form := formOfKeycloak.FindSubmatch(content)
		if form == nil {
			v.Fatalf("%s %s shows no form to sign in:\n%s", answer.Status, answer.Request.URL.Path, content)
		}
		v.asked++
		answer, err = v.http.PostForm(html.UnescapeString(string(form[1])), url.Values{"username": {name}, "password": {password}})
	}
	v.Fatalf("Keycloak does not let %s in", name)
	return nil
}
