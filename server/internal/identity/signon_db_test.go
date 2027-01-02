package identity

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity/providertest"
)

const here = "192.0.2.1"

type company struct {
	*accounts
	at *providertest.Provider
	id uuid.UUID
}

// withProvider starts with Ann, who has a password, and a provider that is trusted for the addresses of example.com.
func withProvider(t *testing.T, name string) *company {
	c := &company{people(t, name), providertest.New(t), uuid.New()}
	c.clock = time.Now()
	c.Outside, c.URL = c.at.Client(), "https://tasks.example.com"
	c.id = c.anotherProvider(c.at)
	return c
}

// connected is for tests in which Ann has pressed "Connect" before.
func (c *company) connected() *company {
	c.exec("insert into auth.user_identities (provider_id, subject, user_id) values ($1, '1', $2)", c.id, c.user)
	return c
}

// administrator signs Ann in and lets her look after the server until the end is called. Otherwise she is an ordinary person,
// because a provider never opens the account of an administrator by itself.
func (c *company) administrator() (s Session, end func()) {
	c.Helper()
	c.exec("insert into auth.instance_settings default values on conflict do nothing")
	_, s = c.enter(here)
	c.exec("update auth.users set is_instance_admin = true where id = $1", s.UserID)
	return s, func() { c.exec("update auth.users set is_instance_admin = false where id = $1", s.UserID) }
}

func (c *company) anotherProvider(at *providertest.Provider) uuid.UUID {
	c.Helper()
	s, end := c.administrator()
	defer end()
	id, err := c.AddProvider(c.Context(), from(here), s, Provider{Name: "Example", Issuer: at.URL, ClientID: providertest.ClientID, ClientSecret: providertest.Secret, Domains: []string{" @Example.com"}, Enabled: true})
	if err != nil {
		c.Fatal(err)
	}
	return id
}

// through goes the whole way: to the provider, and back with what it says. token is the session of the browser before.
func (c *company) through(provider uuid.UUID, purpose, token string, change func(answer url.Values)) (SignedOn, error) {
	c.Helper()
	address, cookie := c.leave(provider, purpose, token)
	answer := c.at.Visit(c.T, address)
	if change != nil {
		change(answer)
	}
	return c.back(cookie, token, answer)
}

func (c *company) leave(provider uuid.UUID, purpose, token string) (address, cookie string) {
	c.Helper()
	var session *Session
	if token != "" {
		s := c.session(token)
		session = &s
	}
	address, cookie, err := c.SignOn(c.Context(), provider, purpose, session, "/w/example")
	if err != nil {
		c.Fatal(err)
	}
	return address, cookie
}

func (c *company) back(cookie, token string, answer url.Values) (SignedOn, error) {
	client := from(here)
	client.Token = token
	return c.Return(c.Context(), client, cookie, answer, func(tx *db.Tx, workspace, user uuid.UUID) error {
		return errors.New("there is no workspace to join")
	})
}

func (c *company) says(claims map[string]any) {
	c.at.Says = maps.Clone(c.at.Says)
	maps.Copy(c.at.Says, claims)
}

// ends compares how it ended: the address of whoever is signed in now, or the code of the fault.
func (c *company) ends(what string, done SignedOn, err error, want string) {
	c.Helper()
	var got string
	if fault, ok := errors.AsType[SignOnFault](err); ok {
		got = fault.Code
	} else if err != nil {
		got = err.Error()
	} else {
		got = c.session(done.Token).Email
	}
	if got != want {
		c.Errorf("%s: %s (%v), want %s", what, got, err, want)
	}
}

