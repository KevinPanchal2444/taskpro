package identity

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/argon2"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
)

const (
	password = "kettle orbit lantern"
	firefox  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:148.0) Gecko/20100101 Firefox/148.0"
)

type accounts struct {
	fixture
	*Accounts
	stored string
	clock  time.Time
}

// quick is a stored password that takes almost no time to check. The two tests about time and memory use real ones.
func quick(password string) string {
	return fmt.Sprintf("$argon2id$v=19$m=8,t=1,p=1$%s$%s", encode([]byte("some salt")), encode(argon2.IDKey([]byte(password), []byte("some salt"), 1, 8, 1, 32)))
}

// people starts with Ann, who has the password, and a clock that stands still.
func people(t *testing.T, name string) *accounts {
	t.Helper()
	f := setup(t, name)
	a := &accounts{f, NewAccounts(f.apps.db, secretKey), quick(password), time.Date(2027, 3, 1, 9, 30, 0, 0, time.UTC)}
	a.now = func() time.Time { return a.clock }
	a.nobody = quick(newToken())
	f.exec(`update auth.users set password_hash = $1`, a.stored)
	return a
}

func (a *accounts) add(email string, stored *string) {
	a.Helper()
	a.exec(`insert into auth.users (email, name, password_hash) values ($1, 'Somebody', $2)`, email, stored)
}

func from(ip string) Client { return Client{IP: netip.MustParseAddr(ip), UserAgent: firefox} }

func (a *accounts) try(ip, email, password string) error {
	_, err := a.SignIn(a.Context(), from(ip), email, password)
	return err
}

func (a *accounts) enter(ip string) (string, Session) {
	a.Helper()
	started, err := a.SignIn(a.Context(), from(ip), "ann@example.com", password)
	token := started.Token
	if err != nil {
		a.Fatal(err)
	}
	return token, a.session(token)
}

func (a *accounts) session(token string) Session {
	a.Helper()
	s, err := a.Session(a.Context(), token)
	if err != nil {
		a.Fatal(err)
	}
	return s
}

// confirm asks for the password again, and gives the token that the session goes on with.
func (a *accounts) confirm(token, password string) (string, error) {
	a.Helper()
	c := from("192.0.2.1")
	c.Token = token
	return a.Confirm(a.Context(), c, a.session(token), password)
}

// want compares the answers of tries that follow each other: "wrong", "ok" or how long to wait.
func (a *accounts) want(what string, err error, want string) {
	a.Helper()
	got := fmt.Sprint(err)
	if many, ok := errors.AsType[TooMany](err); ok {
		got = many.RetryAfter.String()
	} else if errors.Is(err, ErrWrongPassword) {
		got = "wrong"
	} else if err == nil {
		got = "ok"
	}
	if got != want {
		a.Errorf("%s: got %s, want %s", what, got, want)
	}
}

