package identity

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
)

const nextPassword = "violet harbour ladder"

// mailed signs the newest link of a kind as the worker does, with the id from the queue.
func (a *accounts) mailed(l link) string {
	a.Helper()
	kind := map[link]string{resetLink: "reset_password", confirmLink: "confirm_address", stopLink: "address_changing"}[l]
	var id uuid.UUID
	if err := a.admin.QueryRow(a.Context(), `select args->>'id' from river.river_job where args->>'mail' = $1 order by id desc limit 1`, kind).Scan(&id); err != nil {
		a.Fatal(err)
	}
	return a.sign(l, id)
}

func (a *accounts) sign(l link, id uuid.UUID) string {
	a.Helper()
	token, err := crypto.SignLink(secretKey, l.key, id)
	if err != nil {
		a.Fatal(err)
	}
	return token
}

func (a *accounts) forgot(ip, email string) error {
	return a.ForgotPassword(a.Context(), from(ip), email, true)
}

func (a *accounts) reset(token, password string) error {
	return a.ResetPassword(a.Context(), from("192.0.2.1"), token, password)
}

func code(err error) string {
	if faults, ok := errors.AsType[Invalid](err); ok {
		return faults[0].Field + " " + faults[0].Code
	}
	return fmt.Sprint(err)
}

// All three kinds of links follow the same rules.
func TestLinks(t *testing.T) {
	a := people(t, "links")
	start := a.clock
	for _, c := range []struct {
		link   link
		length time.Duration
		use    func(token string) error
	}{
		{resetLink, time.Hour, func(token string) error { return a.reset(token, nextPassword) }},
		{confirmLink, 24 * time.Hour, func(token string) error { return a.ConfirmAddress(context.Background(), from("192.0.2.1"), token) }},
		{stopLink, 24 * time.Hour, func(token string) error { return a.StopAddressChange(context.Background(), from("192.0.2.1"), token) }},
	} {
		var s Session
		send := func() string {
			t.Helper()
			err := a.forgot("192.0.2.1", "ann@example.com")
			if err == nil && c.link != resetLink {
				err = a.ChangeAddress(t.Context(), from("192.0.2.1"), s, "new@example.com")
			}
			if err != nil {
				t.Fatal(err)
			}
			return a.mailed(c.link)
		}
		same := func(token string) string { return token }
		for name, spoil := range map[string]func(token string) string{
			"works": same,
			"works until the last second": func(token string) string {
				a.clock = a.clock.Add(c.length - time.Second)
				return token
			},
			"ended": func(token string) string { a.clock = a.clock.Add(c.length); return token },
			"used": func(token string) string {
				if err := c.use(token); err != nil {
					t.Fatal(err)
				}
				return token
			},
			"a newer one was sent": func(token string) string { send(); return token },
			"signed for another purpose": func(token string) string {
				return a.sign(map[link]link{resetLink: confirmLink, confirmLink: stopLink, stopLink: confirmLink}[c.link], uuid.MustParse(token[:36]))
			},
			"the row has another purpose": func(token string) string {
				a.exec(`update auth.email_tokens set purpose = case purpose when 'change_email' then 'stop_email_change' else 'change_email' end where id = $1`, token[:36])
				return token
			},
			"another signature": func(token string) string { return token[:37] + strings.Repeat("A", 43) },
			"only the id":       func(token string) string { return token[:36] },
			"empty":             func(string) string { return "" },
			"no such row":       func(string) string { return a.sign(c.link, uuid.New()) },
			"deactivated":       func(token string) string { a.exec(`update auth.users set deactivated_at = now()`); return token },
			"deleted":           func(token string) string { a.exec(`update auth.users set deleted_at = now()`); return token },
		} {
			a.clock = start
			a.exec(`truncate auth.throttles, auth.email_tokens, auth.sessions cascade`)
			a.exec(`update auth.users set email = 'ann@example.com', password_hash = $1, deactivated_at = null, deleted_at = null`, a.stored)
			_, s = a.enter("192.0.2.1")
			want := "token ended"
			if strings.HasPrefix(name, "works") {
				want = "<nil>"
			}
			if got := code(c.use(spoil(send()))); got != want {
				t.Errorf("%s, %s: %s, want %s", c.link.purpose, name, got, want)
			}
		}
		a.clock = start
		a.exec(`truncate auth.throttles, auth.email_tokens, auth.sessions cascade`)
		a.exec(`update auth.users set email = 'ann@example.com', password_hash = $1, deleted_at = null, deactivated_at = null`, a.stored)
		_, s = a.enter("192.0.2.1")
		token := send()
		if n := atOnce(5, func() bool { return c.use(token) == nil }); n != 1 {
			t.Errorf("%s: %d of 5 uses at the same moment worked, want 1", c.link.purpose, n)
		}
	}
}