// Who may be let in as whom. Each line is a world of its own.
func TestWhoseAccountItIs(t *testing.T) {
	const bob, other, admin = "bob@example.com", "bob@other.test", "ann@example.com"
	c := withProvider(t, "whose")
	c.exec("update auth.users set is_instance_admin = true")
	nothing := func() {}
	set := func(what string) func() { return func() { c.exec("update auth.identity_providers set " + what) } }
	connected := func(subject string) func() {
		return func() {
			c.exec("insert into auth.user_identities (provider_id, subject, user_id) select $1, $2, id from auth.users where email = $3", c.id, subject, bob)
		}
	}
	for what, line := range map[string]struct {
		before func()
		claims map[string]any
		want   string
		people int // afterwards
		mails  int
	}{
		"1: connected before":                             {connected("7"), nil, bob, 2, 0},
		"1: connected, the address has changed":           {connected("7"), map[string]any{"email": "new@elsewhere.test", "email_verified": false}, bob, 2, 0},
		"1: connected, but deactivated here":              {func() { connected("7")(); c.exec("update auth.users set deactivated_at = now() where email = $1", bob) }, nil, "unknown", 2, 0},
		"2: the same confirmed address":                   {nothing, map[string]any{"email": "Bob@Example.com"}, bob, 2, 1},
		"2: confirmed, written as a text":                 {nothing, map[string]any{"email_verified": "true"}, bob, 2, 1},
		"2: not confirmed":                                {nothing, map[string]any{"email_verified": false}, "unknown", 2, 0},
		"2: nothing said about the address":               {nothing, map[string]any{"email_verified": nil}, "unknown", 2, 0},
		"2: nothing said, but the directory is ours":      {set("vouches_for_addresses = true"), map[string]any{"email_verified": nil}, bob, 2, 1},
		"2: no address":                                   {set("vouches_for_addresses = true"), map[string]any{"email": ""}, "unknown", 2, 0},
		"2: another domain":                               {set("vouches_for_addresses = true, creates_accounts = true"), map[string]any{"email": other}, "unknown", 3, 0},
		"2: two addresses in one":                         {set("vouches_for_addresses = true, creates_accounts = true"), map[string]any{"email": "x@other.test, bob@example.com"}, "unknown", 2, 0},
		"2: an instance administrator":                    {set("vouches_for_addresses = true, creates_accounts = true"), map[string]any{"email": admin}, "unknown", 2, 0},
		"2: deactivated here":                             {func() { c.exec("update auth.users set deactivated_at = now() where email = $1", bob) }, nil, "unknown", 2, 0},
		"2: the account there was deleted and made again": {connected("6"), nil, "unknown", 2, 0},
		"2: has a password":                               {func() { c.exec("update auth.users set password_hash = $2 where email = $1", bob, c.stored) }, nil, "unknown", 2, 0},
		"2: has a password, and passwords are switched off": {func() {
			c.exec("update auth.users set password_hash = $2 where email = $1", bob, c.stored)
			c.exec("insert into auth.instance_settings (password_sign_in) values (false) on conflict (only_row) do update set password_sign_in = false")
		}, nil, "unknown", 2, 0},
		"2: has a password that stopped working": {func() {
			c.exec("insert into auth.security_events (kind, user_id) select 'password_stopped', id from auth.users where email = $1", bob)
		}, nil, "unknown", 2, 0},
		"2: has a new password since, which does not count": {func() {
			c.exec("insert into auth.security_events (kind, user_id, created_at) select kind, id, now() - ago from auth.users, (values ('password_stopped', interval '2 days'), ('password_reset', interval '1 day')) v (kind, ago) where email = $1", bob)
		}, nil, bob, 2, 1},
		"3: somebody new":                           {set("creates_accounts = true"), map[string]any{"email": "eve@example.com", "name": " Eve "}, "eve@example.com", 3, 0},
		"3: somebody new without a name":            {set("creates_accounts = true"), map[string]any{"email": "eve@example.com", "name": "\u202e"}, "eve@example.com", 3, 0},
		"3: somebody new, not confirmed":            {set("creates_accounts = true"), map[string]any{"email": "eve@example.com", "email_verified": nil}, "unknown", 2, 0},
		"4: somebody new, but it makes no accounts": {nothing, map[string]any{"email": "eve@example.com"}, "unknown", 2, 0},
	} {
		c.exec("delete from auth.user_identities")
		c.exec("delete from auth.users where email <> $1", admin)
		c.exec("delete from river.river_job")
		c.exec("update auth.instance_settings set password_sign_in = true")
		c.exec("update auth.identity_providers set vouches_for_addresses = false, creates_accounts = false")
		c.add(bob, nil)
		if strings.Contains(what, "domain") {
			c.add(other, nil)
		}
		line.before()
		c.at.Says = map[string]any{"sub": "7", "email": bob, "email_verified": true, "name": "Bob"}
		c.says(line.claims)
		done, err := c.through(c.id, ToSignIn, "", nil)
		c.ends(what, done, err, line.want)
		if n := c.count("select count(*) from auth.users"); n != line.people {
			t.Errorf("%s: %d people", what, n)
		}
		if n := c.count("select count(*) from river.river_job where kind = 'send_mail' and args->>'mail' = 'provider_connected'"); n != line.mails {
			t.Errorf("%s: %d mails", what, n)
		}
		if line.want != "unknown" {
			if n := c.count("select count(*) from auth.sessions where through_sso and expires_at between $1::timestamptz + interval '7 days' - interval '1 minute' and $1::timestamptz + interval '7 days'", c.clock); n != 1 || done.To != "/w/example" {
				t.Errorf("%s: %d sessions that end after 7 days, and then to %q", what, n, done.To)
			}
			// From now on only the number counts.
			c.says(map[string]any{"email": "", "email_verified": false})
			done, err = c.through(c.id, ToSignIn, "", nil)
			c.ends(what+", the second time", done, err, line.want)
		}
	}

	// Another provider is connected by itself only if the person cannot sign in any more.
	second := c.anotherProvider(c.at)
	c.exec("delete from auth.users where email <> $1", admin)
	c.add(bob, nil)
	c.at.Says = map[string]any{"sub": "7", "email": bob, "email_verified": true}
	connected("7")()
	c.exec("update auth.identity_providers set email_domains = '{}' where id = $1", second)
	done, err := c.through(second, ToSignIn, "", nil)
	c.ends("another provider that is trusted for nothing", done, err, "unknown")
	c.exec("update auth.identity_providers set email_domains = '{example.com}' where id = $1", second)
	done, err = c.through(second, ToSignIn, "", nil)
	c.ends("another provider that is trusted", done, err, "unknown") // the person connects it, and nobody else
	c.exec("update auth.identity_providers set enabled = false where id = $1", c.id)
	done, err = c.through(second, ToSignIn, "", nil)
	c.ends("another provider that is trusted, and the first is off", done, err, bob)
	if n := c.count("select count(*) from auth.user_identities"); n != 2 {
		t.Errorf("%d connected accounts, want one of each provider", n)
	}
}