func TestLimitForAccountAndNetwork(t *testing.T) {
	a := people(t, "limit_here")
	const here = "192.0.2.1"
	// An address without an account must meet the same limits, or they would tell who has one.
	for _, email := range []string{"ann@example.com", "nobody@example.com"} {
		right := map[string]string{"ann@example.com": "ok", "nobody@example.com": "wrong"}[email]
		for range 5 {
			a.want(email, a.try(here, email, "guess"), "wrong")
		}
		for _, wait := range []time.Duration{1, 2, 4, 8, 15, 15} {
			a.want(email+" at once", a.try(here, email, password), (wait * time.Minute).String())
			a.clock = a.clock.Add(wait*time.Minute - time.Second)
			a.want(email+" a second too early", a.try(here, email, password), "1s")
			a.want("another network", a.try("192.0.2.2", email, password), right)
			a.want("another account", a.try(here, "ANN2@example.com ", "guess"), "wrong")
			a.clock = a.clock.Add(time.Second)
			a.want(email+" after the wait", a.try(here, email, "guess"), "wrong")
			a.exec(`delete from auth.throttles where key like '%' || $1`, triesOf("ann2@example.com", netip.MustParseAddr(here)).here)
			a.exec(`delete from auth.throttles where key like 'password-network:%'`) // has a test of its own
		}
		a.clock = a.clock.Add(15*time.Minute + 24*time.Hour - time.Second)
		a.want(email+" a second before a day is over", a.try(here, email, "guess"), "wrong")
		a.want(email+" still counts", a.try(here, email, password), "15m0s")
		a.clock = a.clock.Add(15*time.Minute + 24*time.Hour)
		for range 4 {
			a.want(email+" is forgotten after a quiet day", a.try(here, email, "guess"), "wrong")
		}
		a.want(email+" with the fifth try", a.try(here, email, password), right)
		a.clock = a.clock.Add(25 * time.Hour)
		for range 5 {
			a.want(email+" once more", a.try(here, email, "guess"), "wrong")
		}
		a.want(email+" is limited a second time", a.try(here, email, password), "1m0s")
		a.clock = a.clock.Add(25 * time.Hour)
	}
	for range 4 {
		a.want("wrong", a.try(here, "ann@example.com", "guess"), "wrong")
	}
	a.want("right", a.try(here, "ann@example.com", password), "ok")
	a.want("the right password starts from zero", a.try(here, "ann@example.com", "guess"), "wrong")
	a.want("right again", a.try(here, "ann@example.com", password), "ok")

	for i := range 5 {
		a.want("many addresses of one IPv6 network", a.try(fmt.Sprintf("2001:db8:0:1::%d", i+1), "ann@example.com", "guess"), "wrong")
	}
	a.want("one more of them", a.try("2001:db8:0:ff:ffff::1", "ann@example.com", password), "1m0s")
	a.want("the next network", a.try("2001:db8:0:100::1", "ann@example.com", password), "ok")
	for range 5 {
		a.want("IPv4 written as IPv6", a.try("::ffff:192.0.2.9", "ann@example.com", "guess"), "wrong")
	}
	a.want("the same as IPv4", a.try("192.0.2.9", "ann@example.com", password), "1m0s")
}

func TestLimitForNetwork(t *testing.T) {
	a := people(t, "limit_network")
	const here = "192.0.2.1"
	for range 35 {
		a.want("right ones do not count", a.try(here, "ann@example.com", password), "ok")
	}
	for i := range 30 {
		a.want("wrong", a.try(here, fmt.Sprintf("person%d@example.com", i), "guess"), "wrong")
	}
	a.clock = a.clock.Add(5 * time.Minute)
	a.want("right after 30 wrong ones", a.try(here, "ann@example.com", password), "10m0s")
	a.want("another network", a.try("192.0.2.2", "ann@example.com", password), "ok")
	a.clock = a.clock.Add(10 * time.Minute)
	a.want("after 15 minutes", a.try(here, "ann@example.com", password), "ok")
	for i := range 30 {
		a.want("wrong again", a.try(here, fmt.Sprintf("other%d@example.com", i), "guess"), "wrong")
		a.try(here, "ann@example.com", password) // an own account does not reset the counter
	}
	a.want("the 31st", a.try(here, "ann@example.com", password), "15m0s")
}

func TestLimitInARow(t *testing.T) {
	a := people(t, "limit_row")
	token, s := a.enter("192.0.2.1")
	guess := func(email string, n int) {
		for i := range n {
			a.clock = a.clock.Add(time.Minute)
			a.want("guess", a.try(fmt.Sprintf("198.51.100.%d", i), email, "guess"), "wrong")
		}
	}
	guess("ann@example.com", 99)
	a.want("right after 99", a.try("192.0.2.1", "ann@example.com", password), "ok")
	guess("ann@example.com", 99)
	_, err := a.Confirm(t.Context(), from("192.0.2.1"), s, "guess")
	a.want("wrong confirmations count too", err, "wrong")
	guess("nobody@example.com", 100)
	for _, wait := range []time.Duration{0, 48 * time.Hour} {
		a.clock = a.clock.Add(wait)
		if wait > 0 {
			a.exec(`truncate auth.throttles`) // a crash, or the nightly cleaning
		}
		a.want("right after 100 wrong ones", a.try("192.0.2.1", "ann@example.com", password), "wrong")
		a.want("no account", a.try("192.0.2.1", "nobody@example.com", password), "wrong")
	}
	a.session(token) // goes on
	if n := a.count(`select count(*) from auth.security_events where kind = 'password_stopped' and user_id = $1`, a.user); n != 1 {
		t.Errorf("%d events say that the password was stopped, want 1", n)
	}
	if n := a.count(`select count(*) from river.river_job where args->>'mail' = 'password_stopped' and args->>'id' = $1`, a.user.String()); n != 1 {
		t.Errorf("%d mails say that the password was stopped, want 1", n)
	}
}