func TestForgotPassword(t *testing.T) {
	a := people(t, "forgot")
	a.add("provider@example.com", nil)
	a.add("deactivated@example.com", &a.stored)
	a.add("deleted@example.com", &a.stored)
	a.exec(`update auth.users set deactivated_at = now() where email like 'deactivated%'`)
	a.exec(`update auth.users set deleted_at = now() where email like 'deleted%'`)
	links := map[string]int{"ann@example.com": 3, "provider@example.com": 3}
	for i, email := range []string{"ann@example.com", "provider@example.com", "deactivated@example.com", "deleted@example.com", "unknown@example.com", "\x00"} {
		for j := range 3 {
			a.want(email, a.forgot(fmt.Sprintf("192.0.2.%d", j+1), " "+strings.ToUpper(email)), "ok")
			a.clock = a.clock.Add(10 * time.Minute)
		}
		a.want(email+" a fourth time, from elsewhere", a.forgot("192.0.2.9", email), "30m0s")
		if n := a.count(`select count(*) from auth.email_tokens t join auth.users u on u.id = t.user_id where u.email = $1`, strings.Trim(email, "\x00")); n != links[email] {
			t.Errorf("%s: %d links, want %d", email, n, links[email])
		}
		// Also without an account, or the time would tell.
		if n := a.count(`select count(*) from river.river_job where args->>'mail' = 'reset_password'`); n != 3*(i+1) {
			t.Errorf("%q: %d jobs, want %d", email, n, 3*(i+1))
		}
		a.clock = a.clock.Add(30 * time.Minute)
		a.want(email+" an hour after the first", a.forgot("192.0.2.9", email), "ok")
		a.exec(`truncate auth.throttles, auth.email_tokens`)
		a.exec(`delete from river.river_job where id = (select max(id) from river.river_job)`)
	}
	for i := range 20 {
		a.want("one network", a.forgot("192.0.2.1", fmt.Sprintf("person%d@example.com", i)), "ok")
	}
	a.want("the 21st", a.forgot("192.0.2.1", "ann@example.com"), "1h0m0s")
	a.want("another network", a.forgot("192.0.2.2", "ann@example.com"), "ok")

	// Without a mail server nobody would get the new link, so the one from the command line goes on working.
	for _, mails := range []bool{false, true} {
		a.exec(`truncate auth.throttles`)
		link, err := a.PasswordLink(t.Context(), "ann@example.com")
		if err != nil {
			t.Fatal(err)
		}
		const rows = `select (select count(*) from river.river_job) + (select count(*) from auth.email_tokens)`
		before := a.count(rows)
		ask := func() error { return a.ForgotPassword(t.Context(), from("192.0.2.1"), "ann@example.com", mails) }
		for range 3 {
			a.want("forgot", ask(), "ok")
		}
		a.want("a fourth time", ask(), "1h0m0s")
		added, want := map[bool]int{false: 0, true: 6}[mails], map[bool]string{false: "<nil>", true: "token ended"}[mails]
		if n := a.count(rows) - before; n != added {
			t.Errorf("mail server %t: %d links and jobs were added, want %d", mails, n, added)
		}
		if got := code(a.reset(link, nextPassword)); got != want {
			t.Errorf("mail server %t: the link from the command line: %s, want %s", mails, got, want)
		}
	}
}

