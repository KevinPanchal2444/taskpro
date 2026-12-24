package identity

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

const (
	address  = "http://127.0.0.1:50000/"
	verifier = "a-secret-that-only-the-app-knows-0123456789"
)

var secretKey = []byte("0123456789abcdef0123456789abcdef")

type fixture struct {
	*testing.T
	apps  *Apps
	admin *pgx.Conn
	user  uuid.UUID
}

// setup connects as taskpro_auth, so that a missing right in the database fails here too.
func setup(t *testing.T, name string) fixture {
	t.Helper()
	ctx := t.Context()
	address := dbtest.New(t, name, db.Migrations())
	if err := db.SetPasswords(ctx, address, secretKey); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	u.User = nil
	database, err := db.Open(ctx, u.String(), secretKey)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	apps, err := NewApps(database, secretKey)
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{t, apps, dbtest.Connect(t, address), uuid.Nil}
	if err := f.admin.QueryRow(ctx, `insert into auth.users (email, name) values ('ann@example.com', 'Ann') returning id`).Scan(&f.user); err != nil {
		t.Fatal(err)
	}
	return f
}

func request() AppRequest {
	sum := sha256.Sum256([]byte(verifier))
	return AppRequest{address, base64.RawURLEncoding.EncodeToString(sum[:]), "Ann's laptop"}
}

func (f fixture) allow() string {
	f.Helper()
	code, err := f.apps.Allow(f.Context(), f.user, false, request())
	if err != nil {
		f.Fatal(err)
	}
	return code
}

func (f fixture) signIn() Tokens {
	f.Helper()
	tokens, err := f.apps.Exchange(f.Context(), f.allow(), verifier, address)
	if err != nil {
		f.Fatal(err)
	}
	return tokens
}

func (f fixture) renew(token string) Tokens {
	f.Helper()
	tokens, err := f.apps.Renew(f.Context(), token)
	if err != nil {
		f.Fatal(err)
	}
	return tokens
}

func (f fixture) exec(sql string, args ...any) {
	f.Helper()
	if _, err := f.admin.Exec(f.Context(), sql, args...); err != nil {
		f.Fatal(err)
	}
}

func (f fixture) count(sql string, args ...any) (n int) {
	f.Helper()
	if err := f.admin.QueryRow(f.Context(), sql, args...).Scan(&n); err != nil {
		f.Fatal(err)
	}
	return n
}

func (f fixture) refused(what string, err error) {
	f.Helper()
	if !errors.Is(err, ErrRefused) {
		f.Errorf("%s: got %v, want a refusal", what, err)
	}
}

// works says whether an access token opens the door.
func (f fixture) works(access string) bool {
	f.Helper()
	user, err := f.apps.User(f.Context(), access)
	if err != nil && !errors.Is(err, ErrRefused) {
		f.Fatal(err)
	}
	return err == nil && user == f.user
}

// The values come from the time before the keys moved to the package crypto. Others would end all sessions of the apps.
func TestTokensStayTheSame(t *testing.T) {
	apps, err := NewApps(nil, secretKey)
	if err != nil {
		t.Fatal(err)
	}
	if got := derive(apps.refreshKey, "a token"); got != "hy24MNNVadcdfWoC2PeEENg8t5Aop1bgkRrg5cb_ugY" {
		t.Errorf("refresh token %s", got)
	}
	if got := derive(apps.accessKey, "a token"); got != "MJ3Ax0heVSThQycOiDBdzZe8fgKRAfWDwfgr5f8-puk" {
		t.Errorf("access token %s", got)
	}
}

func TestSignIn(t *testing.T) {
	f := setup(t, "sign_in")
	tokens := f.signIn()
	if !f.works(tokens.Access) || f.works(tokens.Refresh) {
		t.Error("only the access token must open the door")
	}
	if got := tokens.ExpiresIn.Minutes(); got != 15 {
		t.Errorf("access token lives %v minutes", got)
	}
	next := f.renew(tokens.Refresh)
	if next.Refresh == tokens.Refresh || !f.works(next.Access) || f.works(tokens.Access) {
		t.Error("renewing must replace both tokens")
	}
	f.refused("renewing with an access token", func() error { _, err := f.apps.Renew(t.Context(), next.Access); return err }())
	// Whoever reads the database must find nothing that works.
	for _, token := range []string{tokens.Access, tokens.Refresh, next.Access, next.Refresh} {
		if n := f.count(`select count(*) from auth.sessions s join auth.refresh_tokens r on r.session_id = s.id
			where s::text || r::text like '%' || $1 || '%'`, token); n != 0 {
			t.Error("a token stands in the database")
		}
	}
	if n := f.count(`select count(*) from auth.security_events where kind = 'app_sign_in' and user_id = $1`, f.user); n != 1 {
		t.Errorf("%d events for one sign-in", n)
	}
}