// Somebody who knows an address can stop its password. From one network this takes about a day, in whatever rhythm.
func TestTimeToStopAPassword(t *testing.T) {
	a := people(t, "limit_time")
	for burst := int32(4); burst <= 7; burst++ {
		tries, now := triesOf(fmt.Sprintf("ann%d@example.com", burst), netip.MustParseAddr("192.0.2.1")), a.clock
		err := a.db.Auth(t.Context(), func(tx *db.Tx) error {
			for {
				inARow, err := tries.count(t.Context(), tx, now)
				if many, ok := errors.AsType[TooMany](err); ok {
					now = now.Add(many.RetryAfter)
				} else if err != nil || inARow == wrongInARow {
					return err
				} else if inARow%burst == 0 {
					now = now.Add(20 * time.Minute)
				}
			}
		})
		if took := now.Sub(a.clock); err != nil || took < 20*time.Hour {
			t.Errorf("bursts of %d stop the password after %v, want at least 20h; %v", burst, took, err)
		}
	}
	// A provider often gives one customer 256 networks of 64 bits.
	for i := range 100 {
		want := "wrong"
		if i >= 5 {
			want = "1m0s"
		}
		a.want("one customer", a.try(fmt.Sprintf("2001:db8:0:%x::1", i), "ben@example.com", "guess"), want)
	}
}

func TestLimitsAtTheSameMoment(t *testing.T) {
	a := people(t, "limit_race")
	var next atomic.Int32
	for _, c := range []struct {
		what   string
		before int
		email  func() string
		pass   int
	}{
		{"one account", 0, func() string { return "ann@example.com" }, 5},
		{"one network", 15, func() string { return fmt.Sprintf("person%d@example.com", next.Add(1)) }, 15},
	} {
		a.exec(`truncate auth.throttles`)
		for range c.before {
			a.want(c.what, a.try("192.0.2.1", c.email(), "guess"), "wrong")
		}
		if n := atOnce(24, func() bool { return errors.Is(a.try("192.0.2.1", c.email(), "guess"), ErrWrongPassword) }); n != c.pass {
			t.Errorf("%s: %d of 24 tries at once were checked, want %d", c.what, n, c.pass)
		}
	}
	a.exec(`truncate auth.throttles`)
	a.exec(`insert into auth.throttles (key, hits) values ($1, 99)`, triesOf("ann@example.com", netip.MustParseAddr("192.0.2.1")).account)
	atOnce(10, func() bool { return a.try(fmt.Sprintf("192.0.2.%d", next.Add(1)), "ann@example.com", "guess") == nil })
	if n := a.count(`select count(*) from auth.security_events where kind = 'password_stopped'`); n != 1 {
		t.Errorf("the person is told %d times, want once", n)
	}
	if n := a.count(`select count(*) from river.river_job`); n != 1 {
		t.Errorf("%d mails, want 1", n)
	}
}

