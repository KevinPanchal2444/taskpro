package identity

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

const (
	// TripLength is how long somebody may take at the provider.
	TripLength     = 10 * time.Minute
	providerLength = 7 * 24 * time.Hour // of a session, so that somebody who has lost the account there is out after a week
	askLength      = 10 * time.Second   // for everything that one request asks a provider
	longestAnswer  = 1 << 20
	longestTarget  = 2000

	// ReturnPath is the address at which a provider sends people back.
	ReturnPath = "/api/v1/auth/oidc/callback"

	google = "https://accounts.google.com"
)

// Why somebody goes to a provider.
const (
	ToSignIn  = "sign_in"
	ToConnect = "connect" // the account there with the one that is signed in here
	ToConfirm = "confirm" // that it is really them, in place of the password
)

// SignOnFault is a sign-in through a provider that did not work. Code is for the person, and why for the log: it names
// nobody.
type SignOnFault struct{ Code, Why string }

func (f SignOnFault) Error() string { return f.Code + ": " + f.Why }

// trip is what must survive the way to the provider and back. The browser keeps it, sealed.
type trip struct {
	Provider uuid.UUID
	Purpose  string
	Session  uuid.UUID // that began it; not for ToSignIn
	To       string
	State    string
	Nonce    string
	Verifier string
	Ends     time.Time
}

const tripPlace = "cookie: sign-on"

// claims are what a provider says about somebody.
type claims struct {
	Email    string   `json:"email"`
	Verified yes      `json:"email_verified"`
	Name     string   `json:"name"`
	Hosted   string   `json:"hd"`  // only Google: the organisation that the account belongs to
	Party    string   `json:"azp"` // whom the token is for, if it names several
	SignedIn *float64 `json:"auth_time"`
}

// yes is true only for true. Some providers write it as a text.
type yes bool

func (y *yes) UnmarshalJSON(b []byte) error {
	*y = string(b) == "true" || string(b) == `"true"`
	return nil
}

// small ends an answer that is too long. The libraries would take all of it into memory.
type small struct{ http.RoundTripper }

func (s small) RoundTrip(r *http.Request) (*http.Response, error) {
	a, err := s.RoundTripper.RoundTrip(r)
	if err == nil {
		a.Body = struct {
			io.Reader
			io.Closer
		}{io.LimitReader(a.Body, longestAnswer), a.Body}
	}
	return a, err
}

// outside is a context for asking a provider. At most 16 ask at once: a provider that does not answer must not take the
// places of those who sign in with a password.
func (a *Accounts) outside(ctx context.Context) (context.Context, func(), error) {
	select {
	case a.asking <- struct{}{}:
	default:
		return nil, nil, db.ErrBusy
	}
	client := *a.Outside
	client.Transport = small{client.Transport}
	ctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, &client), askLength)
	return ctx, func() { cancel(); <-a.asking }, nil
}

// connection is a provider as its own description says.
type connection struct {
	*oidc.Provider
	oauth2.Config
}

// connect reads the description of a provider.
// shortcut: for each sign-in anew, which costs two more requests; keep it for some minutes if providers are far away.
func (a *Accounts) connect(ctx context.Context, p gen.AuthIdentityProvider) (c connection, err error) {
	if c.Provider, err = oidc.NewProvider(ctx, p.Issuer); err != nil {
		return c, err
	}
	var says struct {
		Ways []string `json:"token_endpoint_auth_methods_supported"`
		Keys string   `json:"jwks_uri"`
	}
	if err := c.Claims(&says); err != nil {
		return c, err
	}
	c.Config = oauth2.Config{ClientID: p.ClientID, Endpoint: c.Provider.Endpoint(), RedirectURL: a.URL + ReturnPath, Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}
	c.Config.Endpoint.AuthStyle = oauth2.AuthStyleInHeader // what counts if the description says nothing
	if len(says.Ways) > 0 && !slices.Contains(says.Ways, "client_secret_basic") {
		c.Config.Endpoint.AuthStyle = oauth2.AuthStyleInParams
	}
	addresses := []string{c.Config.Endpoint.AuthURL, c.Config.Endpoint.TokenURL, says.Keys}
	if more := c.UserInfoEndpoint(); more != "" {
		addresses = append(addresses, more)
	}
	for _, address := range addresses {
		if u, err := url.Parse(address); err != nil || u.Scheme != "https" || u.Host == "" {
			return c, errors.New("the provider names an address without https")
		}
	}
	c.ClientSecret, err = crypto.Unseal(a.secretKey, ProviderPlace(p), p.ClientSecretSealed)
	return c, err
}