// Everybody locks the person before the links of the person. Otherwise two requests could wait for each other.
func TestForgotDuringReset(t *testing.T) {
	a := people(t, "forgot_during_reset")
	a.want("forgot", a.forgot("192.0.2.1", "ann@example.com"), "ok")
	tx, err := a.admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `select from auth.users for update`); err != nil {
		t.Fatal(err)
	}
	answer := make(chan error, 1)
	go func() { answer <- a.forgot("192.0.2.1", "ann@example.com") }()
	for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
		if err := tx.QueryRow(t.Context(), `select count(*) from pg_locks where not granted`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-answer:
			t.Fatalf("it did not wait: %v", err)
		default:
		}
	}
	if _, err := tx.Exec(t.Context(), `update auth.email_tokens set used_at = now()`); err != nil {
		t.Errorf("using the older link: %v", err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Error(err)
	}
	a.want("forgot meanwhile", <-answer, "ok")
}

// Browsers send a domain with other letters in its ASCII form, but only from fields for one address.
func TestDomainsWithOtherLetters(t *testing.T) {
	const ascii = "bob@xn--mnchen-3ya.example"
	for typed, want := range map[string]string{ // with "no: " in front, it is refused
		" Bob@MÜNCHEN.example": ascii, ascii: ascii, "bob@XN--MNCHEN-3YA.example": ascii, "bob@mu\u0308nchen.example": ascii,
		"jürgen@example.com": "jürgen@example.com", "bob@localhost": "bob@localhost", "Bob@my_office--1.example": "bob@my_office--1.example",
		"bob@\u00ad": "no: bob@", "bob@": "no: bob@", "bob": "no: bob",
		// As typed, so that addresses which nobody can have do not share their limits.
		"Bob@mün_chen.example": "no: bob@mün_chen.example", "bob@a\u2028b.example": "no: bob@a\u2028b.example",
	} {
		email, ok := Address(typed)
		if want, no := strings.CutPrefix(want, "no: "); email != want || ok == no {
			t.Errorf("%+q: %+q, %t, want %+q, %t", typed, email, ok, want, !no)
		}
	}
	// These become letters that are written from right to left, and idna would refuse its own answer.
	for _, sign := range "\u2135\u2136\u2137\u2138" {
		email, ok := Address("bob@a" + string(sign) + ".example")
		if again := normal(email); !ok || again != email {
			t.Errorf("%+q: %q, %t the first time and %q the second", sign, email, ok, again)
		}
	}
	a := people(t, "domains")
	a.exec(`update auth.users set email = $1`, ascii)
	for _, typed := range []string{"bob@münchen.example", ascii} {
		a.want("sign-in as "+typed, a.try("192.0.2.1", typed, password), "ok")
		a.want("forgot "+typed, a.forgot("192.0.2.1", typed), "ok")
		if _, err := a.PasswordLink(t.Context(), typed); err != nil {
			t.Error(err)
		}
		if err := a.MakeAdmin(t.Context(), typed); err != nil {
			t.Error(err)
		}
	}
	if n := a.count(`select count(*) from auth.email_tokens`); n != 4 {
		t.Errorf("%d links, want 4", n)
	}
	_, err := a.SignIn(t.Context(), from("192.0.2.1"), ascii, password)
	a.want("sign-in", err, "ok")
	s := Session{UserID: a.user, Email: ascii, ConfirmedAt: a.clock}
	if err := a.admin.QueryRow(t.Context(), `select id from auth.sessions limit 1`).Scan(&s.ID); err != nil {
		t.Fatal(err)
	}
	if got := code(a.ChangeAddress(t.Context(), from("192.0.2.1"), s, "bob@münchen.example")); got != "email unchanged" {
		t.Errorf("a change to the same address: %s", got)
	}
}