// Whether somebody has an account must show neither in the answer nor in the time it takes.
func TestUnknownAddress(t *testing.T) {
	a := people(t, "unknown")
	a.stored, a.nobody = hashPassword(password), noPassword()
	for i := range 2 {
		a.add(fmt.Sprintf("known%d@example.com", i), &a.stored)
		a.add(fmt.Sprintf("deactivated%d@example.com", i), &a.stored)
		a.add(fmt.Sprintf("provider%d@example.com", i), nil)
	}
	a.exec(`update auth.users set deactivated_at = now() where email like 'deactivated%'`)
	kinds := []string{"known", "unknown", "deactivated", "provider"}
	const each = 200
	times := map[string][]time.Duration{}
	for i := range each {
		if i%90 == 0 { // the 100 in a row have a test of their own
			a.exec(`truncate auth.throttles`)
		}
		// The kinds take turns, and each round begins with another one. Whatever else the computer does hits all alike.
		for j := range kinds {
			kind := kinds[(i+j)%len(kinds)]
			start := time.Now()
			err := a.try(fmt.Sprintf("2001:db8:%x:%x::1", i, j), fmt.Sprintf("%s%d@example.com", kind, i%2), "guess")
			times[kind] = append(times[kind], time.Since(start))
			if err != ErrWrongPassword {
				t.Fatalf("%s: %v", kind, err)
			}
		}
	}
	for _, kind := range kinds {
		slices.Sort(times[kind])
	}
	at := func(kind string, quarter int) time.Duration { return times[kind][each*quarter/4] }
	scatter := at("known", 3) - at("known", 1)
	for _, kind := range kinds {
		t.Logf("%-11s median %v, scatter %v", kind, at(kind, 2), at(kind, 3)-at(kind, 1))
		if difference := (at(kind, 2) - at("known", 2)).Abs(); difference > scatter {
			t.Errorf("%s: the median differs by %v from an account that exists, more than the scatter of %v", kind, difference, scatter)
		}
	}
}

func TestRightPasswordWithoutAccount(t *testing.T) {
	a := people(t, "no_account")
	a.add("deactivated@example.com", &a.stored)
	a.add("deleted@example.com", &a.stored)
	a.add("provider@example.com", nil)
	a.exec(`update auth.users set deactivated_at = now() where email like 'deactivated%'`)
	a.exec(`update auth.users set deleted_at = now() where email like 'deleted%'`)
	for i, email := range []string{"deactivated@example.com", "deleted@example.com", "provider@example.com", "unknown@example.com", "", "\x00", strings.Repeat("a", 9999)} {
		a.want(email, a.try("192.0.2.1", email, password), "wrong")
		if n := a.count(`select count(*) from auth.security_events where kind = 'sign_in_failed'`); n != i+1 {
			t.Errorf("%.30q: %d failures in the list, want %d", email, n, i+1)
		}
	}
}

func TestSession(t *testing.T) {
	a := people(t, "session")
	alive := func(token string) bool {
		_, err := a.Session(t.Context(), token)
		if err != nil && !errors.Is(err, ErrRefused) {
			t.Fatal(err)
		}
		return err == nil
	}
	start := a.clock
	for name, spoil := range map[string]func(token string) string{
		"nothing wrong": func(token string) string { return token },
		"changed":       func(token string) string { return map[bool]string{true: "B", false: "A"}[token[0] == 'A'] + token[1:] },
		"cut":           func(token string) string { return token[:len(token)-1] },
		"empty":         func(string) string { return "" },
		"the hash that a thief of the database has": func(token string) string { return string(hash(token)) },
		"ended by signing out": func(token string) string {
			if err := a.SignOut(t.Context(), a.session(token)); err != nil {
				t.Fatal(err)
			}
			return token
		},
		"not used for 7 days": func(token string) string { a.clock = a.clock.Add(unusedLength); return token },
		"used every 6 days, after 30 days": func(token string) string {
			for range 4 {
				a.clock = a.clock.Add(6 * 24 * time.Hour)
				a.session(token)
			}
			a.clock = start.Add(SessionLength - time.Second)
			a.session(token)
			a.clock = start.Add(SessionLength)
			return token
		},
		"deactivated":       func(token string) string { a.exec(`update auth.users set deactivated_at = now()`); return token },
		"deleted":           func(token string) string { a.exec(`update auth.users set deleted_at = now()`); return token },
		"waits for a code":  func(token string) string { a.exec(`update auth.sessions set needs_totp = true`); return token },
		"belongs to an app": func(token string) string { a.exec(`update auth.sessions set kind = 'app'`); return token },
	} {
		a.clock = start
		a.exec(`update auth.users set deactivated_at = null, deleted_at = null`)
		a.exec(`delete from auth.sessions`)
		token, s := a.enter("192.0.2.1")
		if s.UserID != a.user || s.Email != "ann@example.com" || s.IsInstanceAdmin {
			t.Errorf("the session is %+v", s)
		}
		if a.count(`select count(*) from auth.sessions s where s::text like '%' || $1 || '%'`, token) != 0 {
			t.Error("the token stands in the database")
		}
		if got := alive(spoil(token)); got != (name == "nothing wrong") {
			t.Errorf("%s: works %t", name, got)
		}
	}

	a.clock = start
	a.exec(`update auth.users set deactivated_at = null, deleted_at = null`)
	a.exec(`delete from auth.sessions`)
	token, _ := a.enter("192.0.2.1")
	writes := 0
	for range 20 { // minutes
		a.clock = a.clock.Add(time.Minute)
		a.session(token)
		writes += a.count(`select count(*) from auth.sessions where last_seen_at = $1`, a.clock)
	}
	if writes != 4 {
		t.Errorf("the last use was written %d times in 20 minutes, want every five minutes", writes)
	}
}