// SignOn begins a sign-in through a provider: the browser goes to address and keeps the cookie. session is nil if nobody
// is signed in. to is the page on which it ends.
func (a *Accounts) SignOn(ctx context.Context, provider uuid.UUID, purpose string, session *Session, to string) (address, cookie string, err error) {
	t := trip{Provider: provider, Purpose: purpose, To: localPath(to), State: newToken(), Nonce: newToken(), Verifier: oauth2.GenerateVerifier(), Ends: a.now().Add(TripLength)}
	if purpose != ToSignIn {
		if session == nil {
			return "", "", ErrRefused
		}
		t.Session = session.ID
	}
	if purpose == ToConnect {
		if err := a.Confirmed(*session); err != nil {
			return "", "", err
		}
	}
	p, err := a.provider(ctx, provider)
	if err != nil {
		return "", "", err
	}
	if !p.Enabled {
		return "", "", access.ErrHidden
	}
	ctx, done, err := a.outside(ctx)
	if err != nil {
		return "", "", err
	}
	defer done()
	c, err := a.connect(ctx, p)
	if err != nil {
		return "", "", Invalid{{"provider", "unreachable", p.Name + " does not answer as it should. Try again later, or sign in with your password"}}
	}
	options := []oauth2.AuthCodeOption{oidc.Nonce(t.Nonce), oauth2.S256ChallengeOption(t.Verifier)}
	if purpose == ToConfirm {
		ask := "login"
		if p.Issuer == google {
			ask = "select_account" // it knows no other way to stop and ask
		}
		options = append(options, oauth2.SetAuthURLParam("prompt", ask), oauth2.SetAuthURLParam("max_age", "0"))
	}
	text, err := json.Marshal(t)
	if err != nil {
		return "", "", err
	}
	sealed, err := crypto.Seal(a.secretKey, tripPlace, string(text))
	return c.AuthCodeURL(t.State, options...), base64.RawURLEncoding.EncodeToString(sealed), err
}

