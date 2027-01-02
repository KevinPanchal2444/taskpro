// Package identity holds accounts and everything about signing in.
package identity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// ErrRefused is the only answer to a wrong code or token. The reason is not told, because it would help an attacker.
var ErrRefused = errors.New("sign-in refused")

// Apps signs in the phone and desktop apps: the browser hands them a one-time code, which they exchange for tokens.
type Apps struct {
	db                    *db.DB
	refreshKey, accessKey []byte
}

func NewApps(database *db.DB, secretKey []byte) (*Apps, error) {
	refresh, err := crypto.Derive(secretKey, crypto.TokenRefresh)
	if err != nil {
		return nil, err
	}
	access, err := crypto.Derive(secretKey, crypto.TokenAccess)
	if err != nil {
		return nil, err
	}
	return &Apps{database, refresh, access}, nil
}

// AppRequest is what an app asks for when it opens the browser.
type AppRequest struct {
	RedirectURI string
	Challenge   string // SHA-256 of a secret that only the app knows (PKCE)
	Device      string
}

var challengeForm = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// Check refuses requests that would send a code anywhere but to an app on this device.
func (r AppRequest) Check() error {
	if !challengeForm.MatchString(r.Challenge) || len(r.Device) > 100 || !isAppAddress(r.RedirectURI) {
		return ErrRefused
	}
	return nil
}

// isAppAddress accepts taskpro://auth and http://127.0.0.1:port/. Not "localhost": that name can point elsewhere.
func isAppAddress(address string) bool {
	if address == "taskpro://auth" {
		return true
	}
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && port > 0 && address == "http://127.0.0.1:"+strconv.FormatUint(port, 10)+"/"
}

type Tokens struct {
	Access    string
	Refresh   string
	ExpiresIn time.Duration // of the access token
}

// Allow makes the one-time code after the person has allowed the app in the browser. sso says whether the browser was
// signed in through single sign-on: then the app has to sign in again sooner.
func (a *Apps) Allow(ctx context.Context, user uuid.UUID, sso bool, r AppRequest) (code string, err error) {
	if err := r.Check(); err != nil {
		return "", err
	}
	code = newToken()
	err = a.db.Auth(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec(ctx, `
			insert into auth.auth_codes (code_hash, user_id, client_id, redirect_uri, code_challenge, device_name, through_sso, expires_at)
			values ($1, $2, 'taskpro-app', $3, $4, $5, $6, now() + interval '1 minute')`,
			hash(code), user, r.RedirectURI, r.Challenge, r.Device, sso)
		return err
	})
	return code, err
}

// Exchange turns a code into the tokens of a new session. A code can be tried once, also with a wrong secret.
func (a *Apps) Exchange(ctx context.Context, code, verifier, redirectURI string) (Tokens, error) {
	var tokens Tokens
	err := a.decide(ctx, func(tx *db.Tx) error {
		// The person before the code, like whoever ends everything of a person. Then no session begins that they miss.
		var user uuid.UUID
		err := tx.QueryRow(ctx, `select user_id from auth.auth_codes where code_hash = $1`, hash(code)).Scan(&user)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRefused
		}
		if err != nil {
			return err
		}
		if _, err := tx.LockPerson(ctx, user); err != nil {
			return err
		}
		var challenge, address string
		var device *string
		var sso bool
		err = tx.QueryRow(ctx, `
			update auth.auth_codes c set used_at = now() from auth.users u
			where c.code_hash = $1 and c.used_at is null and c.expires_at > now()
			  and u.id = c.user_id and u.deactivated_at is null and u.deleted_at is null
			returning c.code_challenge, c.redirect_uri, c.device_name, c.through_sso`,
			hash(code)).Scan(&challenge, &address, &device, &sso)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRefused
		}
		if err != nil {
			return err
		}
		secret := sha256.Sum256([]byte(verifier))
		if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(secret[:])), []byte(challenge)) != 1 || address != redirectURI {
			return ErrRefused
		}
		tokens = Tokens{Access: newToken(), Refresh: newToken()}
		var session uuid.UUID
		err = tx.QueryRow(ctx, `
			insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at, device_name, through_sso)
			values ($1, 'app', $2, now() + interval '15 minutes', now() + case when $4 then interval '30 days' else interval '180 days' end, $3, $4)
			returning id, token_expires_at - now()`,
			user, hash(tokens.Access), device, sso).Scan(&session, &tokens.ExpiresIn)
		if err != nil {
			return err
		}
		if err := addRefreshToken(ctx, tx, session, tokens.Refresh); err != nil {
			return err
		}
		return addEvent(ctx, tx, "app_sign_in", user, session)
	})
	return tokens, err
}