func TestResetPassword(t *testing.T) {
	a := people(t, "reset")
	first, s := a.enter("192.0.2.1")
	second, _ := a.enter("192.0.2.2")
	a.exec(`insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at) values ($1, 'app', 'x', '2028-01-01', '2028-01-01')`, a.user)
	if err := a.ChangeAddress(t.Context(), from("192.0.2.1"), s, "thief@example.com"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		a.want("guess", a.try("192.0.2.1", "ann@example.com", "guess"), "wrong")
	}
	a.exec(`update auth.throttles set hits = 99 where key = $1`, triesOf("ann@example.com", netip.MustParseAddr("192.0.2.1")).account)
	a.exec(`update auth.users set password_hash = null`) // as after 100 wrong ones
	a.want("forgot", a.forgot("192.0.2.1", "ann@example.com"), "ok")
	token := a.mailed(resetLink)
	if got := code(a.reset(token, "ann@example.com")); got != "password contains_name" {
		t.Errorf("a weak password: %s", got)
	}
	a.exec(`insert into auth.instance_settings (min_password_length) values (64)`)
	if got := code(a.reset(token, nextPassword)); got != "password too_short" {
		t.Errorf("the length from the settings: %s", got)
	}
	a.exec(`delete from auth.instance_settings`)
	if err := a.reset(token, nextPassword); err != nil {
		t.Fatalf("after refused passwords the link must still work: %v", err)
	}
	if n := a.count(`select count(*) from auth.sessions where ended_at is null`); n != 0 {
		t.Errorf("%d sessions go on", n)
	}
	for _, token := range []string{first, second} {
		if _, err := a.Session(t.Context(), token); !errors.Is(err, ErrRefused) {
			t.Errorf("an old session: %v", err)
		}
	}
	if got := code(a.ConfirmAddress(t.Context(), from("192.0.2.3"), a.mailed(confirmLink))); got != "token ended" {
		t.Errorf("the address that a thief asked for before: %s", got)
	}
	a.want("old password, now the first wrong one in a row", a.try("192.0.2.2", "ann@example.com", password), "wrong")
	a.want("new password, no wait", a.try("192.0.2.1", "ann@example.com", nextPassword), "ok")
	if n := a.count(`select count(*) from auth.security_events where kind = 'password_reset' and user_id = $1 and host(ip) = '192.0.2.1'`, a.user); n != 1 {
		t.Errorf("%d security events", n)
	}
}