// A provider that locks somebody out must not leave them half a year in the app.
func TestSingleSignOnEndsSooner(t *testing.T) {
	f := setup(t, "single_sign_on")
	for _, c := range []struct {
		sso  bool
		days int
	}{{false, 180}, {true, 30}} {
		code, err := f.apps.Allow(t.Context(), f.user, c.sso, request())
		if err != nil {
			t.Fatal(err)
		}
		tokens, err := f.apps.Exchange(t.Context(), code, verifier, address)
		if err != nil {
			t.Fatal(err)
		}
		if days := f.count(`select extract(day from expires_at - created_at)::int from auth.sessions where token_hash = $1 and through_sso = $2`, hash(tokens.Access), c.sso); days != c.days {
			t.Errorf("single sign-on %t: ends after %d days, want %d", c.sso, days, c.days)
		}
	}
}

func TestCodes(t *testing.T) {
	f := setup(t, "codes")
	exchange := func(code, verifier, address string) error {
		_, err := f.apps.Exchange(t.Context(), code, verifier, address)
		return err
	}
	code := f.allow()
	f.refused("another app without the secret", exchange(code, "guessed", address))
	f.refused("right secret after a wrong one", exchange(code, verifier, address))
	f.refused("another address", exchange(f.allow(), verifier, "taskpro://auth"))
	f.refused("the challenge instead of the secret", exchange(f.allow(), request().Challenge, address))
	f.refused("unknown code", exchange(newToken(), verifier, address))
	f.refused("no code", exchange("", verifier, address))

	code = f.allow()
	if err := exchange(code, verifier, address); err != nil {
		t.Fatal(err)
	}
	f.refused("code used twice", exchange(code, verifier, address))

	code = f.allow()
	f.exec(`update auth.auth_codes set expires_at = now() - interval '1 second' where used_at is null`)
	f.refused("code after its minute", exchange(code, verifier, address))

	code = f.allow()
	f.exec(`update auth.users set deactivated_at = now()`)
	f.refused("account switched off", exchange(code, verifier, address))
	if n := f.count(`select count(*) from auth.sessions`); n != 1 {
		t.Errorf("%d sessions, want the one that was allowed", n)
	}
}

func TestOneCodeManyTries(t *testing.T) {
	f := setup(t, "code_race")
	code := f.allow()
	if n := atOnce(20, func() bool { _, err := f.apps.Exchange(t.Context(), code, verifier, address); return err == nil }); n != 1 {
		t.Errorf("one code gave %d sessions", n)
	}
}

func TestRepeatedRenewal(t *testing.T) {
	f := setup(t, "repeated")
	first := f.signIn()
	var mu sync.Mutex
	answers := map[Tokens]int{}
	if n := atOnce(20, func() bool {
		tokens, err := f.apps.Renew(t.Context(), first.Refresh)
		mu.Lock()
		defer mu.Unlock()
		tokens.ExpiresIn = 0
		answers[tokens]++
		return err == nil
	}); n != 20 || len(answers) != 1 {
		t.Fatalf("%d of 20 renewals answered, with %d different answers; want all with the same", n, len(answers))
	}
	for tokens := range answers {
		if !f.works(tokens.Access) {
			t.Error("the common answer does not work")
		}
		// The answer to this one is lost as well, and the app repeats it.
		if a, b := f.renew(tokens.Refresh), f.renew(tokens.Refresh); a.Access != b.Access || a.Refresh != b.Refresh || !f.works(b.Access) {
			t.Error("a repeated renewal must get the same working tokens")
		}
	}
}

func TestStolenToken(t *testing.T) {
	f := setup(t, "stolen")
	other := f.signIn()
	old := f.signIn()
	current := f.renew(old.Refresh)
	f.exec(`update auth.refresh_tokens set used_at = used_at - interval '31 seconds' where used_at is not null`)

	_, err := f.apps.Renew(t.Context(), old.Refresh)
	f.refused("old token after 30 seconds", err)
	if f.works(current.Access) {
		t.Error("the session must end when an old token appears")
	}
	_, err = f.apps.Renew(t.Context(), current.Refresh)
	f.refused("current token of the ended session", err)
	if !f.works(other.Access) {
		t.Error("the person's other session must go on")
	}
	if n := f.count(`select count(*) from auth.security_events where kind = 'token_reused' and user_id = $1`, f.user); n != 1 {
		t.Errorf("%d warnings, want 1", n)
	}

	// Thief and owner both renew within the 30 seconds and hold the same token. The second to use it is noticed.
	shared := f.renew(other.Refresh)
	if f.renew(other.Refresh).Refresh != shared.Refresh {
		t.Fatal("repeating gave another token")
	}
	thief := f.renew(shared.Refresh)
	f.exec(`update auth.refresh_tokens set used_at = used_at - interval '31 seconds' where used_at is not null`)
	_, err = f.apps.Renew(t.Context(), shared.Refresh)
	f.refused("owner after the thief", err)
	if f.works(thief.Access) {
		t.Error("the thief keeps a session")
	}
}