// Renew replaces both tokens. The new ones are worked out from the old one, so that a repeated request gets
// the same answer: phones lose answers when the network drops.
func (a *Apps) Renew(ctx context.Context, refresh string) (Tokens, error) {
	tokens := Tokens{Access: derive(a.accessKey, refresh), Refresh: derive(a.refreshKey, refresh)}
	err := a.decide(ctx, func(tx *db.Tx) error {
		var user, session uuid.UUID
		var used, repeated bool
		err := tx.QueryRow(ctx, `
			select s.user_id, s.id, r.used_at is not null, coalesce(r.used_at > now() - interval '30 seconds', false),
			       greatest(s.token_expires_at - now(), interval '0')
			from auth.refresh_tokens r join auth.sessions s on s.id = r.session_id join auth.users u on u.id = s.user_id
			where r.token_hash = $1 and s.ended_at is null and s.expires_at > now()
			  and (r.expires_at > now() or r.used_at is not null)
			  and u.deactivated_at is null and u.deleted_at is null
			for update of r, s`,
			hash(refresh)).Scan(&user, &session, &used, &repeated, &tokens.ExpiresIn)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrRefused
		case err != nil:
			return err
		case repeated:
			return nil
		case used: // somebody has a copy
			if _, err := tx.Exec(ctx, `update auth.sessions set ended_at = now() where id = $1`, session); err != nil {
				return err
			}
			if err := addEvent(ctx, tx, "token_reused", user, session); err != nil {
				return err
			}
			return ErrRefused
		}
		if _, err := tx.Exec(ctx, `update auth.refresh_tokens set used_at = now() where token_hash = $1`, hash(refresh)); err != nil {
			return err
		}
		if err := addRefreshToken(ctx, tx, session, tokens.Refresh); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			update auth.sessions set token_hash = $2, token_expires_at = now() + interval '15 minutes', last_seen_at = now()
			where id = $1 returning token_expires_at - now()`,
			session, hash(tokens.Access)).Scan(&tokens.ExpiresIn)
	})
	return tokens, err
}

// User says whose access token this is.
func (a *Apps) User(ctx context.Context, access string) (user uuid.UUID, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		user, err = q.UserOfAccessToken(ctx, hash(access))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrRefused
	}
	return user, err
}

// decide runs fn in a transaction and keeps what it wrote also when the answer is a refusal:
// a code that was tried stays used, a session that was ended stays ended.
func (a *Apps) decide(ctx context.Context, fn func(*db.Tx) error) error {
	var refused error
	err := a.db.Auth(ctx, func(tx *db.Tx) error {
		err := fn(tx)
		if errors.Is(err, ErrRefused) {
			refused = err
			return nil
		}
		return err
	})
	return errors.Join(err, refused)
}

func addRefreshToken(ctx context.Context, tx *db.Tx, session uuid.UUID, token string) error {
	_, err := tx.Exec(ctx, `
		insert into auth.refresh_tokens (token_hash, session_id, expires_at)
		select $1, id, least(now() + interval '30 days', expires_at) from auth.sessions where id = $2`, hash(token), session)
	return err
}

func addEvent(ctx context.Context, tx *db.Tx, kind string, user, session uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		insert into auth.security_events (kind, user_id, actor_id, data) values ($1, $2, $2, jsonb_build_object('session', $3::text))`,
		kind, user, session.String())
	return err
}

func newToken() string {
	return base64.RawURLEncoding.EncodeToString(random(32))
}

func derive(key []byte, token string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(token))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
