package workspaces

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// Invited is what became of one address.
type Invited struct {
	Address   string // as it was typed
	Result    string // sent, invalid, member or invited; the others are set only for sent
	ID        uuid.UUID
	ExpiresAt time.Time
}

// Into is the project that an invitation leads to, beside the workspace. Both are nil for none.
type Into struct {
	Project *uuid.UUID
	Role    *string
}

func (i Into) check(ctx context.Context, tx *db.Tx, role string) error {
	switch {
	case (i.Project == nil) != (i.Role == nil):
		return identity.Invalid{{Field: "project_role", Code: "required", Message: "A project and the role in it belong together"}}
	case i.Project == nil && role == "guest":
		return identity.Invalid{{Field: "project_id", Code: "required", Message: "A guest sees only the projects they were invited to, so choose one"}}
	case i.Project == nil:
		return nil
	}
	err := tx.May(ctx, access.ProjectMembers, *i.Project)
	if errors.Is(err, access.ErrHidden) {
		return identity.Invalid{{Field: "project_id", Code: "unknown", Message: "This project does not exist here"}}
	}
	return err
}

// Invite invites those of the addresses that are right and new. Without a mail server nothing is sent, and the caller
// shows the links. An address that stands there twice is invited once. With feed.ErrUnchanged comes the answer too.
func Invite(ctx context.Context, tx *db.Tx, by Actor, addresses []string, role string, into Into, mails bool) ([]Invited, error) {
	if err := lock(ctx, tx, access.InvitationsManage); err != nil {
		return nil, err
	}
	if err := into.check(ctx, tx, role); err != nil {
		return nil, err
	}
	emails := make([]string, len(addresses)) // empty: not an address
	for i, typed := range addresses {
		if email, ok := identity.Address(typed); ok {
			emails[i] = email
		}
	}
	old, err := tx.CancelOldInvitations(ctx, emails)
	if err != nil {
		return nil, err
	}
	var events []feed.Kind
	for _, id := range old {
		events = append(events, feed.InvitationCancelled{Invitation: id})
	}
	rows, err := tx.TakenAddresses(ctx, emails)
	if err != nil {
		return nil, err
	}
	taken := map[string]string{"": "invalid"}
	for _, r := range rows {
		taken[r.Email] = r.Why
	}
	all := make([]Invited, len(addresses))
	for i, email := range emails {
		all[i] = Invited{Address: addresses[i], Result: taken[email]}
		if all[i].Result != "" {
			continue
		}
		row, err := tx.AddInvitation(ctx, gen.AddInvitationParams{Email: email, Role: role, Project: into.Project, ProjectRole: into.Role, Mailed: mails})
		if err != nil {
			return nil, done(0, err)
		}
		if err := send(ctx, tx, row.ID, mails); err != nil {
			return nil, err
		}
		taken[email] = "invited"
		all[i].Result, all[i].ID, all[i].ExpiresAt = "sent", row.ID, row.ExpiresAt
		events = append(events, feed.InvitationCreated{Invitation: row.ID, Project: into.Project, Role: role})
	}
	if events == nil {
		return all, feed.ErrUnchanged
	}
	return all, feed.Add(ctx, tx, by.Origin, events...)
}

func send(ctx context.Context, tx *db.Tx, id uuid.UUID, mails bool) error {
	if !mails {
		return nil
	}
	return tx.Queue(ctx, mail.Job{Mail: mail.Invitation, ID: id})
}

// Resend sends an open invitation again with a new end date. The database refuses it to those who could not send it.
func Resend(ctx context.Context, tx *db.Tx, id uuid.UUID, mails bool) (expiresAt time.Time, err error) {
	if err := lock(ctx, tx, access.InvitationsManage); err != nil {
		return expiresAt, err
	}
	expiresAt, err = tx.ProlongInvitation(ctx, gen.ProlongInvitationParams{ID: id, Mailed: mails})
	if errors.Is(err, pgx.ErrNoRows) {
		return expiresAt, access.ErrHidden
	}
	if err != nil {
		return expiresAt, done(1, err)
	}
	return expiresAt, send(ctx, tx, id, mails)
}

// CancelInvitation makes the link of an open invitation stop working.
func CancelInvitation(ctx context.Context, tx *db.Tx, by Actor, id uuid.UUID) error {
	if err := lock(ctx, tx, access.InvitationsManage); err != nil {
		return err
	}
	n, err := tx.CancelInvitation(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return access.ErrHidden
	}
	return feed.Add(ctx, tx, by.Origin, feed.InvitationCancelled{Invitation: id})
}

// Join makes the person a member who has accepted an invitation. identity.Accept calls it and holds the lock.
func Join(ctx context.Context, tx *db.Tx, by Actor, i identity.Invitation) error {
	role := i.Role
	if i.ProjectID != nil {
		// The invitation may be older than the moment in which the project became private or was archived.
		if err := tx.ActAs(ctx, gen.ActAsParams{UserID: i.InvitedBy, WorkspaceID: by.Workspace}); err != nil {
			return err
		}
		if may, err := tx.MayGiveIn(ctx, gen.MayGiveInParams{Project: *i.ProjectID, Role: *i.ProjectRole}); err != nil {
			return err
		} else if !may {
			return identity.Invalid{{Field: "token", Code: "cancelled", Message: "Whoever invited you can no longer add people to this project. Ask for a new invitation"}}
		}
	}
	n, err := tx.Join(ctx, gen.JoinParams{WorkspaceID: by.Workspace, UserID: by.User, Role: role})
	if err != nil {
		return err
	}
	if n == 0 {
		return identity.Invalid{{Field: "account", Code: "member", Message: "This account belongs to the workspace already"}}
	}
	if err := tx.ActAs(ctx, gen.ActAsParams{UserID: by.User, WorkspaceID: by.Workspace}); err != nil {
		return err
	}
	events := []feed.Kind{feed.MemberJoined{Person: by.User, Role: role, How: "invitation"}}
	if i.ProjectID != nil {
		if err := tx.JoinInvitedProject(ctx, gen.JoinInvitedProjectParams{WorkspaceID: by.Workspace, Project: *i.ProjectID, Person: by.User, Role: *i.ProjectRole}); err != nil {
			return err
		}
		events = append(events, feed.ProjectMemberAdded{Project: *i.ProjectID, Person: by.User, Role: *i.ProjectRole})
	}
	return feed.Add(ctx, tx, by.Origin, events...)
}

// JoinNew makes somebody a member whose account a provider of single sign-on has just made. Whoever set up the provider has
// chosen the workspace.
func JoinNew(ctx context.Context, tx *db.Tx, by Actor) error {
	if _, err := tx.Join(ctx, gen.JoinParams{WorkspaceID: by.Workspace, UserID: by.User, Role: "member"}); err != nil {
		return err
	}
	if err := tx.ActAs(ctx, gen.ActAsParams{UserID: by.User, WorkspaceID: by.Workspace}); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, feed.MemberJoined{Person: by.User, Role: "member", How: "provider"})
}
