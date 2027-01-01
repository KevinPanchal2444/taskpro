package identity

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
)

// The examples of RFC 6238, without the first two of their eight digits.
func TestCodesOfTheStandard(t *testing.T) {
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" // gitleaks:allow, stands in the RFC
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got, err := codeOf(secret, counterNow(time.Unix(at, 0))); got != want || err != nil {
			t.Errorf("at %d: %s %v, want %s", at, got, err, want)
		}
	}
}

// code is what the app of somebody shows, so many steps of 30 seconds from now.
func (a *accounts) code(secret string, steps int64) string {
	a.Helper()
	code, err := codeOf(secret, counterNow(a.clock)+steps)
	if err != nil {
		a.Fatal(err)
	}
	return code
}

// switchOn sets up the second step for Ann. The code of this moment is used up by it.
func (a *accounts) switchOn() (secret string, recovery []string) {
	a.Helper()
	token, s := a.enter(here)
	offered, err := a.BeginSecondStep(a.Context(), s)
	if err != nil {
		a.Fatal(err)
	}
	recovery, err = a.ActivateSecondStep(a.Context(), with(token), s, a.code(offered.Text, 0))
	if err != nil || len(recovery) != 10 {
		a.Fatal(recovery, err)
	}
	return offered.Text, recovery
}

func with(token string) Client {
	c := from(here)
	c.Token = token
	return c
}

// halfway enters the password only.
func (a *accounts) halfway(ip, want string) Client {
	a.Helper()
	s, err := a.SignIn(a.Context(), from(ip), "ann@example.com", password)
	if err != nil || s.Needs != want {
		a.Fatalf("after the password: %q %v, want %q", s.Needs, err, want)
	}
	if _, err := a.Session(a.Context(), s.Token); !errors.Is(err, ErrRefused) {
		a.Fatalf("the password alone opens the account: %v", err)
	}
	c := from(ip)
	c.Token = s.Token
	return c
}

// second enters a code and gives the code of the fault, "ok", or how long to wait.
func (a *accounts) second(c Client, code string) string {
	a.Helper()
	token, _, err := a.EnterCode(a.Context(), c, code)
	if err == nil {
		a.session(token)
		if _, err := a.Session(a.Context(), c.Token); !errors.Is(err, ErrRefused) {
			a.Errorf("the token from before the code works: %v", err)
		}
		return "ok"
	}
	return faultOf(err)
}

func faultOf(err error) string {
	if fault, ok := errors.AsType[Invalid](err); ok {
		return fault[0].Code
	}
	if many, ok := errors.AsType[TooMany](err); ok {
		return many.RetryAfter.String()
	}
	return fmt.Sprint(err)
}

func (a *accounts) expect(what, got, want string) {
	a.Helper()
	if got != want {
		a.Errorf("%s: %s, want %s", what, got, want)
	}
}