// Google gives an account to everybody, with every address. Only the name of the organisation tells who belongs to it.
func TestAddressesAtGoogle(t *testing.T) {
	p := Provider{Name: "Google", Issuer: google, ClientID: "x", ClientSecret: "x", Domains: []string{"example.com", "second.example"}}
	if err := errors.Join(p.check(), p.checkConnection()); err != nil {
		t.Fatal(err)
	}
	row := gen.AuthIdentityProvider{Issuer: p.Issuer, EmailDomains: p.Domains, VouchesForAddresses: true}
	for _, line := range []struct {
		says claims
		want bool
	}{
		{claims{Verified: true, Hosted: "example.com"}, true},
		{claims{Verified: true, Hosted: "second.example"}, true}, // its first domain
		{claims{Verified: true}, false},                          // somebody who has left, or anybody
		{claims{Verified: true, Hosted: "other.test"}, false},
		{claims{Hosted: "example.com"}, false},
	} {
		if got := vouched(row, line.says, "ann@example.com"); got != line.want {
			t.Errorf("%+v: %v", line.says, got)
		}
	}
}

func TestTamperedAnswers(t *testing.T) {
	c := withProvider(t, "tampered").connected()
	signed := func(change func(map[string]any)) func(url.Values) { return func(url.Values) { c.at.Tamper = change } }
	claim := func(name string, value any) func(url.Values) {
		return signed(func(m map[string]any) { m[name] = value })
	}
	for what, line := range map[string]struct {
		change func(url.Values)
		want   string
	}{
		"nothing": {func(url.Values) {}, "ann@example.com"},
		"for two, and for us": {signed(func(m map[string]any) {
			m["aud"], m["azp"] = []string{"other", providertest.ClientID}, providertest.ClientID
		}), "ann@example.com"},
		"another state":                 {func(q url.Values) { q.Set("state", "x") }, "again"},
		"no state":                      {func(q url.Values) { q.Del("state") }, "again"},
		"the provider refused":          {func(q url.Values) { q.Set("error", "access_denied") }, "refused"},
		"another code":                  {func(q url.Values) { q.Set("code", "x") }, "invalid"},
		"from another provider":         {func(q url.Values) { q.Set("iss", "https://evil.test") }, "invalid"},
		"another nonce":                 {claim("nonce", "x"), "invalid"},
		"no nonce":                      {claim("nonce", nil), "invalid"},
		"expired":                       {claim("exp", time.Now().Add(-time.Minute).Unix()), "invalid"},
		"signed for another program":    {claim("aud", "other"), "invalid"},
		"signed for another and for us": {claim("aud", []string{"other", providertest.ClientID}), "invalid"},
		"meant for another program":     {claim("azp", "other"), "invalid"},
		"signed by another directory":   {claim("iss", "https://evil.test"), "invalid"},
		"no person":                     {claim("sub", ""), "invalid"},
		"a foreign key":                 {func(url.Values) { c.at.Forge = true }, "invalid"},
		"the provider is down by now":   {func(url.Values) { c.at.Down = true }, "unreachable"},
		"more comes without https": {func(url.Values) {
			c.at.Describe = func(d map[string]any) { d["userinfo_endpoint"] = "http://more.test/" }
		}, "unreachable"},
		"its keys come without https":   {func(url.Values) { c.at.Describe = func(d map[string]any) { d["jwks_uri"] = "http://keys.test/" } }, "unreachable"},
		"its description was exchanged": {func(url.Values) { c.at.Describe = func(d map[string]any) { d["issuer"] = "https://evil.test" } }, "unreachable"},
		"no signature": {func(url.Values) {
			c.at.Describe = func(d map[string]any) { d["id_token_signing_alg_values_supported"] = []string{"none", "HS256"} }
			c.at.Forge = true
		}, "invalid"},
	} {
		c.at.Tamper, c.at.Forge, c.at.Down, c.at.Describe = nil, false, false, nil
		done, err := c.through(c.id, ToSignIn, "", line.change)
		c.ends(what, done, err, line.want)
	}
	c.at.Tamper, c.at.Forge, c.at.Down, c.at.Describe = nil, false, false, nil

	address, cookie := c.leave(c.id, ToSignIn, "")
	answer := c.at.Visit(t, address)
	for what, other := range map[string]string{"no cookie": "", "no cookie of ours": "AAAA", "a cookie that somebody has changed": strings.ToUpper(cookie)} {
		done, err := c.back(other, "", answer)
		c.ends(what, done, err, "again")
	}
	c.clock = c.clock.Add(TripLength)
	done, err := c.back(cookie, "", answer)
	c.ends("after ten minutes", done, err, "again")
	c.clock = c.clock.Add(-time.Second)
	claim("exp", c.clock.Add(time.Minute).Unix())(nil)
	done, err = c.back(cookie, "", answer)
	c.ends("a second before", done, err, "ann@example.com")
	done, err = c.back(cookie, "", answer)
	c.ends("the same answer once more", done, err, "invalid")

	address, cookie = c.leave(c.id, ToSignIn, "")
	c.exec("update auth.identity_providers set enabled = false")
	done, err = c.back(cookie, "", c.at.Visit(t, address))
	c.ends("the provider was switched off meanwhile", done, err, "again")
	if _, _, err := c.SignOn(t.Context(), c.id, ToSignIn, nil, "/"); !errors.Is(err, access.ErrHidden) {
		t.Errorf("a provider that is switched off: %v", err)
	}
}

