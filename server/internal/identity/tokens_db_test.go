package identity

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

// place makes a workspace in which Ann is a member.
func (a *accounts) place(slug string) (id uuid.UUID) {
	a.Helper()
	if err := a.admin.QueryRow(a.Context(), `insert into workspaces (name, slug) values ($1, $1) returning id`, slug).Scan(&id); err != nil {
		a.Fatal(err)
	}
	a.exec(`insert into workspace_counters (workspace_id) values ($1) on conflict do nothing`, id)
	a.exec(`insert into workspace_members (workspace_id, user_id, role, joined_at) values ($1, $2, 'member', $3)`, id, a.user, a.clock.Add(-time.Hour))
	return id
}

func TestTokens(t *testing.T) {
	a := people(t, "tokens")
	ctx := t.Context()
	_, s := a.enter(here)
	one := a.place("one")
	from := feed.Origin{Via: "web"}
	make := func(name, scope string, days int) (string, error) {
		return a.AddToken(ctx, with(""), s, NewToken{one, name, scope, days}, from)
	}
	for _, c := range []struct {
		name, scope string
		days        int
		want        string
	}{{" ", "read", 1, "name invalid"}, {strings.Repeat("x", 81), "read", 1, "name invalid"}, {"x", "all", 1, "scope invalid"}, {"x", "read", 0, "days invalid"}, {"x", "read", 366, "days invalid"}} {
		if _, err := make(c.name, c.scope, c.days); code(err) != c.want {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if _, err := a.AddToken(ctx, with(""), s, NewToken{uuid.New(), "x", "read", 1}, from); !errors.Is(err, access.ErrHidden) {
		t.Errorf("for a workspace of others: %v", err)
	}
	token, err := make(" Nightly list ", "write", 30)
	if err != nil {
		t.Fatal(err)
	}
	works := func(when string, want bool) {
		t.Helper()
		who, got, err := a.TokenSession(ctx, token)
		if want && (err != nil || who.UserID != a.user || got.Workspace != one || got.Scope != "write" || !who.ConfirmedAt.IsZero() || who.IsInstanceAdmin) || !want && !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %+v %+v %v", when, who, got, err)
		}
		list, err := a.Tokens(ctx, s)
		if err != nil || len(list) == 1 && list[0].Works != want {
			t.Errorf("%s, in the list: %+v %v", when, list, err)
		}
	}
	a.exec(`update auth.users set is_instance_admin = true`)
	works("new", true)
	if n := a.count(`select count(*) from auth.api_tokens where name = 'Nightly list' and last_used_at = $1`, a.clock); n != 1 {
		t.Error("the first use is not written down")
	}
	a.clock = a.clock.Add(time.Minute)
	works("a minute later", true)
	if n := a.count(`select count(*) from auth.api_tokens where last_used_at = $1`, a.clock); n != 0 {
		t.Error("every use is written down, not only the first of a day")
	}
	for when, sql := range map[string][2]string{
		"the workspace is deleted": {`update workspaces set deleted_at = now()`, `update workspaces set deleted_at = null`},
		"members may have none":    {`update workspaces set members_create_tokens = false`, `update workspaces set members_create_tokens = true`},
		"the person has left":      {`update workspace_members set removed_at = now()`, `update workspace_members set removed_at = null`},
	} {
		a.exec(sql[0])
		works(when, false)
		a.exec(sql[1])
		works("no longer: "+when, true)
	}
	a.exec(`update auth.users set deactivated_at = now()`)
	if _, _, err := a.TokenSession(ctx, token); !errors.Is(err, ErrRefused) {
		t.Errorf("the token of a deactivated person: %v", err)
	}
	a.exec(`update auth.users set deactivated_at = null`)
	a.exec(`update workspaces set members_create_tokens = false`)
	if _, err := make("x", "read", 1); !errors.Is(err, access.ErrForbidden) {
		t.Errorf("where members may have none: %v", err)
	}
	a.exec(`update workspace_members set role = 'admin'`)
	works("an admin may always", true)
	a.exec(`update workspace_members set joined_at = $1`, a.clock.Add(time.Second))
	works("away and back again", false)
	a.exec(`update workspace_members set joined_at = $1`, a.clock.Add(-time.Hour))

	list, err := a.Tokens(ctx, s)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	other := s
	a.add("bob@example.com", &a.stored)
	if err := a.admin.QueryRow(ctx, `select id from auth.users where email = 'bob@example.com'`).Scan(&other.UserID); err != nil {
		t.Fatal(err)
	}
	if err := a.RevokeToken(ctx, with(""), other, list[0].ID, from); !errors.Is(err, access.ErrHidden) {
		t.Errorf("a token of somebody else: %v", err)
	}
	works("somebody else has tried to revoke it", true)
	if err := a.RevokeToken(ctx, with(""), s, list[0].ID, from); err != nil {
		t.Fatal(err)
	}
	works("revoked", false)
	if err := a.RevokeToken(ctx, with(""), s, list[0].ID, from); !errors.Is(err, access.ErrHidden) {
		t.Errorf("revoked twice: %v", err)
	}
	if n := a.count(`select count(*) from events where workspace_id = $1 and actor_id = $2 and is_audit and audience = 'admins' and subject_id = $3 and
		(kind = 'token.created' and data ->> 'scopes' = '["write"]' and data ? 'expires_at' or kind = 'token.revoked')`, one, a.user, list[0].ID); n != 2 {
		t.Errorf("%d entries in the audit log", n)
	}
	if n := a.count(`select count(*) from auth.security_events where kind in ('token_created', 'token_revoked') and user_id = $1`, a.user); n != 2 {
		t.Errorf("%d security events", n)
	}

	token, err = make("short", "write", 1)
	if err != nil {
		t.Fatal(err)
	}
	a.clock = a.clock.Add(24*time.Hour - time.Second)
	works("a second before its end", true)
	a.clock = a.clock.Add(time.Second)
	works("after its end", false)
	if _, err := make("x", "read", 1); !errors.Is(err, ErrUnconfirmed) {
		t.Errorf("confirmed a day ago: %v", err)
	}
}

func TestTooManyTokens(t *testing.T) {
	a := people(t, "tokens_many")
	_, s := a.enter(here)
	wish := NewToken{a.place("one"), "x", "read", 1}
	a.exec(`insert into auth.api_tokens (user_id, workspace_id, name, token_hash, scopes, expires_at, revoked_at)
		select $1, $2, 'x', sha256(n::text::bytea), '{read}', $3::timestamptz + case when n = 51 then '-1 hour' else '1 hour' end::interval, case when n = 52 then now() end from generate_series(1, 52) n`, a.user, wish.Workspace, a.clock)
	_, err := a.AddToken(t.Context(), with(""), s, wish, feed.Origin{Via: "web"})
	a.expect("the 51st that works", faultOf(err), "too_many")
	a.exec(`update auth.api_tokens set revoked_at = now() where token_hash = sha256('1')`)
	_, err = a.AddToken(t.Context(), with(""), s, wish, feed.Origin{Via: "web"})
	a.expect("after revoking one", faultOf(err), "<nil>")
}

// A session that was ended a moment ago makes no token, and a new password by mail ends those that a thief has made.
func TestTokensOfAThief(t *testing.T) {
	a := people(t, "tokens_thief")
	_, s := a.enter(here)
	var tokens []string
	for _, slug := range []string{"one", "two"} {
		token, err := a.AddToken(t.Context(), with(""), s, NewToken{a.place(slug), "x", "manage", 365}, feed.Origin{Via: "web"})
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, token)
	}
	a.want("forgot", a.forgot(here, "ann@example.com"), "ok")
	if err := a.reset(a.mailed(resetLink), nextPassword); err != nil {
		t.Fatal(err)
	}
	for _, token := range tokens {
		if _, _, err := a.TokenSession(t.Context(), token); !errors.Is(err, ErrRefused) {
			t.Errorf("after a new password: %v", err)
		}
	}
	if n := a.count(`select count(distinct workspace_id) from events where kind = 'token.revoked' and actor_id = $1`, a.user); n != 2 {
		t.Errorf("the audit logs of %d workspaces tell it, want 2", n)
	}
	if _, err := a.AddToken(t.Context(), with(""), s, NewToken{a.place("three"), "x", "read", 1}, feed.Origin{Via: "web"}); !errors.Is(err, ErrRefused) {
		t.Errorf("with a session that has ended: %v", err)
	}
}