func TestSecondStep(t *testing.T) {
	a := people(t, "second_step")
	token, s := a.enter(here)
	offered, err := a.BeginSecondStep(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(offered.Address, "otpauth://totp/Taskpro:ann@example.com?") || !strings.Contains(offered.Address, offered.Text) || offered.Size < 21 || !strings.HasPrefix(offered.QR, "M0 0h7v1h-7z") {
		t.Errorf("%+v", offered)
	}
	if _, err := a.ActivateSecondStep(t.Context(), with(token), s, a.code(offered.Text, 5)); faultOf(err) != "wrong" {
		t.Errorf("a wrong first code: %v", err)
	}
	// Until the first code nothing changes.
	if s, err := a.SignIn(t.Context(), from(here), "ann@example.com", password); err != nil || s.Needs != "" {
		t.Fatal(s, err)
	}
	again, err := a.BeginSecondStep(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ActivateSecondStep(t.Context(), with(token), s, a.code(offered.Text, 0)); faultOf(err) != "wrong" {
		t.Errorf("a code for the secret before: %v", err)
	}
	if _, err := a.ActivateSecondStep(t.Context(), with(token), s, a.code(again.Text, 0)); err != nil {
		t.Fatal(err)
	}
	secret := again.Text
	if a.count(`select count(*) from auth.totp t where encode(t.secret_sealed, 'escape') like '%' || $1 || '%'`, secret) != 0 {
		t.Error("the secret stands in the database as it is")
	}
	if _, err := a.BeginSecondStep(t.Context(), s); faultOf(err) != "on" {
		t.Errorf("a new secret while it is on: %v", err)
	}

	a.expect("the code that has switched it on", a.second(a.halfway(here, NeedsCode), a.code(secret, 0)), "wrong")
	a.clock = a.clock.Add(time.Minute)
	c := a.halfway(here, NeedsCode)
	a.expect("no code", a.second(c, ""), "wrong")
	a.expect("two steps old", a.second(c, a.code(secret, -2)), "wrong")
	a.expect("two steps early", a.second(c, a.code(secret, 2)), "wrong")
	a.expect("with spaces", a.second(c, " "+a.code(secret, 0)[:3]+" "+a.code(secret, 0)[3:]), "ok")
	a.expect("the session before once more", a.second(c, a.code(secret, 1)), ErrRefused.Error())
	a.expect("the same code again", a.second(a.halfway(here, NeedsCode), a.code(secret, 0)), "wrong")
	a.expect("the one before it, which nobody has used", a.second(a.halfway(here, NeedsCode), a.code(secret, -1)), "wrong")
	a.expect("one step early", a.second(a.halfway(here, NeedsCode), a.code(secret, 1)), "ok")
	a.clock = a.clock.Add(5 * time.Minute)
	a.expect("one step late", a.second(a.halfway(here, NeedsCode), a.code(secret, -1)), "ok")

	c = a.halfway(here, NeedsCode)
	a.clock = a.clock.Add(stepLength)
	a.expect("ten minutes after the password", a.second(c, a.code(secret, 0)), ErrRefused.Error())
	c = a.halfway(here, NeedsCode)
	if err := a.GiveUp(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	a.expect("after giving up", a.second(c, a.code(secret, 0)), ErrRefused.Error())
	token, s = a.withCode(secret)
	if err := a.GiveUp(t.Context(), with(token)); err != nil {
		t.Fatal(err)
	}
	if list, err := a.Sessions(t.Context(), a.session(token)); err != nil || len(list) == 0 {
		t.Errorf("giving up ends a session that is complete: %v", err)
	}
	a.halfway(here, NeedsCode)
	before := len(must(a.Sessions(t.Context(), s)))
	a.halfway(here, NeedsCode)
	if now := len(must(a.Sessions(t.Context(), s))); now != before {
		t.Errorf("a session without the code is in the list: %d, before %d", now, before)
	}

	// What switches something needs the password of a moment ago.
	a.clock = a.clock.Add(confirmLength + time.Second)
	_, begin := a.BeginSecondStep(t.Context(), s)
	_, activate := a.ActivateSecondStep(t.Context(), with(token), s, "1")
	_, fresh := a.NewRecoveryCodes(t.Context(), with(token), s)
	for what, err := range map[string]error{"begin": begin, "activate": activate, "new codes": fresh, "remove": a.RemoveSecondStep(t.Context(), with(token), s)} {
		if !errors.Is(err, ErrUnconfirmed) {
			t.Errorf("%s: %v", what, err)
		}
	}
	token, s = a.withCode(secret)
	if err := a.RemoveSecondStep(t.Context(), with(token), s); err != nil {
		t.Fatal(err)
	}
	if err := a.RemoveSecondStep(t.Context(), with(token), s); !errors.Is(err, access.ErrHidden) {
		t.Errorf("removing it twice: %v", err)
	}
	if n := a.count(`select count(*) from auth.recovery_codes`); n != 0 {
		t.Errorf("%d recovery codes are left", n)
	}
	a.halfwayNone()
	for kind, want := range map[string]int{"second_step_on": 1, "second_step_off": 1} {
		if n := a.count(`select count(*) from auth.security_events where kind = $1`, kind); n != want {
			t.Errorf("%d events %s, want %d", n, kind, want)
		}
		if n := a.count(`select count(*) from river.river_job where args->>'mail' = $1`, kind); n != want {
			t.Errorf("%d mails %s, want %d", n, kind, want)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// withCode signs Ann in with both steps, a minute later, so that the code is a new one.
func (a *accounts) withCode(secret string) (string, Session) {
	a.Helper()
	a.clock = a.clock.Add(time.Minute)
	token, _, err := a.EnterCode(a.Context(), a.halfway(here, NeedsCode), a.code(secret, 0))
	if err != nil {
		a.Fatal(err)
	}
	return token, a.session(token)
}

func (a *accounts) halfwayNone() {
	a.Helper()
	if s, err := a.SignIn(a.Context(), from(here), "ann@example.com", password); err != nil || s.Needs != "" {
		a.Errorf("without a second step: %q %v", s.Needs, err)
	}
}

func TestSameCodeFromTwoPlaces(t *testing.T) {
	a := people(t, "same_code")
	secret, _ := a.switchOn()
	for range 10 {
		a.clock = a.clock.Add(time.Minute)
		a.exec(`delete from auth.throttles`)
		code := a.code(secret, 0)
		var all sync.WaitGroup
		answers := make([]string, 4)
		for i := range answers {
			c := a.halfway(fmt.Sprintf("192.0.2.%d", i+1), NeedsCode)
			all.Go(func() {
				_, _, err := a.EnterCode(t.Context(), c, code)
				answers[i] = faultOf(err)
			})
		}
		all.Wait()
		if got := strings.Count(strings.Join(answers, " "), "<nil>"); got != 1 {
			t.Errorf("one code lets in %d: %v", got, answers)
		}
	}
}

func TestGuessingCodes(t *testing.T) {
	a := people(t, "guessing_codes")
	secret, recovery := a.switchOn()
	a.clock = a.clock.Add(time.Hour)
	wrong := func() string { return a.code(secret, 50) }

	c := a.halfway(here, NeedsCode)
	for i := range 4 {
		a.expect(fmt.Sprint("wrong code ", i+1), a.second(c, wrong()), "wrong")
	}
	a.expect("the fifth", a.second(c, wrong()), "again")
	a.expect("the right one after it", a.second(c, a.code(secret, 0)), ErrRefused.Error())
	a.want("the password after it", a.try(here, "ann@example.com", password), "1m0s")
	a.clock = a.clock.Add(time.Minute)
	c = a.halfway(here, NeedsCode)
	a.expect("the sixth", a.second(c, wrong()), "wrong")
	a.expect("the wait doubles, although the password was right", a.second(c, a.code(secret, 0)), "2m0s")

	// From many networks, and with new passwords in between, as somebody does who reads the mails of the account.
	for i := 7; i <= wrongCodesDay; i++ {
		a.expect(fmt.Sprint("wrong code ", i), a.second(a.halfway(fmt.Sprintf("198.51.100.%d", i), NeedsCode), wrong()), "wrong")
		if i%5 == 0 {
			a.exec(`delete from auth.throttles where key like 'password%' or key like 'forgot%'`)
		}
	}
	a.expect("the right code after 20 wrong ones", a.second(a.halfway("203.0.113.1", NeedsCode), a.code(secret, 0)), "closed")
	a.expect("a wrong recovery code", a.second(a.halfway("203.0.113.1", NeedsCode), "aaaa-aaaa-aaaa-aaaa"), "wrong")
	a.expect("a recovery code", a.second(a.halfway("203.0.113.1", NeedsCode), recovery[0]), "ok")
	a.expect("the right code after that", a.second(a.halfway("203.0.113.1", NeedsCode), a.code(secret, 0)), "ok")

	a.clock = a.clock.Add(time.Minute)
	for range 2 {
		a.expect("wrong", a.second(a.halfway("203.0.113.2", NeedsCode), wrong()), "wrong")
	}
	a.exec(`update auth.throttles set hits = $1 where key like 'password-row:%'`, wrongInARow-1)
	a.expect("the hundredth in a row", a.second(a.halfway("203.0.113.3", NeedsCode), wrong()), "wrong")
	a.want("the password after it", a.try("203.0.113.4", "ann@example.com", password), "wrong")
	if n := a.count(`select count(*) from auth.security_events where kind = 'password_stopped'`); n != 1 {
		t.Errorf("%d times stopped", n)
	}
}

// A new password by mail does not take the place of the code, and does not set back how many codes were wrong.
func TestNewPasswordKeepsTheSecondStep(t *testing.T) {
	a := people(t, "reset_second_step")
	secret, _ := a.switchOn()
	a.clock = a.clock.Add(time.Minute)
	open := a.halfway(here, NeedsCode)
	for range 3 {
		a.expect("wrong", a.second(a.halfway("198.51.100.1", NeedsCode), a.code(secret, 50)), "wrong")
	}
	if err := a.forgot(here, "ann@example.com"); err != nil {
		t.Fatal(err)
	}
	const another = "nine loud lighthouses"
	if err := a.reset(a.mailed(resetLink), another); err != nil {
		t.Fatal(err)
	}
	a.expect("a sign-in from before the new password", a.second(open, a.code(secret, 0)), ErrRefused.Error())
	s, err := a.SignIn(t.Context(), from(here), "ann@example.com", another)
	if err != nil || s.Needs != NeedsCode {
		t.Errorf("after a new password: %q %v", s.Needs, err)
	}
	if n := a.count(`select hits from auth.throttles where key like 'codes:%'`); n != 3 {
		t.Errorf("%d wrong codes are remembered, want 3", n)
	}
	a.expect("the code", a.second(with(s.Token), a.code(secret, 0)), "ok")
}

func TestRecoveryCodes(t *testing.T) {
	a := people(t, "recovery_codes")
	secret, codes := a.switchOn()
	seen := map[string]bool{}
	for _, code := range codes {
		seen[code] = true
		if len(code) != 19 || a.count(`select count(*) from auth.recovery_codes r where r::text like '%' || $1 || '%'`, plainCode(code)) != 0 {
			t.Errorf("%q is stored as it is, or has another form", code)
		}
	}
	if len(seen) != 10 {
		t.Errorf("%d different codes", len(seen))
	}
	a.expect("in capitals and without hyphens", a.second(a.halfway(here, NeedsCode), strings.ToUpper(strings.ReplaceAll(codes[0], "-", " "))), "ok")
	a.expect("the same again", a.second(a.halfway(here, NeedsCode), codes[0]), "wrong")
	step, err := a.SecondStepOf(t.Context(), a.user)
	if err != nil || step.CodesLeft != 9 || step.ActivatedAt == nil {
		t.Errorf("%+v %v", step, err)
	}
	// That of somebody else.
	a.add("ben@example.com", &a.stored)
	a.exec(`insert into auth.recovery_codes (user_id, code_hash) select id, $1 from auth.users where email = 'ben@example.com'`, hash("bbbbbbbbbbbbbbbb"))
	a.expect("one of another person", a.second(a.halfway(here, NeedsCode), "bbbb-bbbb-bbbb-bbbb"), "wrong")

	token, s := a.withCode(secret)
	fresh, err := a.NewRecoveryCodes(t.Context(), with(token), s)
	if err != nil || len(fresh) != 10 {
		t.Fatal(fresh, err)
	}
	a.expect("an old one after new ones were made", a.second(a.halfway(here, NeedsCode), codes[1]), "wrong")
	a.expect("a new one", a.second(a.halfway(here, NeedsCode), fresh[9]), "ok")
	if n := a.count(`select count(*) from auth.recovery_codes where user_id <> $1`, a.user); n != 1 {
		t.Error("the codes of somebody else are gone")
	}

	// After a restore with another secret key nobody can check the codes of the app.
	a.exec(`update auth.totp set secret_sealed = 'x'`)
	a.clock = a.clock.Add(time.Minute)
	a.expect("a code of the app", a.second(a.halfway(here, NeedsCode), a.code(secret, 0)), "sealed")
	a.expect("a recovery code", a.second(a.halfway(here, NeedsCode), fresh[0]), "ok")
}

func TestSecondStepForEverybody(t *testing.T) {
	a := people(t, "second_step_required")
	a.exec(`insert into auth.instance_settings (totp_required) values (true) on conflict (only_row) do update set totp_required = true`)
	c := a.halfway(here, NeedsSetUp)
	a.expect("a code without a secret", a.second(c, "123456"), "again")
	offered, err := a.BeginAtSignIn(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	a.expect("a wrong code", a.second(c, a.code(offered.Text, 9)), "wrong")
	token, codes, err := a.EnterCode(t.Context(), c, a.code(offered.Text, 0))
	if err != nil || len(codes) != 10 {
		t.Fatal(codes, err)
	}
	a.session(token)

	// Somebody who knows only the password must not put an app of their own in the place of Ann's.
	a.clock = a.clock.Add(time.Minute)
	thief := a.halfway("198.51.100.1", NeedsCode)
	if _, err := a.BeginAtSignIn(t.Context(), thief); faultOf(err) != "on" {
		t.Errorf("a second app at the sign-in: %v", err)
	}
	// Nor after the setting was switched off and Ann has removed hers, with a sign-in from before.
	token, s := a.withCode(offered.Text)
	a.exec(`update auth.instance_settings set totp_required = false`)
	if err := a.RemoveSecondStep(t.Context(), with(token), s); err != nil {
		t.Fatal(err)
	}
	if _, err := a.BeginAtSignIn(t.Context(), thief); !errors.Is(err, ErrRefused) {
		t.Errorf("a set-up that nobody demands: %v", err)
	}
	a.expect("a code that nobody asks for", a.second(thief, "123456"), ErrRefused.Error())
}

// Whoever signs in through a provider is not asked here, and an account without a password cannot switch it on.
func TestSecondStepAndProviders(t *testing.T) {
	c := withProvider(t, "second_step_sso").connected()
	c.switchOn()
	done, err := c.through(c.id, ToSignIn, "", nil)
	c.ends("with a provider", done, err, "ann@example.com")
	s := c.session(done.Token)
	c.exec(`update auth.users set password_hash = null; delete from auth.totp`)
	if _, err := c.BeginSecondStep(t.Context(), s); faultOf(err) != "no_password" {
		t.Errorf("without a password: %v", err)
	}
}

func TestResettingTheSecondStep(t *testing.T) {
	a := people(t, "reset_totp")
	a.switchOn()
	for _, address := range []string{"nobody@example.com", ""} {
		if err := a.ResetSecondStep(t.Context(), address); err == nil {
			t.Errorf("%q: no fault", address)
		}
	}
	if err := a.ResetSecondStep(t.Context(), " ANN@example.com"); err != nil {
		t.Fatal(err)
	}
	a.halfwayNone()
	if err := a.ResetSecondStep(t.Context(), "ann@example.com"); err == nil || !strings.Contains(err.Error(), "no second step") {
		t.Errorf("twice: %v", err)
	}
}

// An invitation is accepted with the password only if the password is all that the account asks for.
func TestInvitationAndSecondStep(t *testing.T) {
	a := people(t, "invitation_second_step")
	secret, _ := a.switchOn()
	a.clock = a.clock.Add(time.Minute)
	token := a.invite("ann@example.com")
	joined := 0
	join := func(*db.Tx, Invitation, uuid.UUID) error { joined++; return nil }
	_, s, done, err := a.Accept(t.Context(), from(here), Acceptance{Token: token, Account: "password", Password: password}, join)
	if err != nil || done || joined != 0 || s.Needs != NeedsCode {
		t.Fatalf("with the password alone: joined %t, %q, %v", done, s.Needs, err)
	}
	full, _, err := a.EnterCode(t.Context(), with(s.Token), a.code(secret, 0))
	if err != nil {
		t.Fatal(err)
	}
	session := a.session(full)
	if _, _, done, err = a.Accept(t.Context(), with(full), Acceptance{Token: token, Account: "signed_in", Session: &session, SignedInAs: "ann@example.com"}, join); err != nil || !done || joined != 1 {
		t.Errorf("after the code: %t %d %v", done, joined, err)
	}
}

// invite writes an invitation and gives the token of its mail.
func (a *accounts) invite(email string) string {
	a.Helper()
	id, place := uuid.New(), uuid.New()
	a.exec(`insert into workspaces (id, name, slug) values ($1, 'Blue Door', 'blue-door')`, place)
	a.exec(`insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values ($1, $2, $3, 'member', $4, $5)`, id, place, email, a.user, a.clock.Add(time.Hour))
	token, err := crypto.SignLink(secretKey, crypto.LinkInvite, id)
	if err != nil {
		a.Fatal(err)
	}
	return token
}

func TestOlderSessionsEndWithTheSecondStep(t *testing.T) {
	a := people(t, "older_sessions")
	thief, _ := a.enter("198.51.100.1") // knows the password, before there is a second step
	a.switchOn()
	a.clock = a.clock.Add(time.Hour)
	if _, err := a.Session(t.Context(), thief); !errors.Is(err, ErrRefused) {
		t.Errorf("somebody who never entered a code is still signed in, and could switch the second step off: %v", err)
	}
}

func TestSigningInWhileSwitchingOn(t *testing.T) {
	a := people(t, "switching_on")
	_, s := a.enter(here)
	if _, err := a.BeginSecondStep(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	a.exec("begin") // as ActivateSecondStep does it
	a.exec("select 1 from auth.users where id = $1 for update", a.user)
	a.exec("update auth.totp set activated_at = now()")
	type result struct {
		s   Started
		err error
	}
	ended := make(chan result, 1)
	go func() {
		s, err := a.SignIn(t.Context(), from("198.51.100.1"), "ann@example.com", password)
		ended <- result{s, err}
	}()
	time.Sleep(time.Second)
	select {
	case r := <-ended:
		t.Fatalf("did not wait: %+v", r)
	default:
	}
	a.exec("commit")
	if r := <-ended; r.err != nil || r.s.Needs != NeedsCode {
		t.Errorf("a session that began after the second step was on needs %q (%v), want a code", r.s.Needs, r.err)
	}
}

func TestPasswordsSwitchedOffMeanwhile(t *testing.T) {
	a := people(t, "switched_off")
	secret, _ := a.switchOn()
	a.clock = a.clock.Add(time.Minute)
	c := a.halfway(here, NeedsCode)
	a.exec(`insert into auth.instance_settings (password_sign_in) values (false) on conflict (only_row) do update set password_sign_in = false`)
	if _, _, err := a.EnterCode(t.Context(), c, a.code(secret, 0)); !errors.Is(err, ErrRefused) {
		t.Errorf("a sign-in with a password ends with %v after passwords were switched off", err)
	}
}

func TestCodeWhileSwitchingOff(t *testing.T) {
	a := people(t, "code_switching_off")
	secret, _ := a.switchOn()
	token, s := a.withCode(secret)
	a.clock = a.clock.Add(time.Minute)
	c := a.halfway("198.51.100.1", NeedsCode)
	// Holds the code back between UseTotp and CompleteSession, so that the two meet for certain.
	a.exec("begin")
	a.exec("select 1 from auth.sessions where token_hash = $1 for update", hash(c.Token))
	code, removed := make(chan error, 1), make(chan error, 1)
	go func() { _, _, err := a.EnterCode(t.Context(), c, a.code(secret, 0)); code <- err }()
	time.Sleep(500 * time.Millisecond)
	go func() { removed <- a.RemoveSecondStep(t.Context(), with(token), s) }()
	time.Sleep(500 * time.Millisecond)
	a.exec("commit")
	for what, err := range map[string]error{"the code": <-code, "removing": <-removed} {
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// Many networks at the same moment get no more looks at a code than one after the other.
func TestManyCodesAtOnce(t *testing.T) {
	a := people(t, "many_codes")
	secret, _ := a.switchOn()
	a.clock = a.clock.Add(time.Hour)
	const many = 40
	var open []Client
	for i := range many {
		open = append(open, a.halfway(netip.AddrFrom4([4]byte{198, 51, 100, byte(i + 1)}).String(), NeedsCode))
	}
	answers := make(chan string, many)
	for _, c := range open {
		go func() {
			for {
				_, _, err := a.EnterCode(t.Context(), c, a.code(secret, 50))
				if !errors.Is(err, db.ErrBusy) {
					answers <- faultOf(err)
					return
				}
			}
		}()
	}
	seen := map[string]int{}
	for range many {
		seen[<-answers]++
	}
	if seen["wrong"] != wrongCodesDay || seen["closed"] != many-wrongCodesDay {
		t.Errorf("%v", seen)
	}
}

// Like TestInvitationAndSecondStep, but the second step is switched on while the password is being checked.
func TestInvitationWhileSwitchingOn(t *testing.T) {
	a := people(t, "invitation_switching")
	_, s := a.enter(here)
	if _, err := a.BeginSecondStep(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	token := a.invite("ann@example.com")
	joined := 0
	join := func(*db.Tx, Invitation, uuid.UUID) error { joined++; return nil }
	a.exec("begin") // as ActivateSecondStep does it
	a.exec("select 1 from auth.users where id = $1 for update", a.user)
	a.exec("update auth.totp set activated_at = now()")
	type result struct {
		needs string
		done  bool
		err   error
	}
	ended := make(chan result, 1)
	go func() {
		_, s, done, err := a.Accept(t.Context(), from("198.51.100.1"), Acceptance{Token: token, Account: "password", Password: password}, join)
		ended <- result{s.Needs, done, err}
	}()
	time.Sleep(time.Second)
	a.exec("commit")
	r := <-ended
	if r.err != nil || r.needs != NeedsCode || r.done || joined > 0 {
		t.Errorf("%+v, joined %d: the password alone must not accept it for somebody with a second step", r, joined)
	}
}

// A change of the address that somebody else began with the password would take the account away afterwards.
func TestAddressChangeEndsWithTheSecondStep(t *testing.T) {
	a := people(t, "address_second_step")
	token, s := a.enter("198.51.100.1")
	if err := a.ChangeAddress(t.Context(), with(token), s, "thief@example.com"); err != nil {
		t.Fatal(err)
	}
	a.switchOn()
	if err := a.ConfirmAddress(t.Context(), from("198.51.100.1"), a.mailed(confirmLink)); err == nil {
		t.Error("the change goes on")
	}
}

// Many rows refer to a person, such as the key of a request. Nobody who changes the person waits for those, because they
// could hold something else that this one needs next.
func TestReferencesHoldNobodyUp(t *testing.T) {
	a := people(t, "refers")
	token, s := a.enter(here)
	link, err := a.PasswordLink(t.Context(), "ann@example.com")
	if err != nil {
		t.Fatal(err)
	}
	a.exec("begin")
	a.exec("insert into idempotency_keys (user_id, key, request_hash) values ($1, '12345678', 'x')", a.user)
	for _, line := range []struct {
		what string
		do   func(ctx context.Context) error
	}{
		{"signing in", func(ctx context.Context) error {
			_, err := a.SignIn(ctx, from("198.51.100.1"), "ann@example.com", password)
			return err
		}},
		{"ending sessions", func(ctx context.Context) error { return a.EndOtherSessions(ctx, with(token), s) }},
		{"beginning the second step", func(ctx context.Context) error { _, err := a.BeginSecondStep(ctx, s); return err }},
		{"forgetting the password", func(ctx context.Context) error { return a.ForgotPassword(ctx, from(here), "ann@example.com", false) }},
		{"another link", func(ctx context.Context) error { link, err = a.PasswordLink(ctx, "ann@example.com"); return err }},
		{"a new password", func(ctx context.Context) error {
			return a.ResetPassword(ctx, from(here), link, "another long password of ann")
		}},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		if err := line.do(ctx); err != nil {
			t.Errorf("%s: %v", line.what, err)
		}
		cancel()
	}
	a.exec("rollback")
}

// Whoever runs the server takes the second step away at the moment at which somebody enters a code.
func TestResettingWhileEnteringACode(t *testing.T) {
	a := people(t, "resetting")
	a.switchOn()
	a.exec("insert into auth.throttles (key, hits, window_start) values ($1, 1, now()) on conflict (key) do nothing", codesOfDay(a.user))
	a.exec("begin") // EnterCode with its statements
	a.exec("delete from auth.throttles where key = $1", codesOfDay(a.user))
	ended := make(chan error, 1)
	go func() { ended <- a.ResetSecondStep(t.Context(), "ann@example.com") }()
	time.Sleep(500 * time.Millisecond)
	a.exec("select 1 from auth.users where id = $1 for no key update", a.user)
	a.exec("commit")
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

// Both end sessions of the same person, and must not take them in different orders.
func TestEndingSessionsWhileChangingThePassword(t *testing.T) {
	a := people(t, "ending_changing")
	keepToken, keep := a.enter(here)
	_, _ = a.enter("198.51.100.1")
	changingToken, changing := a.enter("198.51.100.2")
	if _, err := a.PasswordLink(t.Context(), "ann@example.com"); err != nil {
		t.Fatal(err)
	}
	a.exec("begin") // holds ChangePassword between its own session and the others: at the links
	a.exec("select 1 from auth.email_tokens for update")
	change, end := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := a.ChangePassword(t.Context(), with(changingToken), changing, password, nextPassword)
		change <- err
	}()
	time.Sleep(700 * time.Millisecond)
	go func() { end <- a.EndOtherSessions(t.Context(), with(keepToken), keep) }()
	time.Sleep(700 * time.Millisecond)
	a.exec("commit")
	if err := <-change; err != nil {
		t.Errorf("changing the password: %v", err)
	}
	if err := <-end; err != nil && !errors.Is(err, ErrRefused) {
		t.Errorf("ending the others: %v", err)
	}
}

// Otherwise it would set a password that does not count, and take the providers away, which are the only way in by then.
func TestLinkAfterPasswordsWereSwitchedOff(t *testing.T) {
	c := withProvider(t, "link_switched_off").connected()
	link, err := c.PasswordLink(t.Context(), "ann@example.com")
	if err != nil {
		t.Fatal(err)
	}
	c.exec("insert into auth.instance_settings (password_sign_in) values (false) on conflict (only_row) do update set password_sign_in = false")
	if err := c.ResetPassword(t.Context(), from(here), link, nextPassword); err == nil {
		t.Error("the link still works")
	}
	if n := c.count("select count(*) from auth.user_identities where user_id = $1", c.user); n != 1 {
		t.Errorf("%d connected accounts, want the one from before", n)
	}
}