// Somebody signs in with the old password while it is being changed. That session must not outlive the change.
func TestSignInDuringChangeOfPassword(t *testing.T) {
	a := people(t, "change_password_race")
	c := from("192.0.2.1")
	var s Session
	c.Token, s = a.enter("192.0.2.1")
	// The sign-in stands just before its commit.
	entering, err := a.admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entering.Exec(t.Context(), `insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at)
		select id, 'web', 'x', '2028-01-01', '2028-01-01' from auth.users where id = $1 for share`, a.user); err != nil {
		t.Fatal(err)
	}
	changed := make(chan error, 1)
	go func() {
		_, err := a.ChangePassword(t.Context(), c, s, password, "violet harbour ladder")
		changed <- err
	}()
	for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
		if err := entering.QueryRow(t.Context(), `select count(*) from pg_locks where not granted`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if len(changed) > 0 {
			t.Fatalf("it did not wait: %v", <-changed)
		}
	}
	if err := entering.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.want("change", <-changed, "ok")
	if n := a.count(`select count(*) from auth.sessions where ended_at is null`); n != 1 {
		t.Errorf("%d sessions go on, want the one in use", n)
	}
}

func TestChangePassword(t *testing.T) {
	a := people(t, "change_password")
	const next = "violet harbour ladder"
	c := from("192.0.2.1")
	change := func(s Session, present, next string) (err error) {
		c.Token, err = a.ChangePassword(t.Context(), c, s, present, next)
		return err
	}
	mine, s := a.enter("192.0.2.1")
	other, otherSession := a.enter("192.0.2.2")
	a.exec(`insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at) values ($1, 'app', 'x', '2028-01-01', '2028-01-01')`, a.user)

	a.clock = a.clock.Add(10*time.Minute + time.Second)
	if a.Confirmed(s) != ErrUnconfirmed {
		t.Error("the first password still counts as a confirmation")
	}
	_, err := a.confirm(mine, "guess")
	a.want("wrong confirmation", err, "wrong")
	if a.Confirmed(a.session(mine)) == nil {
		t.Error("a wrong password confirmed")
	}
	old := mine
	mine, err = a.confirm(old, password)
	a.want("confirmation", err, "ok")
	if again := a.session(mine); again.ID != s.ID || a.Confirmed(again) != nil {
		t.Errorf("the session after the confirmation: %+v", again)
	}
	// Two confirmations at the same moment: the second one comes with a token that has just ended.
	c.Token = old
	if _, err := a.Confirm(t.Context(), c, s, password); !errors.Is(err, ErrRefused) {
		t.Errorf("a confirmation with the old token: %v", err)
	}
	c.Token, s = mine, a.session(mine)
	if _, ok := errors.AsType[Invalid](change(s, password, "too short")); !ok {
		t.Error("a short password was accepted")
	}
	a.exec(`insert into auth.instance_settings (min_password_length) values (22)`)
	c.Token = mine
	if _, ok := errors.AsType[Invalid](change(s, password, next)); !ok {
		t.Error("the length from the settings does not count")
	}
	a.exec(`update auth.instance_settings set min_password_length = 8`)
	c.Token = mine
	if err := change(s, password, next); err != nil {
		t.Fatal(err)
	}

	a.session(c.Token) // goes on
	if _, err := a.Session(t.Context(), mine); !errors.Is(err, ErrRefused) {
		t.Errorf("the token from before: %v", err)
	}
	if _, err := a.Session(t.Context(), other); !errors.Is(err, ErrRefused) {
		t.Errorf("the other session: %v", err)
	}
	if n := a.count(`select count(*) from auth.sessions where ended_at is null`); n != 1 {
		t.Errorf("%d sessions go on, want the one in use", n)
	}
	a.want("old password", a.try("192.0.2.1", "ann@example.com", password), "wrong")
	a.want("new password", a.try("192.0.2.1", "ann@example.com", next), "ok")
	// Its request was under way when the session ended.
	c.Token = other
	if err := change(otherSession, next, "back to the thief again"); !errors.Is(err, ErrRefused) {
		t.Errorf("a session that has ended changed the password: %v", err)
	}
	a.want("new password still", a.try("192.0.2.1", "ann@example.com", next), "ok")
}

