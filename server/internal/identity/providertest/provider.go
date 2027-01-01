// Package providertest pretends to be a provider of single sign-on, and can lie in all the ways that a test needs.
package providertest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// What an administrator copies from the provider.
const (
	ClientID = "taskpro"
	Secret   = "a secret of the provider"
)

// Provider signs everybody in who comes, as the person in Says.
type Provider struct {
	*httptest.Server
	Mu       sync.Mutex
	Says     map[string]any                   // the claims about whoever signs in
	Told     map[string]any                   // what only the address for more about the person says
	Tamper   func(claims map[string]any)      // changes what is signed, just before
	Describe func(description map[string]any) // changes the description
	Forge    bool                             // signs with a key that the provider does not publish
	Down     bool
	Asked    url.Values // with which the last one came to sign in

	key, other *rsa.PrivateKey
	codes      map[string]url.Values
}

// New starts one. Its name for the certificate is that of the computer itself.
func New(t *testing.T) *Provider {
	t.Helper()
	p := &Provider{Says: map[string]any{"sub": "1", "email": "ann@example.com", "email_verified": true, "name": "Ann"}, codes: map[string]url.Values{}}
	for _, key := range []**rsa.PrivateKey{&p.key, &p.other} {
		var err error
		if *key, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
			t.Fatal(err)
		}
	}
	p.Server = httptest.NewTLSServer(p)
	t.Cleanup(p.Close)
	return p
}

func (p *Provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.Mu.Lock()
	defer p.Mu.Unlock()
	if p.Down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	say := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		d := map[string]any{"issuer": p.URL, "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token", "jwks_uri": p.URL + "/keys",
			"userinfo_endpoint": p.URL + "/me", "id_token_signing_alg_values_supported": []string{"RS256"}}
		if p.Describe != nil {
			p.Describe(d)
		}
		say(200, d)
	case "/keys":
		say(200, map[string]any{"keys": []any{map[string]any{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "1",
			"n": encode(p.key.N.Bytes()), "e": encode(big.NewInt(int64(p.key.E)).Bytes())}}})
	case "/authorize":
		q := r.URL.Query()
		p.Asked = q
		code := rand.Text()
		p.codes[code] = q
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {code}, "state": {q.Get("state")}, "iss": {p.URL}, "session_state": {"x"}}.Encode(), http.StatusFound) // #nosec G710 -- only tests call it, and it sends them where they want
	case "/token":
		id, secret, _ := r.BasicAuth()
		if id == "" {
			id, secret = r.FormValue("client_id"), r.FormValue("client_secret")
		}
		secret, _ = url.QueryUnescape(secret)
		if id != ClientID || secret != Secret {
			say(401, map[string]any{"error": "invalid_client"})
			return
		}
		q, ok := p.codes[r.FormValue("code")]
		delete(p.codes, r.FormValue("code"))
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if !ok || q.Get("code_challenge") != encode(sum[:]) || q.Get("code_challenge_method") != "S256" || r.FormValue("redirect_uri") != q.Get("redirect_uri") {
			say(400, map[string]any{"error": "invalid_grant"})
			return
		}
		say(200, map[string]any{"access_token": "for me", "token_type": "Bearer", "id_token": p.sign(q.Get("nonce"))})
	case "/me":
		if r.Header.Get("Authorization") != "Bearer for me" {
			say(401, nil)
			return
		}
		say(200, p.Told)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (p *Provider) sign(nonce string) string {
	now := time.Now()
	claims := map[string]any{"iss": p.URL, "aud": ClientID, "nonce": nonce, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "auth_time": now.Unix()}
	for name, value := range p.Says {
		claims[name] = value
	}
	if p.Tamper != nil {
		p.Tamper(claims)
	}
	key := p.key
	if p.Forge {
		key = p.other
	}
	text, _ := json.Marshal(claims)
	signed := encode([]byte(`{"alg":"RS256","kid":"1"}`)) + "." + encode(text)
	sum := sha256.Sum256([]byte(signed))
	signature, _ := rsa.SignPKCS1v15(nil, key, crypto.SHA256, sum[:])
	return signed + "." + encode(signature)
}

// Visit does what a browser does at the provider: it goes to the address and comes back with an answer.
func (p *Provider) Visit(t *testing.T, address string) url.Values {
	t.Helper()
	client := p.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	r, err := http.NewRequestWithContext(t.Context(), "GET", address, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Body.Close()
	_, answer, _ := strings.Cut(a.Header.Get("Location"), "?")
	q, err := url.ParseQuery(answer)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
