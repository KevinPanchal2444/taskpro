package main

import (
	"cmp"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
)

const (
	tokenAddress = "https://oauth2.googleapis.com/token" // #nosec G101 -- a public address, no secret
	googleTime   = 10 * time.Second                      // for one request to Google
	keptFor      = 24 * time.Hour                        // how long Google and Apple keep a message for a phone that is off
)

// google sends messages through Firebase Cloud Messaging, HTTP v1.
type google struct {
	client  http.Client
	address string
	email   string
	key     *rsa.PrivateKey

	fetching singleflight.Group
	mu       sync.Mutex
	access   string
	until    time.Time
}

func newGoogle(account []byte, transport http.RoundTripper) (*google, error) {
	var file struct {
		Project string `json:"project_id"`
		Email   string `json:"client_email"`
		Key     string `json:"private_key"`
	}
	bad := errors.New("the service-account file from Firebase cannot be read") // without details, it holds a secret
	if err := json.Unmarshal(account, &file); err != nil || file.Project == "" || file.Email == "" {
		return nil, bad
	}
	block, _ := pem.Decode([]byte(file.Key))
	if block == nil {
		return nil, bad
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, isRSA := parsed.(*rsa.PrivateKey)
	if err != nil || !isRSA {
		return nil, bad
	}
	return &google{
		client: http.Client{Transport: transport, Timeout: googleTime,
			// Google answers directly. Following a redirect would carry the message elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		address: "https://fcm.googleapis.com/v1/projects/" + url.PathEscape(file.Project) + "/messages:send",
		email:   file.Email,
		key:     key,
	}, nil
}

// The complete messages, so that everybody can see what Google gets. Apple gets the part under "payload".
const (
	androidMessage = `{"message":{"token":%s,"data":{"notification_id":"%s"},"android":{"priority":"HIGH","ttl":"%ds"}}}`
	iosMessage     = `{"message":{"token":%s,"apns":{"headers":{"apns-push-type":"alert","apns-priority":"10","apns-expiration":"%d"},` +
		`"payload":{"aps":{"alert":{"body":"There is something new in Taskpro"},"mutable-content":1},"notification_id":"%s"}}}}`
)

func message(d device, notification uuid.UUID, now time.Time) (string, error) {
	id, err := json.Marshal(d.id)
	if d.system == "ios" {
		return fmt.Sprintf(iosMessage, id, now.Add(keptFor).Unix(), notification), err
	}
	return fmt.Sprintf(androidMessage, id, notification, int(keptFor.Seconds())), err
}

func (g *google) send(ctx context.Context, token string, d device, notification uuid.UUID, now time.Time) outcome {
	text, err := message(d, notification, now)
	if err != nil {
		return outcome{later, "message cannot be written"}
	}
	status, body, err := g.post(ctx, g.address, "application/json", "Bearer "+token, text)
	if status == http.StatusOK { // also when the rest of the answer got lost: the message is on its way
		return outcome{result: sent}
	}
	if err != nil {
		return outcome{later, "google: " + kind(err)}
	}
	if status == http.StatusUnauthorized {
		g.drop(token)
	}
	var fault struct {
		Error struct {
			Details []struct {
				Code string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	var code string
	if json.Unmarshal(body, &fault) == nil { // a proxy in between may answer with something else
		for _, detail := range fault.Error.Details {
			code = cmp.Or(code, detail.Code)
		}
	}
	// Only this code means that the device is gone. A 404 alone can also be a wrong project.
	if code == "UNREGISTERED" {
		return outcome{result: unknown}
	}
	return outcome{later, fmt.Sprintf("google: %d %.40q", status, code)}
}

// token answers the access token, or the kind of fault. It is asked for once, however many requests wait for it, and
// a request that is cancelled does not take it away from the others.
func (g *google) token(ctx context.Context) (token, fault string) {
	g.mu.Lock()
	token, until := g.access, g.until
	g.mu.Unlock()
	if time.Now().Before(until) {
		return token, ""
	}
	select {
	case <-ctx.Done():
		return "", "google token: " + kind(ctx.Err())
	case result := <-g.fetching.DoChan("", func() (any, error) { return g.fetchToken(), nil }):
		answer := result.Val.([2]string)
		return answer[0], answer[1]
	}
}

// drop forgets a token that Google refused, so that the next request fetches a new one. A newer one stays.
func (g *google) drop(refused string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.access == refused {
		g.until = time.Time{}
	}
}

func (g *google) fetchToken() [2]string {
	now := time.Now()
	// The one before may have ended between the look at the kept token and this call.
	g.mu.Lock()
	kept, until := g.access, g.until
	g.mu.Unlock()
	if now.Before(until) {
		return [2]string{kept, ""}
	}
	assertion, err := g.assertion(now)
	if err != nil {
		return [2]string{"", "google token: cannot sign"}
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	status, body, err := g.post(context.Background(), tokenAddress, "application/x-www-form-urlencoded", "", form.Encode())
	if err != nil {
		return [2]string{"", "google token: " + kind(err)}
	}
	var in struct {
		Access  string `json:"access_token"`
		Seconds int    `json:"expires_in"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(body, &in); err != nil || status != http.StatusOK || in.Access == "" {
		return [2]string{"", fmt.Sprintf("google token: %d %.40q", status, in.Error)}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	// Five minutes early, so that it does not end in the middle of a request.
	g.access, g.until = in.Access, now.Add(time.Duration(in.Seconds)*time.Second-5*time.Minute)
	return [2]string{in.Access, ""}
}

// assertion is a JWT that proves to Google that we hold the key of the service account.
func (g *google) assertion(now time.Time) (string, error) {
	claims, err := json.Marshal(struct {
		Issuer   string `json:"iss"`
		Scope    string `json:"scope"`
		Audience string `json:"aud"`
		Issued   int64  `json:"iat"`
		Expires  int64  `json:"exp"`
	}{g.email, "https://www.googleapis.com/auth/firebase.messaging", tokenAddress, now.Unix(), now.Add(time.Hour).Unix()})
	if err != nil {
		return "", err
	}
	text := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(text))
	signature, err := rsa.SignPKCS1v15(nil, g.key, crypto.SHA256, sum[:])
	return text + "." + base64.RawURLEncoding.EncodeToString(signature), err
}

func (g *google) post(ctx context.Context, address, contentType, authorization, body string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "taskpro-relay")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	res, err := g.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	return res.StatusCode, answer, err
}
