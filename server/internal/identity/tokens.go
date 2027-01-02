package identity

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

const (
	// TokenMark is how every API token begins. Programs that look for lost secrets find them by it.
	TokenMark        = "tp_"
	longestTokenDays = 365
	mostTokens       = 50 // of one person at the same time
)

// Token is what a request with an API token may do, and where.
type Token struct {
	ID, Workspace uuid.UUID
	Scope         string // read, write or manage
}

// NewToken is what somebody wishes for.
type NewToken struct {
	Workspace uuid.UUID
	Name      string
	Scope     string
	Days      int
}

// TokenSession finds out for whom an API token stands. The session has nothing that only a person has: it was never
// confirmed, and it administers no installation.
func (a *Accounts) TokenSession(ctx context.Context, token string) (s Session, t Token, err error) {
	now := a.now()
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) error {
		found, err := q.TokenInUse(ctx, gen.TokenInUseParams{TokenHash: hash(token), Now: now, Today: now.UTC().Truncate(24 * time.Hour)})
		if err != nil {
			return err
		}
		s = Session{UserID: found.UserID, Email: found.Email, Timezone: found.Timezone}
		t = Token{found.ID, found.WorkspaceID, found.Scope}
		if !found.NewDay {
			return nil
		}
		return q.TouchToken(ctx, gen.TouchTokenParams{ID: found.ID, Now: &now})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, Token{}, ErrRefused
	}
	return s, t, err
}

// Tokens lists what the person has made and not revoked.
func (a *Accounts) Tokens(ctx context.Context, s Session) (list []gen.TokensOfRow, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		list, err = q.TokensOf(ctx, gen.TokensOfParams{UserID: s.UserID, Now: a.now()})
		return err
	})
	return list, err
}

// AddToken makes a token and returns it. Nobody can read it again later: only its hash is stored.
func (a *Accounts) AddToken(ctx context.Context, c Client, s Session, wish NewToken, from feed.Origin) (token string, err error) {
	if err := a.Confirmed(s); err != nil {
		return "", err
	}
	wish.Name = strings.TrimSpace(wish.Name)
	var faults Invalid
	faults.CheckName("name", wish.Name, 80)
	if !slices.Contains([]string{"read", "write", "manage"}, wish.Scope) {
		faults.Refuse("scope", "invalid", "Choose read, write or manage")
	}
	if wish.Days < 1 || wish.Days > longestTokenDays {
		faults.Refuse("days", "invalid", "A token works for 1 to 365 days")
	}
	if len(faults) > 0 {
		return "", faults
	}
	now := a.now()
	token = TokenMark + newToken()
	err = a.db.Auth(ctx, func(tx *db.Tx) error {
		if _, err := tx.LockPerson(ctx, s.UserID); err != nil {
			return err
		}
		// Somebody who was thrown out a moment ago must not keep a way in.
		if alive, err := tx.SessionAlive(ctx, s.ID); err != nil {
			return err
		} else if !alive {
			return ErrRefused
		}
		may, err := tx.MayHaveToken(ctx, gen.MayHaveTokenParams{WorkspaceID: wish.Workspace, UserID: s.UserID, Now: now})
		if err != nil {
			return db.Found(err)
		}
		if !may.Allowed {
			return access.ErrForbidden
		}
		if may.Present >= mostTokens {
			return Invalid{{"name", "too_many", "You have 50 tokens. Please revoke one that you no longer need"}}
		}
		expires := now.AddDate(0, 0, wish.Days)
		id, err := tx.AddToken(ctx, gen.AddTokenParams{UserID: s.UserID, WorkspaceID: wish.Workspace, Name: wish.Name, TokenHash: hash(token), Scope: wish.Scope, Now: now, ExpiresAt: expires})
		if err != nil {
			return err
		}
		if err := record(ctx, tx, c, now, "token_created", &s.UserID, nil); err != nil {
			return err
		}
		return tell(ctx, tx, from, s.UserID, wish.Workspace, feed.TokenCreated{Token: id, Scopes: []string{wish.Scope}, ExpiresAt: expires})
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// RevokeToken ends one token of the person. The answer for one of somebody else is access.ErrHidden.
func (a *Accounts) RevokeToken(ctx context.Context, c Client, s Session, id uuid.UUID, from feed.Origin) error {
	now := a.now()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		if _, err := tx.LockPerson(ctx, s.UserID); err != nil { // before the token, as in endTokens
			return err
		}
		workspace, err := tx.RevokeToken(ctx, gen.RevokeTokenParams{ID: id, UserID: s.UserID, Now: &now})
		if err != nil {
			return db.Found(err)
		}
		if err := record(ctx, tx, c, now, "token_revoked", &s.UserID, nil); err != nil {
			return err
		}
		return tell(ctx, tx, from, s.UserID, workspace, feed.TokenRevoked{Token: id})
	})
}

// endTokens ends all tokens of somebody. The transaction has locked the person. by is who does it.
func endTokens(ctx context.Context, tx *db.Tx, c Client, now time.Time, by, user uuid.UUID) error {
	of, err := revokeAll(ctx, tx, now, user)
	if err != nil {
		return err
	}
	// Two at once take the counters of the workspaces in the same order, so they cannot wait for each other.
	workspaces := make([]uuid.UUID, 0, len(of))
	for workspace := range of {
		workspaces = append(workspaces, workspace)
	}
	slices.SortFunc(workspaces, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	for _, workspace := range workspaces {
		if err := tell(ctx, tx, feed.Origin{Via: "web", IP: c.IP}, by, workspace, of[workspace]...); err != nil {
			return err
		}
	}
	return nil
}

// revokeAll leaves it to the caller to tell the workspaces.
func revokeAll(ctx context.Context, tx *db.Tx, now time.Time, user uuid.UUID) (map[uuid.UUID][]feed.Kind, error) {
	ended, err := tx.RevokeTokensOf(ctx, gen.RevokeTokensOfParams{UserID: user, Now: &now})
	of := map[uuid.UUID][]feed.Kind{}
	for _, t := range ended {
		of[t.WorkspaceID] = append(of[t.WorkspaceID], feed.TokenRevoked{Token: t.ID})
	}
	return of, err
}

// tell writes events into the audit log of a workspace, in the name of somebody.
func tell(ctx context.Context, tx *db.Tx, from feed.Origin, user, workspace uuid.UUID, events ...feed.Kind) error {
	if err := tx.ActAs(ctx, gen.ActAsParams{UserID: user, WorkspaceID: workspace}); err != nil {
		return err
	}
	from.Workspace = workspace
	return feed.Add(ctx, tx, from, events...)
}
