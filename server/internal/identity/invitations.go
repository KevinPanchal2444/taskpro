package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

const (
	invitationWindow = time.Hour
	wrongInvitations = 20 // for a network
	mailsToConfirm   = 3  // for an invitation
)

// Invitation is what somebody with its link gets to know.
type Invitation struct {
	gen.InvitationOfRow
	Mailed bool // the link came by mail, so whoever has it reads the mail of the address
}

// CopyInvitation returns the secret part of a link that is handed over in another way than by mail.
func (a *Accounts) CopyInvitation(id uuid.UUID) (string, error) {
	return crypto.SignLink(a.secretKey, crypto.LinkInviteCopy, id)
}

// Invitation finds the invitation of a link. The error says why it cannot be accepted any more and whom to ask, but
// tells nothing about a link that was never valid.
func (a *Accounts) Invitation(ctx context.Context, c Client, token string) (i Invitation, err error) {
	now, key := a.now(), "invitation-network:"+network(c.IP)
	var wrong error
	err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
		// Counted as wrong first, as at the sign-in.
		if _, err := add(ctx, tx, key, now, upTo(wrongInvitations, invitationWindow, now)); err != nil {
			return err
		}
		i, err = a.findInvitation(ctx, tx, token, now)
		if _, ok := errors.AsType[Invalid](err); ok {
			wrong = err
			return nil // so that the count stays
		}
		if err != nil {
			return err
		}
		return tx.TakeBackThrottle(ctx, key)
	})
	if err == nil {
		err = wrong
	}
	if err == nil {
		err = i.over()
	}
	return i, err
}

func (a *Accounts) findInvitation(ctx context.Context, tx *db.Tx, token string, now time.Time) (i Invitation, err error) {
	id, err := crypto.OpenLink(a.secretKey, crypto.LinkInvite, token)
	i.Mailed = err == nil
	if errors.Is(err, crypto.ErrLink) {
		id, err = crypto.OpenLink(a.secretKey, crypto.LinkInviteCopy, token)
	}
	if err == nil {
		i.InvitationOfRow, err = tx.InvitationOf(ctx, gen.InvitationOfParams{ID: id, Now: now})
	}
	if errors.Is(err, crypto.ErrLink) || errors.Is(err, pgx.ErrNoRows) {
		return i, linkEnded()
	}
	return i, err
}

// over explains why an invitation cannot be accepted any more.
func (i Invitation) over() error {
	if i.State == "" {
		return nil
	}
	return Invalid{{"token", i.State, map[string]string{
		"used":              "This invitation was used already. If it was you, sign in. Otherwise ask " + i.whom() + " for a new one",
		"cancelled":         "This invitation was cancelled. Ask " + i.whom() + " for a new one",
		"too_old":           "This invitation is too old. Ask " + i.whom() + " for a new one",
		"workspace_deleted": fmt.Sprintf("The workspace %s was deleted. If you still need it, ask %s", i.Workspace, i.whom()),
	}[i.State]}}
}

func (i Invitation) whom() string {
	if i.PersonThere {
		return i.Person
	}
	return "somebody who manages " + i.Workspace // the one who invited has left
}

// Acceptance is how somebody accepts an invitation.
type Acceptance struct {
	Token   string
	Account string // new, password (of the account that has the address) or signed_in

	Name, Password string
	Session        *Session // nil: not signed in
	OtherAddress   bool     // the person knows that their account has another address than the invitation
	Mails          bool     // there is a mail server
}