func TestEndOfSessions(t *testing.T) {
	for name, change := range map[string]string{
		"not used for 30 days":  `update auth.refresh_tokens set expires_at = now()`,
		"180 days are over":     `update auth.sessions set expires_at = now()`,
		"ended by the person":   `update auth.sessions set ended_at = now()`,
		"account switched off":  `update auth.users set deactivated_at = now()`,
		"account deleted":       `update auth.users set deleted_at = now()`,
		"session row is erased": `delete from auth.sessions`,
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t, "ends_"+strings.ReplaceAll(name, " ", "_"))
			tokens := f.signIn()
			f.exec(change)
			_, err := f.apps.Renew(t.Context(), tokens.Refresh)
			f.refused(name, err)
			if f.works(tokens.Access) && name != "not used for 30 days" {
				t.Error("the access token still works")
			}
		})
	}
	t.Run("access token after 15 minutes", func(t *testing.T) {
		f := setup(t, "ends_access")
		tokens := f.signIn()
		f.exec(`update auth.sessions set token_expires_at = now()`)
		if f.works(tokens.Access) {
			t.Error("it still works")
		}
		if !f.works(f.renew(tokens.Refresh).Access) {
			t.Error("renewing must help")
		}
	})
	t.Run("a session never outlives its 180 days", func(t *testing.T) {
		f := setup(t, "ends_never_later")
		tokens := f.signIn()
		f.exec(`update auth.sessions set expires_at = now() + interval '1 day'`)
		f.renew(tokens.Refresh)
		if n := f.count(`select count(*) from auth.refresh_tokens r join auth.sessions s on s.id = r.session_id where r.used_at is null and r.expires_at > s.expires_at`); n != 0 {
			t.Error("the refresh token lives longer than its session")
		}
	})
}

func TestWhereCodesMayGo(t *testing.T) {
	for address, ok := range map[string]bool{
		"taskpro://auth":                       true,
		"http://127.0.0.1:50000/":              true,
		"taskpro://auth/":                      false,
		"taskpro://other":                      false,
		"http://127.0.0.1/":                    false,
		"http://127.0.0.1:0/":                  false,
		"http://127.0.0.1:70000/":              false,
		"http://127.0.0.1:50000":               false,
		"http://127.0.0.1:50000/x":             false,
		"http://127.0.0.1:50000/?a=b":          false,
		"http://127.0.0.1:50000/#a":            false,
		"https://127.0.0.1:50000/":             false,
		"http://localhost:50000/":              false,
		"http://127.0.0.1.evil.example:80/":    false,
		"http://127.0.0.1:80@evil.example/":    false,
		"http://x@127.0.0.1:50000/":            false,
		"http://127.0.0.1:50000\\evil/":        false,
		"http://[::1]:50000/":                  false,
		"http://0.0.0.0:50000/":                false,
		"https://evil.example/":                false,
		"javascript:alert(1)":                  false,
		"":                                     false,
		"http://127.0.0.1:50000/\r\nX: y":      false,
		"http://127.0.0.1:+80/":                false,
		"http://127.0.0.1:080/":                false,
		" http://127.0.0.1:50000/":             false,
		"HTTP://127.0.0.1:50000/":              false,
		"http://127.0.0.1:50000//evil.example": false,
	} {
		r := request()
		r.RedirectURI = address
		if got := r.Check() == nil; got != ok {
			t.Errorf("%q: allowed %v, want %v", address, got, ok)
		}
	}
	for _, challenge := range []string{"", verifier + "!", strings.Repeat("a", 44)} {
		if (AppRequest{address, challenge, ""}).Check() == nil {
			t.Errorf("challenge %q was accepted", challenge)
		}
	}
}

// atOnce runs try n times at the same moment and says how often it was true.
func atOnce(n int, try func() bool) (good int) {
	start := make(chan struct{})
	results := make(chan bool)
	for range n {
		go func() { <-start; results <- try() }()
	}
	close(start)
	for range n {
		if <-results {
			good++
		}
	}
	return good
}