func TestChangeAddress(t *testing.T) {
	a := people(t, "address")
	a.add("taken@example.com", &a.stored)
	ctx, here := t.Context(), from("192.0.2.1")
	token, s := a.enter("192.0.2.1")
	change := func(email string) error { return a.ChangeAddress(ctx, here, s, email) }
	address := func() (email string) {
		if err := a.admin.QueryRow(ctx, `select email from auth.users where id = $1`, a.user).Scan(&email); err != nil {
			t.Fatal(err)
		}
		return email
	}
	for email, want := range map[string]string{
		"": "email invalid", "ann": "email invalid", "Ann <new@example.com>": "email invalid", "a@example.com, b@example.com": "email invalid",
		"a@example.com\r\nBcc: b@example.com": "email invalid", strings.Repeat("a", 243) + "@example.com": "email invalid", " ANN@example.com": "email unchanged",
	} {
		if got := code(change(email)); got != want {
			t.Errorf("%.40q: %s, want %s", email, got, want)
		}
	}
	if n := a.count(`select count(*) from river.river_job`); n != 0 {
		t.Errorf("%d mails about refused addresses", n)
	}

	// Whoever asks cannot see that somebody has the address. Whoever reads its mail can.
	for i, email := range []string{"free@example.com", "taken@example.com"} {
		if err := change(email); err != nil {
			t.Fatal(err)
		}
		if n := a.count(`select count(*) from river.river_job j join auth.email_tokens t on t.id = (j.args->>'id')::uuid where t.used_at is null and t.new_email = $1`, email); n != 2 {
			t.Errorf("%s: %d mails, want 2", email, n)
		}
		if n := a.count(`select count(*) from auth.security_events where kind = 'address_change_started'`); n != i+1 {
			t.Errorf("%s: %d events", email, n)
		}
	}
	if err := a.ConfirmAddress(ctx, here, a.mailed(confirmLink)); err != ErrTaken || address() != "ann@example.com" {
		t.Errorf("an address that is taken: %v, now %s", err, address())
	}

	if err := change("New@example.com "); err != nil || address() != "ann@example.com" {
		t.Errorf("before the confirmation: %v, %s", err, address())
	}
	a.want("forgot", a.forgot("192.0.2.1", "ann@example.com"), "ok")
	confirm, stop, reset := a.mailed(confirmLink), a.mailed(stopLink), a.mailed(resetLink)
	if err := a.StopAddressChange(ctx, here, stop); err != nil {
		t.Fatal(err)
	}
	if got := code(a.ConfirmAddress(ctx, here, confirm)); got != "token ended" || address() != "ann@example.com" {
		t.Errorf("after the stop: %s, %s", got, address())
	}
	if err := change("new@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := a.ConfirmAddress(ctx, here, a.mailed(confirmLink)); err != nil || address() != "new@example.com" {
		t.Errorf("after the confirmation: %v, %s", err, address())
	}
	for name, err := range map[string]error{"stop": a.StopAddressChange(ctx, here, a.mailed(stopLink)), "a new password by the old address": a.reset(reset, nextPassword)} {
		if code(err) != "token ended" {
			t.Errorf("%s after the change: %v", name, err)
		}
	}
	a.want("the old address", a.try("192.0.2.1", "ann@example.com", password), "wrong")
	a.want("the new address", a.try("192.0.2.1", "new@example.com", password), "ok")
	for _, kind := range []string{"address_change_stopped", "address_changed"} {
		if n := a.count(`select count(*) from auth.security_events where kind = $1 and user_id = $2`, kind, a.user); n != 1 {
			t.Errorf("%d events %s", n, kind)
		}
	}

	// A new password ends a change that somebody else has begun.
	if err := change("thief@example.com"); err != nil {
		t.Fatal(err)
	}
	here.Token = token
	if _, err := a.ChangePassword(ctx, here, a.session(token), password, nextPassword); err != nil {
		t.Fatal(err)
	}
	if got := code(a.ConfirmAddress(ctx, here, a.mailed(confirmLink))); got != "token ended" {
		t.Errorf("after a new password: %s", got)
	}
	a.clock = a.clock.Add(10*time.Minute + time.Second)
	if err := change("late@example.com"); err != ErrUnconfirmed {
		t.Errorf("without a confirmation: %v", err)
	}
	s.ConfirmedAt = a.clock
	if err := a.SignOut(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := change("late@example.com"); !errors.Is(err, ErrRefused) {
		t.Errorf("a session that has ended: %v", err)
	}
}

// Each change sends two mails, one of them to an address that need not belong to the person.
func TestLimitForAddressChanges(t *testing.T) {
	a := people(t, "address_limit")
	_, s := a.enter("192.0.2.1")
	change := func(email string) error { return a.ChangeAddress(t.Context(), from("192.0.2.1"), s, email) }
	for i := range 5 {
		for email, want := range map[string]string{"nonsense": "email invalid", "ann@example.com": "email unchanged"} {
			if got := code(change(email)); got != want {
				t.Errorf("%s: %s, want %s", email, got, want)
			}
		}
		a.want("change", change(fmt.Sprintf("new%d@example.com", i)), "ok")
	}
	a.want("the sixth in an hour", change("new6@example.com"), "1h0m0s")
	if n := a.count(`select count(*) from river.river_job`); n != 10 {
		t.Errorf("%d mails, want 10", n)
	}
	a.clock = a.clock.Add(time.Hour)
	s.ConfirmedAt = a.clock
	a.want("an hour later", change("new6@example.com"), "ok")
}