// localPath lets nobody use the sign-in to send people to another website.
func localPath(to string) string {
	u, err := url.Parse(to)
	if err != nil || len(to) > longestTarget || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.Contains(to, `\`) {
		return "/"
	}
	return to
}

// SignedOn is how a sign-in through a provider ended.
type SignedOn struct {
	To      string
	Purpose string // empty if the cookie told nothing
	Token   string // for the cookie of the session; empty: it stays as it is
}

// Return ends a sign-in with what the browser brings back. join makes somebody new a member of a workspace, in the same
// transaction. If it did not work, the error is a SignOnFault, or another one that has a meaning of its own.
func (a *Accounts) Return(ctx context.Context, c Client, cookie string, answer url.Values, join func(tx *db.Tx, workspace, user uuid.UUID) error) (SignedOn, error) {
	t, err := a.openTrip(cookie)
	if err != nil {
		return SignedOn{}, err
	}
	out := SignedOn{To: t.To, Purpose: t.Purpose}
	if subtle.ConstantTimeCompare([]byte(t.State), []byte(answer.Get("state"))) != 1 {
		return out, SignOnFault{"again", "the answer belongs to another sign-in"}
	}
	var session *Session
	if t.Purpose != ToSignIn {
		s, err := a.Session(ctx, c.Token)
		if err != nil && !errors.Is(err, ErrRefused) {
			return out, err
		}
		if err != nil || s.ID != t.Session {
			return out, SignOnFault{"again", "another session is signed in here by now"}
		}
		session = &s
	}
	p, err := a.provider(ctx, t.Provider)
	if errors.Is(err, access.ErrHidden) || err == nil && !p.Enabled {
		return out, SignOnFault{"again", "the provider was switched off"}
	}
	if err != nil {
		return out, err
	}
	if fault := answer.Get("error"); fault != "" {
		return out, SignOnFault{"refused", "the provider said " + known(fault)}
	}
	if from := answer.Get("iss"); from != "" && from != p.Issuer {
		return out, SignOnFault{"invalid", "the answer comes from another provider"}
	}
	subject, says, err := a.redeem(ctx, p, t, answer.Get("code"))
	if err != nil {
		return out, err
	}
	now := a.now()
	err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
		if p, err = tx.LockProvider(ctx, p.ID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return SignOnFault{"again", "the provider was switched off"}
			}
			return err
		}
		switch t.Purpose {
		case ToConnect:
			return a.connectTo(ctx, tx, c, now, p, subject, *session)
		case ToConfirm:
			out.Token, err = a.confirmWith(ctx, tx, c, now, p, subject, says, *session)
			return err
		}
		user, kind, err := a.personOf(ctx, tx, c, now, p, subject, says, join)
		if err != nil {
			return err
		}
		out.Token, err = startThrough(ctx, tx, c, now, user, kind)
		return err
	})
	return out, err
}

// known passes on only what the standard names, because the text comes from the address.
func known(fault string) string {
	if slices.Contains([]string{"access_denied", "invalid_request", "unauthorized_client", "unsupported_response_type", "invalid_scope", "server_error",
		"temporarily_unavailable", "interaction_required", "login_required", "account_selection_required", "consent_required"}, fault) {
		return fault
	}
	return "something that the standard does not know"
}

func (a *Accounts) openTrip(cookie string) (t trip, err error) {
	old := SignOnFault{"again", "no sign-in was begun in this browser, or too long ago"}
	sealed, err := base64.RawURLEncoding.DecodeString(cookie)
	if err != nil {
		return t, old
	}
	text, err := crypto.Unseal(a.secretKey, tripPlace, sealed)
	if errors.Is(err, crypto.ErrSealed) {
		return t, old
	}
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal([]byte(text), &t); err != nil {
		return t, err
	}
	if !a.now().Before(t.Ends) {
		return trip{}, old
	}
	return t, nil
}

// redeem exchanges the code and checks everything that the provider has signed. subject is its own number for the person.
func (a *Accounts) redeem(ctx context.Context, p gen.AuthIdentityProvider, t trip, code string) (subject string, says claims, err error) {
	ctx, done, err := a.outside(ctx)
	if err != nil {
		return "", says, err
	}
	defer done()
	c, err := a.connect(ctx, p)
	if err != nil {
		return "", says, SignOnFault{"unreachable", "its description: " + reason(err)}
	}
	token, err := c.Exchange(ctx, code, oauth2.VerifierOption(t.Verifier))
	if err != nil {
		if said, ok := errors.AsType[*oauth2.RetrieveError](err); ok {
			return "", says, SignOnFault{"invalid", fmt.Sprintf("the provider refused the code with %d %s", said.Response.StatusCode, tokenFault(said.ErrorCode))}
		}
		return "", says, SignOnFault{"unreachable", "the exchange of the code: " + reason(err)}
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := c.VerifierContext(ctx, &oidc.Config{ClientID: p.ClientID, Now: a.now}).Verify(ctx, raw)
	if err != nil {
		return "", says, SignOnFault{"invalid", "what the provider signed is not valid: " + signature(err)}
	}
	if subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(t.Nonce)) != 1 {
		return "", says, SignOnFault{"invalid", "the provider signed it for another sign-in"}
	}
	if err := id.Claims(&says); err != nil || id.Subject == "" || len(id.Subject) > 255 {
		return "", says, SignOnFault{"invalid", "the provider did not say who it is"}
	}
	if (says.Party != "" || len(id.Audience) > 1) && says.Party != p.ClientID {
		return "", says, SignOnFault{"invalid", "the provider signed it for another program"}
	}
	if says.Email == "" && c.UserInfoEndpoint() != "" {
		// Some leave the address out of what they sign and tell it only here.
		if more, err := c.UserInfo(ctx, oauth2.StaticTokenSource(token)); err == nil && more.Subject == id.Subject {
			signed := says.SignedIn
			if err := more.Claims(&says); err != nil {
				return "", says, SignOnFault{"invalid", "the provider did not say who it is"}
			}
			says.SignedIn = signed
		}
	}
	return id.Subject, says, nil
}

// signature says what is wrong with a token. The library names nothing of a person in these texts.
func signature(err error) string {
	if problem, _ := why(err); problem != "no_description" {
		return problem
	}
	text, _, _ := strings.Cut(err.Error(), ", expected")
	return text[:min(len(text), 200)]
}

// tokenFault passes on only what the standard names.
func tokenFault(code string) string {
	if slices.Contains([]string{"invalid_request", "invalid_client", "invalid_grant", "unauthorized_client", "unsupported_grant_type", "invalid_scope"}, code) {
		return code
	}
	return "and no reason that the standard knows"
}

// vouched tells whether an address that a provider names certainly belongs to the person. Otherwise somebody could write
// the address of a colleague into an account there and be let in here as that colleague.
func vouched(p gen.AuthIdentityProvider, says claims, email string) bool {
	// The signs for Kelvin and for the Turkish İ are other letters, but become k and i in small letters.
	if strings.ContainsAny(says.Email, "\u212a\u0130") || !isAddress(email) || !slices.Contains(p.EmailDomains, domainOf(email)) {
		return false
	}
	if p.Issuer == google {
		// Anybody can have an account there with any address, and keeps it after leaving the organisation. Only an account
		// of the organisation itself names it.
		return bool(says.Verified) && slices.Contains(p.EmailDomains, normalDomain(says.Hosted))
	}
	return bool(says.Verified) || p.VouchesForAddresses
}

func domainOf(email string) string { return email[strings.LastIndex(email, "@")+1:] }

// personOf finds out whose account it is, or makes one. The rules are the heart of it, and their order counts.
func (a *Accounts) personOf(ctx context.Context, tx *db.Tx, c Client, now time.Time, p gen.AuthIdentityProvider, subject string, says claims,
	join func(tx *db.Tx, workspace, user uuid.UUID) error) (user uuid.UUID, kind string, err error) {
	// First: an account there that was connected belongs to its person, whatever address it has by now.
	who, err := tx.PersonOfIdentity(ctx, gen.PersonOfIdentityParams{ProviderID: p.ID, Subject: subject})
	if err == nil {
		if who.Off {
			return user, "", SignOnFault{"unknown", "the account here is deactivated"}
		}
		// The person first, as in Disconnect. Otherwise the two could wait for each other.
		if _, err := tx.LockPerson(ctx, who.ID); err != nil {
			return user, "", err
		}
		n, err := tx.UseIdentity(ctx, gen.UseIdentityParams{ProviderID: p.ID, Subject: subject, Now: &now})
		if err == nil && n == 0 {
			err = SignOnFault{"again", "it was disconnected at the same moment"}
		}
		return who.ID, "sign_in_provider", err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return user, "", err
	}
	email := normal(says.Email)
	if !vouched(p, says, email) {
		return user, "", SignOnFault{"unknown", "the address is not confirmed by the provider, or of a domain that is not in its list"}
	}
	// Before the person, as when somebody accepts an invitation. Otherwise the two could wait for each other.
	if p.CreatesAccounts && p.DefaultWorkspaceID != nil {
		if err := tx.LockWorkspaceToJoin(ctx, *p.DefaultWorkspaceID); err != nil {
			return user, "", err
		}
	}
	// Second: the one with the same address.
	there, err := tx.PersonToConnect(ctx, email)
	if err == nil {
		connected, err := tx.IsConnected(ctx, gen.IsConnectedParams{ProviderID: p.ID, UserID: there.ID})
		if err != nil {
			return user, "", err
		}
		switch {
		case there.Off:
			return user, "", SignOnFault{"unknown", "the account here is deactivated"}
		case there.IsInstanceAdmin:
			return user, "", SignOnFault{"unknown", "the account here belongs to an instance administrator, who has to connect it"}
		case connected:
			// The address may have gone to somebody else there.
			return user, "", SignOnFault{"unknown", "the account here is connected with another account of this provider"}
		}
		// An administrator could add a provider that says whatever they want. So nobody else connects an account whose
		// person can still sign in, or could before an administrator has switched passwords off.
		other, err := tx.HasOtherWay(ctx, gen.HasOtherWayParams{ProviderID: p.ID, UserID: there.ID})
		if err != nil {
			return user, "", err
		}
		stopped, err := tx.WasPasswordStopped(ctx, there.ID)
		if err != nil {
			return user, "", err
		}
		if other || stopped || there.HasPassword {
			return user, "", SignOnFault{"unknown", "the account here has another way to sign in, so its person has to connect it"}
		}
		if err := addIdentity(ctx, tx, p.ID, subject, there.ID, now); err != nil {
			return user, "", err
		}
		if err := record(ctx, tx, c, now, "provider_connected", &there.ID, nil); err != nil {
			return user, "", err
		}
		return there.ID, "sign_in_provider", tx.Queue(ctx, mail.Job{Mail: mail.ProviderConnected, ID: there.ID})
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return user, "", err
	}
	// Third: a new one.
	if !p.CreatesAccounts {
		return user, "", SignOnFault{"unknown", "nobody here has the address, and the provider may not create accounts"}
	}
	name := strings.TrimSpace(says.Name)
	var faults Invalid
	if faults.CheckName("name", name, longestName); faults != nil {
		name, _, _ = strings.Cut(email, "@")
		name = name[:min(len(name), longestName)]
	}
	user, err = tx.AddUserOfProvider(ctx, gen.AddUserOfProviderParams{Email: email, Name: name, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return user, "", SignOnFault{"again", "somebody made an account with this address at the same moment"}
	}
	if err != nil {
		return user, "", err
	}
	if err := addIdentity(ctx, tx, p.ID, subject, user, now); err != nil {
		return user, "", err
	}
	if p.DefaultWorkspaceID != nil {
		there, err := tx.WorkspaceExists(ctx, *p.DefaultWorkspaceID)
		if err == nil && there {
			err = join(tx, *p.DefaultWorkspaceID, user)
		}
		if err != nil {
			return user, "", err
		}
	}
	return user, "account_created", nil
}

func addIdentity(ctx context.Context, tx *db.Tx, provider uuid.UUID, subject string, user uuid.UUID, now time.Time) error {
	n, err := tx.AddIdentity(ctx, gen.AddIdentityParams{ProviderID: provider, Subject: subject, UserID: user, Now: &now})
	if err == nil && n == 0 {
		err = SignOnFault{"again", "the same account was connected at the same moment"}
	}
	return err
}

// connectTo connects an account of a provider with the one that is signed in. An older one of the same provider, which was
// perhaps deleted there, goes.
func (a *Accounts) connectTo(ctx context.Context, tx *db.Tx, c Client, now time.Time, p gen.AuthIdentityProvider, subject string, s Session) error {
	if _, err := tx.LockPerson(ctx, s.UserID); err != nil {
		return err
	}
	// Somebody who was thrown out a moment ago must not leave a way in.
	if alive, err := tx.SessionAlive(ctx, s.ID); err != nil {
		return err
	} else if !alive {
		return SignOnFault{"again", "the session has ended"}
	}
	who, err := tx.PersonOfIdentity(ctx, gen.PersonOfIdentityParams{ProviderID: p.ID, Subject: subject})
	if err == nil {
		if who.ID != s.UserID {
			return SignOnFault{"taken", "the account of the provider is connected with another account here"}
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	older, err := tx.RemoveIdentity(ctx, gen.RemoveIdentityParams{ProviderID: p.ID, UserID: s.UserID})
	if err != nil {
		return err
	}
	if older > 0 { // as in Disconnect
		if err := tx.EndProviderSessions(ctx, gen.EndProviderSessionsParams{UserID: s.UserID, Keep: s.ID, Now: &now}); err != nil {
			return err
		}
	}
	if err := addIdentity(ctx, tx, p.ID, subject, s.UserID, now); err != nil {
		return err
	}
	if err := record(ctx, tx, c, now, "provider_connected", &s.UserID, nil); err != nil {
		return err
	}
	return tx.Queue(ctx, mail.Job{Mail: mail.ProviderConnected, ID: s.UserID})
}

// confirmWith does with a fresh sign-in at the provider what Confirm does with the password.
func (a *Accounts) confirmWith(ctx context.Context, tx *db.Tx, c Client, now time.Time, p gen.AuthIdentityProvider, subject string, says claims, s Session) (string, error) {
	who, err := tx.PersonOfIdentity(ctx, gen.PersonOfIdentityParams{ProviderID: p.ID, Subject: subject})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if err != nil || who.ID != s.UserID {
		return "", SignOnFault{"other_person", "somebody else signed in at the provider"}
	}
	// Whoever sits at the browser can take out of the address that the provider shall ask. So it must say when it did.
	// Google says it only to those who set that up there. It asks for no password anyway, so nothing is lost.
	if says.SignedIn == nil && p.Issuer != google {
		return "", SignOnFault{"not_fresh", "the provider did not say when the person signed in there (auth_time)"}
	}
	if says.SignedIn != nil && now.Sub(time.Unix(int64(*says.SignedIn), 0)) > confirmLength {
		return "", SignOnFault{"not_fresh", "the provider did not ask the person to sign in again"}
	}
	token, err := renew(ctx, tx, c, now, s)
	if errors.Is(err, ErrRefused) {
		err = SignOnFault{"again", "the session has ended"}
	}
	return token, err
}

// startThrough begins a session for somebody for whom a provider speaks.
func startThrough(ctx context.Context, tx *db.Tx, c Client, now time.Time, user uuid.UUID, kind string) (string, error) {
	token, agent := newToken(), c.agent()
	session, err := tx.StartProviderSession(ctx, gen.StartProviderSessionParams{TokenHash: hash(token), Now: now, ExpiresAt: now.Add(providerLength),
		Ip: c.ip(), UserAgent: agent, DeviceName: Device(agent), UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", SignOnFault{"unknown", "the account here is deactivated"}
	}
	if err != nil {
		return "", err
	}
	if c.Token != "" {
		if err := tx.EndSessionOfToken(ctx, gen.EndSessionOfTokenParams{TokenHash: hash(c.Token), Now: &now}); err != nil {
			return "", err
		}
	}
	return token, record(ctx, tx, c, now, kind, &user, &session)
}

// Identities lists the providers, and with which of them somebody is connected.
func (a *Accounts) Identities(ctx context.Context, user uuid.UUID) (list []gen.IdentitiesOfRow, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		list, err = q.IdentitiesOf(ctx, user)
		return err
	})
	return list, err
}

// Disconnect takes a provider from the account, unless nobody could sign in to it any more.
func (a *Accounts) Disconnect(ctx context.Context, c Client, s Session, provider uuid.UUID) error {
	if err := a.Confirmed(s); err != nil {
		return err
	}
	now := a.now()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		if _, err := tx.LockPerson(ctx, s.UserID); err != nil { // two at once must not take the last two
			return err
		}
		other, err := tx.HasOtherWay(ctx, gen.HasOtherWayParams{ProviderID: provider, UserID: s.UserID})
		if err != nil {
			return err
		}
		n, err := tx.RemoveIdentity(ctx, gen.RemoveIdentityParams{ProviderID: provider, UserID: s.UserID})
		if err != nil {
			return err
		}
		if n == 0 {
			return access.ErrHidden
		}
		if !other {
			return Invalid{{"provider", "last", "This is the only way to sign in to your account. Set a password first, with “Forgot password”"}}
		}
		// Perhaps somebody else had connected it, and is signed in through it.
		if err := tx.EndProviderSessions(ctx, gen.EndProviderSessionsParams{UserID: s.UserID, Keep: s.ID, Now: &now}); err != nil {
			return err
		}
		return record(ctx, tx, c, now, "provider_disconnected", &s.UserID, nil)
	})
}
