package identity

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

// ErrNeedsOwner means that a workspace with other people in it would have no active owner without this person.
var ErrNeedsOwner = errors.New("a workspace needs another owner first")

// BeforeDeleting says what stands in the way of deleting an account: the workspaces that have no other active owner, and
// whether nobody else could look after the installation.
func (a *Accounts) BeforeDeleting(ctx context.Context, user uuid.UUID) (owned []gen.OwnedWorkspacesRow, lastAdmin bool, err error) {
	err = a.db.Auth(ctx, func(tx *db.Tx) error {
		all, err := tx.OwnedWorkspaces(ctx, user)
		if err != nil {
			return err
		}
		owned = slices.DeleteFunc(all, func(w gen.OwnedWorkspacesRow) bool { return w.HasOther })
		p, err := tx.ProfileOf(ctx, user)
		if err != nil || !p.IsInstanceAdmin {
			return err
		}
		other, err := tx.OtherAdmin(ctx, user)
		lastAdmin = !other
		return err
	})
	return owned, lastAdmin, err
}

// DeleteAccount deletes the account of the person themselves. workspaces are those that they know will go with it, because
// nobody else is there.
func (a *Accounts) DeleteAccount(ctx context.Context, c Client, s Session, workspaces []uuid.UUID) error {
	if err := a.Confirmed(s); err != nil {
		return err
	}
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		if _, err := tx.LockInstance(ctx); err != nil { // as in administer, so that the last two administrators cannot go at once
			return err
		}
		return deletePerson(ctx, tx, c, a.now(), s, s.UserID, workspaces)
	})
}

// DeletePerson is DeleteAccount for an instance administrator, with the account of somebody else.
func (a *Accounts) DeletePerson(ctx context.Context, c Client, s Session, id uuid.UUID, workspaces []uuid.UUID) error {
	return a.administer(ctx, s, func(tx *db.Tx, now time.Time, _ InstanceSettings) error {
		if id == s.UserID {
			return Invalid{{"id", "self", "Delete your own account on the page of your account"}}
		}
		return deletePerson(ctx, tx, c, now, s, id, workspaces)
	})
}

// deletePerson takes somebody out of all workspaces and forgets who they were. What they have written stays.
func deletePerson(ctx context.Context, tx *db.Tx, c Client, now time.Time, by Session, person uuid.UUID, known []uuid.UUID) error {
	locked, err := tx.PlacesOf(ctx, person)
	if err != nil {
		return err
	}
	for _, w := range locked {
		if err := tx.LockWorkspaceToJoin(ctx, w.ID); err != nil {
			return err
		}
	}
	is, err := tx.PersonToChange(ctx, person)
	if err != nil {
		return db.Found(err)
	}
	if person == by.UserID {
		if alive, err := tx.SessionAlive(ctx, by.ID); err != nil {
			return err
		} else if !alive {
			return ErrRefused
		}
	}
	if is.IsInstanceAdmin {
		if other, err := tx.OtherAdmin(ctx, person); err != nil {
			return err
		} else if !other {
			return Invalid{{"is_instance_admin", "last", "The installation needs an instance administrator. Make somebody else one first"}}
		}
	}
	places, err := tx.PlacesOf(ctx, person) // again, because others may have changed something until the locks were there
	if err != nil {
		return err
	}
	for _, w := range places {
		if !slices.ContainsFunc(locked, func(l gen.PlacesOfRow) bool { return l.ID == w.ID }) {
			return db.ErrBusy // somebody has just added or invited this person there
		}
	}
	owned, err := tx.OwnedWorkspaces(ctx, person)
	if err != nil {
		return err
	}
	var alone []uuid.UUID
	for _, w := range owned {
		switch {
		case w.HasOther:
		case !w.Alone:
			return ErrNeedsOwner
		case !slices.Contains(known, w.WorkspaceID):
			return Invalid{{"workspaces", "required", "Nobody else is in the workspace " + w.Name + ", so it is deleted with the account. Send its id to say that you know"}}
		default:
			alone = append(alone, w.WorkspaceID)
		}
	}
	ended, err := revokeAll(ctx, tx, now, person)
	if err != nil {
		return err
	}
	if err := tx.DeleteWorkspacesOf(ctx, alone); err != nil {
		return err
	}
	if err := tx.LeaveEverywhere(ctx, person); err != nil {
		return err
	}
	if err := recordBy(ctx, tx, c, now, "account_deleted", by.UserID, person, nil); err != nil {
		return err
	}
	if err := tx.ForgetPerson(ctx, gen.ForgetPersonParams{Person: person, At: now}); err != nil {
		return err
	}
	// The events come last, because others also write their rows before they take the counter of the workspace.
	for _, w := range places {
		if w.IsDeleted {
			continue
		}
		events := ended[w.ID]
		if w.IsMember {
			events = append(events, feed.MemberRemoved{Person: person, Left: person == by.UserID})
		}
		for _, id := range w.Invitations {
			events = append(events, feed.InvitationCancelled{Invitation: id})
		}
		if slices.Contains(alone, w.ID) {
			events = append(events, feed.WorkspaceDeleted{})
		}
		if err := tell(ctx, tx, feed.Origin{Via: "web", IP: c.IP}, by.UserID, w.ID, events...); err != nil {
			return err
		}
	}
	return nil
}