// Accept lets somebody into a workspace. join makes them a member, in the same transaction. token is for the cookie; it
// is empty for somebody who was signed in. If joined is false, the address must be confirmed first: the invitation went
// there by mail, and its link does the rest.
func (a *Accounts) Accept(ctx context.Context, c Client, p Acceptance, join func(tx *db.Tx, i Invitation, user uuid.UUID) error) (i Invitation, token string, joined bool, err error) {
	if i, err = a.Invitation(ctx, c, p.Token); err != nil {
		return i, "", false, err
	}
	proven := i.Mailed
	switch p.Account {
	case "new":
		if i.HasAccount {
			return i, "", false, accountExists()
		}
	case "signed_in":
		if p.Session == nil {
			return i, "", false, ErrRefused
		}
		same := p.Session.Email == i.Email
		if !same && !p.OtherAddress {
			return i, "", false, Invalid{{"account", "other_address", fmt.Sprintf("You are signed in as %s, but the invitation is for %s", p.Session.Email, i.Email)}}
		}
		proven = proven || same
	case "password": // the account has the address
		proven = true
	default:
		return i, "", false, fmt.Errorf("unknown way to accept: %q", p.Account)
	}
	if !proven {
		return i, "", false, a.mailToConfirm(ctx, i, p.Mails)
	}

	// take runs person, which finds or makes the account, once the invitation is certain.
	take := func(tx *db.Tx, now time.Time, person func() (uuid.UUID, error)) (err error) {
		if err := tx.LockWorkspaceToJoin(ctx, i.WorkspaceID); err != nil {
			return err
		}
		// While it waited, somebody may have used or cancelled the invitation.
		if i, err = a.findInvitation(ctx, tx, p.Token, now); err != nil {
			return err
		}
		if err := i.over(); err != nil {
			return err
		}
		user, err := person()
		if err != nil {
			return err
		}
		if n, err := tx.UseInvitation(ctx, gen.UseInvitationParams{ID: i.ID, UserID: user, Now: &now}); err != nil {
			return err
		} else if n == 0 {
			return linkEnded()
		}
		return join(tx, i, user)
	}
	switch p.Account {
	case "new":
		name := strings.TrimSpace(p.Name)
		stored, err := a.checkNew(ctx, name, i.Email, p.Password)
		if err != nil {
			return i, "", false, err
		}
		now := a.now()
		err = a.db.Auth(ctx, func(tx *db.Tx) error {
			var user uuid.UUID
			err := take(tx, now, func() (_ uuid.UUID, err error) {
				user, err = tx.AddUser(ctx, gen.AddUserParams{Email: i.Email, Name: name, PasswordHash: stored, Now: now})
				if errors.Is(err, pgx.ErrNoRows) {
					err = accountExists()
				}
				return user, err
			})
			if err != nil {
				return err
			}
			token, err = start(ctx, tx, c, now, user, stored, "account_created")
			return err
		})
		return i, token, err == nil, err
	case "password":
		err = a.check(ctx, c, i.Email, p.Password, "sign_in_failed", func(tx *db.Tx, now time.Time, who gen.PasswordOfRow) error {
			err := take(tx, now, func() (uuid.UUID, error) { return who.ID, nil })
			if err != nil {
				return err
			}
			token, err = start(ctx, tx, c, now, who.ID, *who.PasswordHash, "sign_in")
			return err
		})
		return i, token, err == nil, err
	}
	err = a.db.Auth(ctx, func(tx *db.Tx) error {
		return take(tx, a.now(), func() (uuid.UUID, error) {
			alive, err := tx.SessionAlive(ctx, p.Session.ID)
			if err == nil && !alive {
				err = ErrRefused
			}
			return p.Session.UserID, err
		})
	})
	return i, "", err == nil, err
}

func accountExists() error {
	return Invalid{{"account", "exists", "This address has an account already. Sign in with its password"}}
}

// mailToConfirm sends the invitation to its address. Whoever opens the link in the mail has proved the address.
func (a *Accounts) mailToConfirm(ctx context.Context, i Invitation, mails bool) error {
	if !mails {
		return Invalid{{"token", "unconfirmed", "The address must be confirmed by mail first, but this server cannot send mail. Tell " + i.whom()}}
	}
	now := a.now()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		// Otherwise anybody with a copied link could fill the mailbox.
		if _, err := add(ctx, tx, "invitation-mail:"+i.ID.String(), now, upTo(mailsToConfirm, invitationWindow, now)); err != nil {
			return err
		}
		return tx.Queue(ctx, mail.Job{Mail: mail.Invitation, ID: i.ID})
	})
}