// Somebody signs in while the password is changed or the account is closed. No session may come out of it.
func TestSignInDuringChange(t *testing.T) {
	a := people(t, "change_race")
	for _, change := range []string{"password_hash = 'another'", "deactivated_at = now()", "deleted_at = now()"} {
		a.exec(`update auth.users set password_hash = $1, deactivated_at = null, deleted_at = null`, a.stored)
		tx, err := a.admin.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), `update auth.users set `+change); err != nil {
			t.Fatal(err)
		}
		answer := make(chan error, 1)
		go func() { answer <- a.try("192.0.2.1", "ann@example.com", password) }()
		for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
			if err := tx.QueryRow(t.Context(), `select count(*) from pg_locks where not granted`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-answer:
				t.Fatalf("%s: the sign-in did not wait: %v", change, err)
			default:
			}
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		a.want(change, <-answer, "wrong")
		if n := a.count(`select count(*) from auth.sessions`); n != 0 {
			t.Errorf("%s: %d sessions", change, n)
		}
	}
}

func TestOwnAccount(t *testing.T) {
	a := people(t, "own_account")
	ctx, here := t.Context(), from("192.0.2.1")
	a.add("ben@example.com", &a.stored)
	bens, err := a.SignIn(ctx, here, "ben@example.com", password)
	benToken := bens.Token
	if err != nil {
		t.Fatal(err)
	}
	ben := a.session(benToken)
	var tokens [4]string
	var sessions [4]Session
	for i := range tokens {
		a.clock = a.clock.Add(time.Minute)
		tokens[i], sessions[i] = a.enter(fmt.Sprintf("192.0.2.%d", i+1))
	}
	s := sessions[0]

	list, err := a.Sessions(ctx, s)
	if err != nil || len(list) != 4 {
		t.Fatalf("%d sessions, %v", len(list), err)
	}
	if first, last := list[0], list[3]; first.Current || !last.Current || last.ID != s.ID || *last.DeviceName != "Firefox on Windows" ||
		last.Ip.String() != "192.0.2.1" || !first.LastSeenAt.Equal(a.clock) {
		t.Errorf("first %+v, last %+v", first, last)
	}
	for id, want := range map[uuid.UUID]error{ben.ID: access.ErrHidden, uuid.New(): access.ErrHidden, sessions[1].ID: nil} {
		if err := a.EndSession(ctx, here, s, id); !errors.Is(err, want) {
			t.Errorf("ending %s: %v, want %v", id, err, want)
		}
	}
	if list, _ = a.Sessions(ctx, s); len(list) != 3 {
		t.Errorf("%d sessions after one was ended", len(list))
	}
	for range 2 { // the second time there is nothing to end and to tell
		if err := a.EndOtherSessions(ctx, here, s); err != nil {
			t.Fatal(err)
		}
	}
	for i, token := range append(tokens[:], benToken) {
		if _, err := a.Session(ctx, token); (err == nil) != (i == 0 || i == 4) {
			t.Errorf("session %d after ending the others: %v", i, err)
		}
	}

	a.want("wrong", a.try("192.0.2.1", "ann@example.com", "guess"), "wrong")
	_, err = a.Confirm(ctx, here, s, "guess")
	a.want("wrong confirmation", err, "wrong")
	here.Token = tokens[0]
	if _, err := a.ChangePassword(ctx, here, s, password, "violet harbour ladder"); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for before := uuid.Max; ; {
		page, err := a.SecurityEvents(ctx, a.user, before, 4)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page {
			kinds, before = append(kinds, e.Kind), e.ID
			if e.Ip == nil || *e.UserAgent != firefox || e.CreatedAt.After(a.clock) {
				t.Errorf("event %+v", e)
			}
		}
		if len(page) < 4 {
			break
		}
	}
	if got, want := strings.Join(kinds, " "), "password_changed confirm_failed sign_in_failed sessions_ended session_ended sign_in sign_in sign_in sign_in"; got != want {
		t.Errorf("events: %s\nwant: %s", got, want)
	}
}