func TestWhereASignInMayEnd(t *testing.T) {
	for to, want := range map[string]string{"/w/example?a=1#b": "/w/example?a=1#b", "/": "/", "": "/", "//evil.test": "/", `/\evil.test`: "/", "https://evil.test": "/", "javascript:x": "/", "w": "/",
		"/" + strings.Repeat("x", 2000): "/", "/a\nb": "/"} {
		if got := localPath(to); got != want {
			t.Errorf("%q: %q, want %q", to, got, want)
		}
	}
}

// Some providers leave the address out of what they sign, and tell it at an address of its own.
func TestMoreAboutThePerson(t *testing.T) {
	c := withProvider(t, "more_about")
	c.exec("update auth.users set password_hash = null") // otherwise only its person connects it
	c.at.Says = map[string]any{"sub": "7"}
	c.at.Told = map[string]any{"sub": "8", "email": "ann@example.com", "email_verified": true}
	done, err := c.through(c.id, ToSignIn, "", nil)
	c.ends("about somebody else", done, err, "unknown")
	c.at.Told["sub"] = "7"
	done, err = c.through(c.id, ToSignIn, "", nil)
	c.ends("about the person", done, err, "ann@example.com")
}

func TestConnecting(t *testing.T) {
	c := withProvider(t, "connecting")
	c.exec("update auth.users set is_instance_admin = true")
	c.add("bob@example.com", &c.stored)
	c.at.Says = map[string]any{"sub": "7"} // nothing about the address: whoever is signed in here knows whose it is
	token, s := c.enter(here)

	if _, err := c.through(c.id, ToConnect, token, nil); err != nil {
		t.Fatal(err)
	}
	done, err := c.through(c.id, ToSignIn, "", nil)
	c.ends("an administrator who has connected it", done, err, "ann@example.com")
	if _, err := c.through(c.id, ToConnect, token, nil); err != nil {
		t.Errorf("connecting it once more: %v", err)
	}
	// After the account there was deleted and made again, its person connects the new one, and the old one goes.
	c.says(map[string]any{"sub": "8"})
	if _, err := c.through(c.id, ToConnect, token, nil); err != nil {
		t.Errorf("connecting the new one: %v", err)
	}
	if n := c.count("select count(*) from auth.user_identities where subject = '8'") - c.count("select count(*) from auth.user_identities where subject = '7'"); n != 1 {
		t.Error("the old one still signs in")
	}

	bob, err := c.SignIn(t.Context(), from(here), "bob@example.com", password)
	bobs := bob.Token
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.through(c.id, ToConnect, bobs, nil)
	c.ends("one that belongs to somebody else", SignedOn{}, err, "taken")

	// Whoever began it must still be there when it ends.
	c.says(map[string]any{"sub": "9"})
	address, cookie := c.leave(c.id, ToConnect, token)
	answer := c.at.Visit(t, address)
	for what, now := range map[string]string{"somebody else has signed in": bobs, "nobody is signed in any more": ""} {
		_, err = c.back(cookie, now, answer)
		c.ends(what, SignedOn{}, err, "again")
	}
	if err := c.SignOut(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	_, err = c.back(cookie, token, answer)
	c.ends("the session has ended", SignedOn{}, err, "again")

	if _, _, err := c.SignOn(t.Context(), c.id, ToConnect, nil, "/"); !errors.Is(err, ErrRefused) {
		t.Errorf("nobody is signed in: %v", err)
	}
	s = c.session(bobs)
	s.ConfirmedAt = c.clock.Add(-11 * time.Minute)
	if _, _, err := c.SignOn(t.Context(), c.id, ToConnect, &s, "/"); !errors.Is(err, ErrUnconfirmed) {
		t.Errorf("without a confirmation: %v", err)
	}
	if err := c.Disconnect(t.Context(), from(here), s, c.id); !errors.Is(err, ErrUnconfirmed) {
		t.Errorf("taking it away without a confirmation: %v", err)
	}
}

func TestDisconnecting(t *testing.T) {
	c := withProvider(t, "disconnecting")
	token, s := c.enter(here)
	if _, err := c.through(c.id, ToConnect, token, nil); err != nil {
		t.Fatal(err)
	}
	try := func(what, want string) {
		t.Helper()
		if got := code(c.Disconnect(t.Context(), from(here), s, c.id)); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	second := c.anotherProvider(c.at)
	c.exec("update auth.users set password_hash = null")
	try("the only way", "provider last")
	c.exec("update auth.users set password_hash = $1", c.stored)
	c.exec("insert into auth.instance_settings (password_sign_in) values (false) on conflict (only_row) do update set password_sign_in = false")
	try("with a password that does not count", "provider last")
	c.exec("insert into auth.user_identities (provider_id, subject, user_id) select $1, '1', id from auth.users", second)
	c.exec("update auth.identity_providers set enabled = false where id = $1", second)
	try("with another provider that is switched off", "provider last")
	c.exec("update auth.identity_providers set enabled = true where id = $1", second)
	try("with another provider", "<nil>")
	try("once more", access.ErrHidden.Error())
}

// Somebody without a password confirms with a fresh sign-in.
func TestConfirmingWithAProvider(t *testing.T) {
	c := withProvider(t, "confirming_sso").connected()
	done, err := c.through(c.id, ToSignIn, "", nil)
	c.ends("signing in", done, err, "ann@example.com")
	token := done.Token
	c.clock = c.clock.Add(time.Hour)
	if err := c.Confirmed(c.session(token)); !errors.Is(err, ErrUnconfirmed) {
		t.Fatal(err)
	}
	c.at.Tamper = func(m map[string]any) {
		m["exp"], m["auth_time"] = c.clock.Add(time.Minute).Unix(), c.clock.Add(-time.Hour).Unix()
	}
	done, err = c.through(c.id, ToConfirm, token, nil)
	c.ends("without asking the person", done, err, "not_fresh")
	c.at.Tamper = func(m map[string]any) { m["exp"], m["sub"] = c.clock.Add(time.Minute).Unix(), "2" }
	done, err = c.through(c.id, ToConfirm, token, nil)
	c.ends("as somebody else", done, err, "other_person")
	// Somebody at an open computer could have taken out of the address that the provider shall ask, and when.
	c.at.Tamper = func(m map[string]any) { m["exp"], m["auth_time"] = c.clock.Add(time.Minute).Unix(), nil }
	done, err = c.through(c.id, ToConfirm, token, nil)
	c.ends("without saying when", done, err, "not_fresh")
	c.at.Tamper = func(m map[string]any) { m["exp"], m["auth_time"] = c.clock.Add(time.Minute).Unix(), c.clock.Unix() }
	done, err = c.through(c.id, ToConfirm, token, nil)
	c.ends("as the same person", done, err, "ann@example.com")
	if c.at.Asked.Get("prompt") != "login" || c.at.Asked.Get("max_age") != "0" {
		t.Errorf("the provider was not told to ask again: %v", c.at.Asked)
	}
	if err := c.Confirmed(c.session(done.Token)); err != nil {
		t.Error(err)
	}
	if _, err := c.Session(t.Context(), token); !errors.Is(err, ErrRefused) {
		t.Errorf("the token before still works: %v", err)
	}
}

// Where signing in with a password is switched off, it still lets administrators in, and nobody can get around that.
func TestWithoutPasswords(t *testing.T) {
	c := withProvider(t, "no_passwords")
	c.add("bob@example.com", &c.stored)
	c.exec("update auth.users set is_instance_admin = true where email = 'ann@example.com'")
	c.exec("insert into auth.instance_settings (password_sign_in) values (false) on conflict (only_row) do update set password_sign_in = false")
	c.want("an administrator", c.try(here, "ann@example.com", password), "ok")
	c.want("anybody else", c.try(here, "bob@example.com", password), "wrong")
	for email, want := range map[string]int{"ann@example.com": 1, "bob@example.com": 0} {
		c.exec("delete from auth.email_tokens")
		if err := c.ForgotPassword(t.Context(), from(here), email, true); err != nil {
			t.Fatal(err)
		}
		if n := c.count("select count(*) from auth.email_tokens"); n != want {
			t.Errorf("%s gets %d links for a new password, want %d", email, n, want)
		}
	}
}

func TestSettingsOfAProvider(t *testing.T) {
	good := Provider{Name: "Example", Issuer: "https://login.example.com/realms/common", ClientID: "x", ClientSecret: "y", Domains: []string{"example.com"}}
	for what, line := range map[string]struct {
		change func(*Provider)
		want   string
	}{
		"good":                 {func(*Provider) {}, ""},
		"its description":      {func(p *Provider) { p.Issuer += "/.well-known/openid-configuration" }, ""},
		"all of Entra ID":      {func(p *Provider) { p.Issuer = "https://login.microsoftonline.com/common/v2.0" }, "issuer everybody"},
		"all organisations":    {func(p *Provider) { p.Issuer = "https://login.microsoftonline.us/Organizations/v2.0" }, "issuer everybody"},
		"all private accounts": {func(p *Provider) { p.Issuer = "https://login.microsoftonline.com/consumers/v2.0" }, "issuer everybody"},
		"the same as a number": {func(p *Provider) {
			p.Issuer = "https://login.microsoftonline.com/9188040D-6c67-4c5b-b112-36a304b66dad/v2.0"
		}, "issuer everybody"},
		"one directory": {func(p *Provider) {
			p.Issuer = "https://login.microsoftonline.com/3f2b1c00-0000-4000-8000-000000000000/v2.0"
		}, ""},
		"without encryption":     {func(p *Provider) { p.Issuer = "http://login.example.com" }, "issuer invalid"},
		"no address":             {func(p *Provider) { p.Issuer = "example" }, "issuer invalid"},
		"with a password in it":  {func(p *Provider) { p.Issuer = "https://a:b@login.example.com" }, "issuer invalid"},
		"a domain that is none":  {func(p *Provider) { p.Domains = []string{"ann@example.com"} }, "email_domains invalid"},
		"a domain with one part": {func(p *Provider) { p.Domains = []string{"com"} }, "email_domains invalid"},
		"accounts for nobody":    {func(p *Provider) { p.Domains, p.CreatesAccounts = nil, true }, "email_domains required"},
		"nothing":                {func(p *Provider) { *p = Provider{Issuer: p.Issuer} }, "name invalid, client_id required, client_secret required"},
	} {
		p := good
		line.change(&p)
		var got []string
		if err := errors.Join(p.check(), p.checkConnection()); err != nil {
			for _, f := range joined(err).(Invalid) {
				got = append(got, f.Field+" "+f.Code)
			}
		}
		if strings.Join(got, ", ") != line.want {
			t.Errorf("%s: %q, want %q", what, got, line.want)
		}
		if strings.Contains(p.Issuer, "well-known") {
			t.Errorf("%s: %s", what, p.Issuer)
		}
	}
}

func TestTryingAProvider(t *testing.T) {
	c := withProvider(t, "trying")
	describe := func(name string, value any) func() {
		return func() { c.at.Describe = func(d map[string]any) { d[name] = value } }
	}
	for what, line := range map[string]struct {
		before func()
		want   string
	}{
		"all in order":           {func() {}, "address, keys, times, secret"},
		"does not answer":        {func() { c.at.Down = true }, "address no_description"},
		"calls itself otherwise": {describe("issuer", c.at.URL+"/"), "address other_name " + c.at.URL + "/"},
		"no keys":                {describe("jwks_uri", c.at.URL+"/nothing"), "address, keys no_keys, times, secret"},
		"another time":           {func() { c.clock = c.clock.Add(-time.Hour) }, "address, keys, times apart, secret"},
		"another secret":         {func() { c.seal("another") }, "address, keys, times, secret wrong_secret"},
		"another secret key":     {func() { c.exec("update auth.identity_providers set client_secret_sealed = 'x'") }, "address sealed"},
		"without encryption":     {describe("token_endpoint", "http://login.example.com"), "address no_description"},
	} {
		c.at.Down, c.at.Describe, c.clock = false, nil, time.Now()
		c.seal(providertest.Secret)
		line.before()
		tried, err := c.TryProvider(t.Context(), c.id)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, one := range tried {
			if one.Problem == "apart" {
				one.Detail = ""
			}
			got = append(got, strings.TrimSpace(fmt.Sprint(one.What, " ", one.Problem, " ", one.Detail)))
		}
		if strings.Join(got, ", ") != line.want {
			t.Errorf("%s: %q, want %q", what, got, line.want)
		}
	}
}

func (c *company) seal(secret string) {
	c.Helper()
	p, err := c.provider(c.Context(), c.id)
	if err != nil {
		c.Fatal(err)
	}
	sealed, err := crypto.Seal(secretKey, ProviderPlace(p), secret)
	if err != nil {
		c.Fatal(err)
	}
	c.exec("update auth.identity_providers set client_secret_sealed = $1", sealed)
}

func TestConfirmingWithAnotherAddress(t *testing.T) {
	c := withProvider(t, "confirm_address").connected()
	done, err := c.through(c.id, ToSignIn, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.clock = c.clock.Add(time.Hour)
	// A provider as OpenID Connect describes it: auth_time comes if max_age was asked for.
	lastSignedIn := c.clock.Add(-time.Hour).Unix()
	c.at.Tamper = func(m map[string]any) {
		m["exp"] = c.clock.Add(time.Minute).Unix()
		delete(m, "auth_time")
		if c.at.Asked.Has("max_age") {
			m["auth_time"] = lastSignedIn
		}
	}
	_, err = c.through(c.id, ToConfirm, done.Token, nil)
	c.ends("the address as it is", SignedOn{}, err, "not_fresh")
	address, cookie := c.leave(c.id, ToConfirm, done.Token)
	u, _ := url.Parse(address)
	q := u.Query()
	q.Del("prompt")
	q.Del("max_age")
	u.RawQuery = q.Encode()
	done, err = c.back(cookie, done.Token, c.at.Visit(t, u.String()))
	if err == nil && c.Confirmed(c.session(done.Token)) == nil {
		t.Error("the person at the browser took prompt and max_age out of the address, and the session counts as confirmed")
	}
}

func TestTwoAccountsAtTheSameMoment(t *testing.T) {
	c := withProvider(t, "two_accounts")
	c.exec("update auth.users set password_hash = null") // otherwise only its person connects it
	c.says(map[string]any{"sub": "7"})
	address, cookie := c.leave(c.id, ToSignIn, "")
	answer := c.at.Visit(t, address)
	// What another sign-in with the same address does, a moment earlier, with the same statements in the same order.
	c.exec("begin")
	c.exec("select 1 from auth.users where id = $1 for update", c.user)
	c.exec("insert into auth.user_identities (provider_id, subject, user_id) values ($1, '6', $2)", c.id, c.user)
	ended := make(chan error, 1)
	go func() { _, err := c.back(cookie, "", answer); ended <- err }()
	time.Sleep(time.Second)
	c.exec("commit")
	err := <-ended
	if n := c.count("select count(*) from auth.user_identities where user_id = $1", c.user); n != 1 {
		t.Errorf("%d accounts of one provider are connected by themselves (%v)", n, err)
	}
}

func TestSignOnWhileDisconnecting(t *testing.T) {
	c := withProvider(t, "on_disconnecting")
	token, s := c.enter(here)
	if _, err := c.through(c.id, ToConnect, token, nil); err != nil {
		t.Fatal(err)
	}
	address, cookie := c.leave(c.id, ToSignIn, "")
	answer := c.at.Visit(t, address)
	c.exec("begin")
	c.exec("select 1 from auth.users where id = $1 for update", c.user)
	gone, in := make(chan error, 1), make(chan error, 1)
	go func() { gone <- c.Disconnect(t.Context(), with(token), s, c.id) }()
	time.Sleep(500 * time.Millisecond)
	go func() { _, err := c.back(cookie, "", answer); in <- err }()
	time.Sleep(time.Second)
	c.exec("commit")
	if err := <-gone; err != nil {
		t.Errorf("disconnecting: %v", err)
	}
	err := <-in
	if fault, _ := errors.AsType[SignOnFault](err); fault.Code != "again" {
		t.Errorf("signing in: %v, want again", err)
	}
}

// The sign for Kelvin is not a k and the Turkish İ is not an i, but both become one in small letters.
func TestAddressThatOnlyLooksTheSame(t *testing.T) {
	c := withProvider(t, "looks_the_same")
	c.exec("update auth.identity_providers set creates_accounts = true")
	c.add("kim@example.com", nil)
	for _, email := range []string{"\u212aim@example.com", "K\u0130m@example.com"} {
		c.says(map[string]any{"sub": email, "email": email})
		done, err := c.through(c.id, ToSignIn, "", nil)
		c.ends(email, done, err, "unknown")
	}
	// Whoever types one means the usual letter. A phone can write the İ by itself at the beginning.
	if email, ok := Address("K\u0130m@example.com"); email != "kim@example.com" || !ok {
		t.Errorf("typed: %s %t", email, ok)
	}
}

func TestSessionsAfterDisconnecting(t *testing.T) {
	c := withProvider(t, "after_disconnecting")
	token, s := c.enter(here)
	if _, err := c.through(c.id, ToConnect, token, nil); err != nil {
		t.Fatal(err)
	}
	other, err := c.through(c.id, ToSignIn, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Disconnect(t.Context(), with(token), s, c.id); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Session(t.Context(), other.Token); !errors.Is(err, ErrRefused) {
		t.Errorf("a session begun through the provider goes on after it was taken away: %v", err)
	}
}

// Of two changes at the same moment, the second must not write back what the first has just switched off.
func TestTwoChangesOfAProvider(t *testing.T) {
	c := withProvider(t, "two_changes")
	s, _ := c.administrator()
	c.exec("begin")
	c.exec("update auth.identity_providers set enabled = false where id = $1", c.id)
	ended := make(chan error, 1)
	go func() {
		ended <- c.ChangeProvider(t.Context(), from(here), s, c.id, func(p *Provider) error { p.Name = "Other"; return nil })
	}()
	time.Sleep(time.Second)
	c.exec("commit")
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if n := c.count("select count(*) from auth.identity_providers where name = 'Other' and not enabled"); n != 1 {
		t.Error("a new name has switched the provider on again")
	}
}

// A new password takes the account back from everybody, also from a provider that made it before its person came.
func TestAccountMadeBeforeItsPersonCame(t *testing.T) {
	c := withProvider(t, "made_before")
	c.exec("update auth.identity_providers set creates_accounts = true")
	c.says(map[string]any{"sub": "evil", "email": "eve@example.com", "name": "Eve"})
	_, err := c.through(c.id, ToSignIn, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	link, err := c.PasswordLink(t.Context(), "eve@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ResetPassword(t.Context(), from("198.51.100.7"), link, "a long new password of eve"); err != nil {
		t.Fatal(err)
	}
	done, err := c.through(c.id, ToSignIn, "", nil)
	if err == nil {
		t.Errorf("the provider still opens the account of %s after she has set a password", c.session(done.Token).Email)
	}
}

// Connecting one's own account takes the strange one away, as Disconnect does.
func TestSessionsAfterReplacing(t *testing.T) {
	c := withProvider(t, "after_replacing")
	token, _ := c.enter(here)
	c.says(map[string]any{"sub": "strange"})
	if _, err := c.through(c.id, ToConnect, token, nil); err != nil {
		t.Fatal(err)
	}
	strange, err := c.through(c.id, ToSignIn, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.says(map[string]any{"sub": "own"})
	if _, err := c.through(c.id, ToConnect, token, nil); err != nil {
		t.Fatal(err)
	}
	if n := c.count(`select count(*) from river.river_job where args->>'mail' = 'provider_connected'`); n != 2 {
		t.Errorf("%d mails about two connected accounts", n)
	}
	if _, err := c.Session(t.Context(), strange.Token); !errors.Is(err, ErrRefused) {
		t.Errorf("the session of the replaced account goes on: %v", err)
	}
}
