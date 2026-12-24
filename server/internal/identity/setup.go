package identity

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// SetupOpen says whether nobody has set up this installation yet.
func (a *Accounts) SetupOpen(ctx context.Context) (bool, error) {
	state, err := a.setupState(ctx)
	return state.Open, err
}

// SetupToken makes the secret part of the address for the first set-up. It is empty once the set-up is complete.
func (a *Accounts) SetupToken(ctx context.Context) (string, error) {
	state, err := a.setupState(ctx)
	if err != nil || !state.Open {
		return "", err
	}
	return crypto.SignLink(a.secretKey, crypto.LinkSetup, state.FeedEpoch)
}

// setupState also makes the row that gives the installation its id. The server asks before it takes requests.
func (a *Accounts) setupState(ctx context.Context) (state gen.SetupStateRow, err error) {
	err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
		if err := tx.AddInstallation(ctx); err != nil {
			return err
		}
		state, err = tx.SetupState(ctx)
		return err
	})
	return state, err
}

// RecordSetupLink notes that somebody at the machine asked for the address.
func (a *Accounts) RecordSetupLink(ctx context.Context) error {
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		return record(ctx, tx, commandLine, a.now(), "setup_link_shown", nil, nil)
	})
}

// commandLine is the origin of what somebody does at the machine itself.
var commandLine = Client{UserAgent: "command line"}

// MakeAdmin lets somebody look after the installation, for when nobody is left who does.
func (a *Accounts) MakeAdmin(ctx context.Context, email string) error {
	now := a.now()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		user, err := tx.MakeAdmin(ctx, gen.MakeAdminParams{Email: normal(email), Now: now})
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("no active account has this address; check how it is written")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, commandLine, now, "made_admin", &user, nil)
	})
}

// FirstPerson is who sets up the installation. Token is from SetupToken.
type FirstPerson struct{ Token, Name, Email, Password string }

// SetUp creates the first account, which looks after the installation, and signs it in. workspace makes the first workspace
// in the same transaction. A wrong token, and every token after the set-up, is access.ErrHidden.
func (a *Accounts) SetUp(ctx context.Context, c Client, p FirstPerson, workspace func(tx *db.Tx, user uuid.UUID) error) (token string, err error) {
	state, err := a.setupState(ctx)
	if err != nil {
		return "", err
	}
	id, err := crypto.OpenLink(a.secretKey, crypto.LinkSetup, p.Token)
	if errors.Is(err, crypto.ErrLink) || err == nil && (id != state.FeedEpoch || !state.Open) {
		return "", access.ErrHidden
	}
	if err != nil {
		return "", err
	}
	name, email := strings.TrimSpace(p.Name), normal(p.Email)
	stored, err := a.checkNew(ctx, name, email, p.Password)
	if err != nil {
		return "", err
	}
	now := a.now()
	err = a.db.Auth(ctx, func(tx *db.Tx) error {
		// This comes first, because it makes another set-up at the same moment wait.
		n, err := tx.CompleteSetup(ctx, now)
		if err != nil {
			return err
		}
		if n == 0 {
			return access.ErrHidden
		}
		user, err := tx.AddFirstUser(ctx, gen.AddFirstUserParams{Email: email, Name: name, PasswordHash: stored, Now: now})
		if err != nil {
			return err
		}
		if err := workspace(tx, user); err != nil {
			return err
		}
		token, err = start(ctx, tx, c, now, user, stored, "setup_completed")
		return err
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// checkNew checks what a new account is made of and returns the password as it is stored.
func (a *Accounts) checkNew(ctx context.Context, name, email, password string) (stored string, err error) {
	var faults Invalid
	if !nameFits(name) {
		faults.Refuse("name", "invalid", nameRule)
	}
	if !isAddress(email) {
		faults.Refuse("email", "invalid", notAddress)
	}
	var shortest int32
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) { shortest, err = q.ShortestPassword(ctx); return err })
	if err != nil {
		return "", err
	}
	if weak, ok := errors.AsType[Invalid](checkPassword(password, int(shortest), name, email)); ok {
		faults = append(faults, weak...)
	}
	if faults != nil {
		return "", faults
	}
	return a.hashInTurn(ctx, password)
}