func TestProfile(t *testing.T) {
	a := people(t, "profile")
	ctx := t.Context()
	a.exec(`with w as (insert into workspaces (name, slug, deleted_at) values ('Zoo', 'zoo', null), ('Atelier', 'atelier', null), ('Gone', 'gone', now()), ('Left', 'left', null) returning *)
		insert into workspace_members (workspace_id, user_id, role, removed_at) select id, $1, case slug when 'zoo' then 'owner' else 'member' end, case slug when 'left' then now() end from w`, a.user)
	name, long, lines, empty, english, zone := " Änn B. ", strings.Repeat("ä", 101), "a\nb", " ", "en", "Asia/Calcutta"
	if err := a.ChangeProfile(ctx, a.user, ProfileChange{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if err := a.ChangeProfile(ctx, a.user, ProfileChange{Language: &english, TimeZone: &zone}); err != nil {
		t.Fatal(err)
	}
	for field, change := range map[string]ProfileChange{
		"name":                 {Name: &long, TimeZone: &zone},
		"name ":                {Name: &lines},
		"name  ":               {Name: &empty},
		"locale":               {Language: &zone},
		"timezone":             {TimeZone: &english},
		"timezone ":            {TimeZone: new("Local")},
		"timezone  ":           {TimeZone: new("")},
		"timezone   ":          {TimeZone: new("../../etc/passwd")},
		"name locale timezone": {Name: &empty, Language: &empty, TimeZone: &empty},
	} {
		faults, _ := errors.AsType[Invalid](a.ChangeProfile(ctx, a.user, change))
		var got []string
		for _, f := range faults {
			got = append(got, f.Field)
		}
		if strings.Join(got, " ") != strings.TrimSpace(field) {
			t.Errorf("refused %q, want %q", got, field)
		}
	}
	p, err := a.Profile(ctx, a.user)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Änn B." || p.Email != "ann@example.com" || p.Locale != "en" || p.Timezone != zone || p.IsInstanceAdmin {
		t.Errorf("profile %+v", p.ProfileOfRow)
	}
	if w := p.Workspaces; len(w) != 2 || w[0].Slug != "atelier" || w[0].Role != "member" || w[1].Name != "Zoo" || w[1].Role != "owner" {
		t.Errorf("workspaces %+v", w)
	}
}

func TestDevice(t *testing.T) {
	const webkit = "Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) "
	for agent, want := range map[string]string{
		firefox: "Firefox on Windows",
		fmt.Sprintf(webkit, "Windows NT 10.0; Win64; x64") + "Chrome/146.0.0.0 Safari/537.36 Edg/146.0.0.0":        "Edge on Windows",
		fmt.Sprintf(webkit, "Macintosh; Intel Mac OS X 10_15_7") + "Version/26.0 Safari/605.1.15":                  "Safari on Mac",
		fmt.Sprintf(webkit, "Linux; Android 16; Pixel 9") + "Chrome/146.0.0.0 Mobile Safari/537.36":                "Chrome on Android",
		fmt.Sprintf(webkit, "iPhone; CPU iPhone OS 26_0 like Mac OS X") + "CriOS/146.0 Mobile/15E148 Safari/604.1": "Chrome on iPhone",
		fmt.Sprintf(webkit, "X11; CrOS x86_64 14541.0.0") + "Chrome/146.0.0.0 Safari/537.36":                       "Chrome on ChromeOS",
		"curl/8.17.0": "",
		"":            "",
	} {
		if got := Device(agent); got != want {
			t.Errorf("%s: %q, want %q", agent, got, want)
		}
	}
	if got := (Client{UserAgent: strings.Repeat("ä", 200)[1:] + "\xff"}).agent(); len(got) > 300 || strings.ToValidUTF8(got, "?") != got {
		t.Errorf("the database would refuse %q", got)
	}
}

func TestMemory(t *testing.T) {
	a := people(t, "memory")
	a.exec(`update auth.users set password_hash = $1`, hashPassword(password))
	a.enter("192.0.2.1") // so that all connections and caches exist
	// What the program holds from the operating system.
	held := func() int64 {
		m := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
		metrics.Read(m)
		return int64(m[0].Value.Uint64() - m[1].Value.Uint64())
	}
	debug.FreeOSMemory()
	before, most := held(), int64(0)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			most = max(most, held())
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	for range 5 {
		if n := atOnce(20, func() bool { return a.try("192.0.2.1", "ann@example.com", password) == nil }); n != 20 {
			t.Errorf("%d of 20 people came in", n)
		}
	}
	close(stop)
	<-stopped
	const mb = 1 << 20
	t.Logf("%d MB more", (most-before)/mb)
	// 150 are allowed. Without the collection in compute it is 115 to 155, so 150 would notice that only sometimes.
	if most-before > 100*mb {
		t.Errorf("20 sign-ins at once took %d MB more, want at most 100", (most-before)/mb)
	}
}

// The last writing after a failed try must not hold the request for long, or hide why it failed.
func TestWritingThatHangs(t *testing.T) {
	a := people(t, "writing_hangs")
	hang := func(table string) {
		a.exec(`create or replace function public.hang() returns trigger language plpgsql as 'begin perform pg_sleep(30); return new; end'`)
		a.exec(`create trigger hang before insert or update on ` + table + ` for each row execute function public.hang()`)
	}
	within := func(what string, began time.Time) {
		t.Helper()
		if took := time.Since(began); took > 10*time.Second {
			t.Errorf("%s: %v", what, took)
		}
	}
	hang("auth.security_events")
	began := time.Now()
	if err := a.try("192.0.2.1", "ann@example.com", "guess"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("wrong password: %v", err)
	}
	within("wrong password", began)

	broken := errors.New("broken")
	err := a.MailAgain(t.Context(), uuid.New(), func() error {
		hang("auth.throttles")
		began = time.Now()
		return broken
	})
	if err != broken { // joined with the second fault it would be told as "busy"
		t.Errorf("mail again: %v", err)
	}
	within("mail again", began)
}

// Otherwise a guesser could keep the tries out of the list by hanging up.
func TestHangingUpIsNoWayOut(t *testing.T) {
	a := people(t, "hanging_up")
	lock, err := a.admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := lock.Exec(t.Context(), `lock table auth.security_events in exclusive mode`); err != nil {
		t.Fatal(err)
	}
	ctx, hangUp := context.WithCancel(t.Context())
	defer hangUp()
	done := make(chan error, 1)
	go func() {
		_, err := a.SignIn(ctx, from("192.0.2.1"), "ann@example.com", "guess")
		done <- err
	}()
	for waiting, end := 0, time.Now().Add(4*time.Second); waiting == 0; time.Sleep(5 * time.Millisecond) {
		if err := lock.QueryRow(t.Context(), `select count(*) from pg_locks where not granted`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(end) {
			t.Fatal("the try is not written")
		}
	}
	hangUp()
	time.Sleep(100 * time.Millisecond) // so that a cancelled try would end before the lock does
	if err := lock.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.want("hung up", <-done, "wrong")
	if n := a.count(`select count(*) from auth.security_events where kind = 'sign_in_failed'`); n != 1 {
		t.Errorf("%d failed tries in the list, want 1", n)
	}

	ctx, hangUp = context.WithCancel(t.Context())
	defer hangUp()
	id := uuid.New()
	_ = a.MailAgain(ctx, id, func() error { hangUp(); return ctx.Err() })
	if n := a.count(`select hits from auth.throttles where key = $1`, invitationMail(id)); n != 0 {
		t.Errorf("a mail that was not sent counts %d", n)
	}
}
