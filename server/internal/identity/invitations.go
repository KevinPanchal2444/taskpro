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
	invitationMails  = 3  // for an invitation, after the first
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
	now, key := a.now(), "invitation-network:"+Network(c.IP)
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
	SignedInAs     string   // the address of the account that the person means, because another tab can have changed the session
	Mails          bool     // there is a mail server
}

// Accept lets somebody into a workspace. join makes them a member, in the same transaction. The token is empty for
// somebody who was signed in. If joined is false, something is missing: the code of the second step, after which they accept
// again, or else a proof of the address. Then the invitation went there by mail, and its link does the rest.
func (a *Accounts) Accept(ctx context.Context, c Client, p Acceptance, join func(tx *db.Tx, i Invitation, user uuid.UUID) error) (i Invitation, s Started, joined bool, err error) {
	if i, err = a.Invitation(ctx, c, p.Token); err != nil {
		return i, Started{}, false, err
	}
	proven := i.Mailed || !p.Mails // without a mail server nobody could prove an address, so whoever got the link by hand is trusted
	switch p.Account {
	case "new":
		if i.HasAccount {
			return i, Started{}, false, accountExists()
		}
		var counts bool
		if err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) { counts, err = q.PasswordsCount(ctx); return err }); err != nil {
			return i, Started{}, false, err
		}
		if !counts {
			return i, Started{}, false, Invalid{{"account", "no_passwords", "This server lets people in only through their organisation. Sign in there first, and open the link again"}}
		}
	case "signed_in":
		if p.Session == nil {
			return i, Started{}, false, ErrRefused
		}
		same := p.Session.Email == i.Email
		if p.SignedInAs != p.Session.Email {
			return i, Started{}, false, Invalid{{"account", "other_address", fmt.Sprintf("You are signed in as %s, and the invitation is for %s. Open its link again to choose", p.Session.Email, i.Email)}}
		}
		proven = proven || same
	case "password": // the account has the address
		proven = true
	default:
		return i, Started{}, false, fmt.Errorf("unknown way to accept: %q", p.Account)
	}
	if !proven {
		return i, Started{}, false, a.mailToConfirm(ctx, i)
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
			return i, Started{}, false, err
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
			s, err = start(ctx, tx, c, now, user, stored, "account_created")
			return err
		})
		return i, s, err == nil, err
	case "password":
		err = a.check(ctx, c, i.Email, p.Password, "sign_in_failed", func(tx *db.Tx, now time.Time, who gen.PasswordOfRow) error {
			if joined = !who.HasCode; joined { // a password alone must not change anything for somebody with a second step
				err := take(tx, now, func() (uuid.UUID, error) {
					// Asked again, because it could have been switched on while the password was compared.
					if _, err := tx.LockPerson(ctx, who.ID); err != nil {
						return who.ID, err
					}
					active, err := tx.TotpActive(ctx, who.ID)
					if err == nil && active {
						err = errCodeFirst
					}
					return who.ID, err
				})
				if joined = !errors.Is(err, errCodeFirst); joined && err != nil {
					return err
				}
			}
			s, err = start(ctx, tx, c, now, who.ID, *who.PasswordHash, "sign_in")
			return err
		})
		return i, s, joined && err == nil, err
	}
	err = a.db.Auth(ctx, func(tx *db.Tx) error {
		return take(tx, a.now(), func() (uuid.UUID, error) {
			// Otherwise the account could be deleted between the question and the commit.
			if _, err := tx.LockPerson(ctx, p.Session.UserID); err != nil {
				return p.Session.UserID, err
			}
			alive, err := tx.SessionAlive(ctx, p.Session.ID)
			if err == nil && !alive {
				err = ErrRefused
			}
			return p.Session.UserID, err
		})
	})
	return i, Started{}, err == nil, err
}

// errCodeFirst stops taking an invitation before anything is written.
var errCodeFirst = errors.New("the code comes first")

func accountExists() error {
	return Invalid{{"account", "exists", "This address has an account already. Sign in with its password"}}
}

// mailToConfirm sends the invitation to its address. Whoever opens the link in the mail has proved the address.
func (a *Accounts) mailToConfirm(ctx context.Context, i Invitation) error {
	now := a.now()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		// Otherwise anybody with a copied link could fill the mailbox.
		if err := countMail(ctx, tx, i.ID, now); err != nil {
			return err
		}
		return tx.Queue(ctx, mail.Job{Mail: mail.Invitation, ID: i.ID})
	})
}

// MailAgain runs send, which mails an invitation once more, unless that happened too often. If send fails, it does not
// count. send can wait long for the workspace, so no transaction is open here meanwhile.
func (a *Accounts) MailAgain(ctx context.Context, id uuid.UUID, send func() error) error {
	err := a.db.Auth(ctx, func(tx *db.Tx) error { return countMail(ctx, tx, id, a.now()) })
	if err != nil {
		return err
	}
	if err = send(); err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second) // also for somebody who has hung up
		defer cancel()
		// If this fails too, the person has one try less, and err stays what is told.
		_ = a.db.AuthQuery(ctx, func(q *gen.Queries) error { return q.TakeBackThrottle(ctx, invitationMail(id)) })
	}
	return err
}

func invitationMail(id uuid.UUID) string { return "invitation-mail:" + id.String() }

func countMail(ctx context.Context, tx *db.Tx, id uuid.UUID, now time.Time) error {
	_, err := add(ctx, tx, invitationMail(id), now, upTo(invitationMails, invitationWindow, now))
	return err
}
