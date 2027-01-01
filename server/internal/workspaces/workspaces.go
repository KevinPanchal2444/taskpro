// Package workspaces holds what people do with a workspace and its members.
package workspaces

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

var (
	// ErrLastOwner means that a workspace would have no owner afterwards.
	ErrLastOwner = errors.New("a workspace needs an owner")
	// ErrSlugTaken is also the answer for a workspace that was deleted and can still be restored.
	ErrSlugTaken = errors.New("another workspace has this address part")
)

// Actor is who changes something, and where.
type Actor struct {
	User uuid.UUID
	feed.Origin
}

// lock lets the changes of a workspace and its members happen one after another. While it waited, the person may have
// lost the permission.
func lock(ctx context.Context, tx *db.Tx, p access.Permission) error {
	if err := tx.LockWorkspace(ctx); err != nil {
		return err
	}
	return tx.May(ctx, p, uuid.Nil)
}

// done turns the answer of the database to a change into ours. Its rules leave out the rows that the person may not
// change, and refuse values that they may not give.
func done(rows int64, err error) error {
	code, constraint := db.Refused(err)
	switch {
	case code == "42501", err == nil && rows == 0:
		return access.ErrForbidden
	case code == "23514" && constraint == "": // the trigger; a check has a name
		return ErrLastOwner
	case constraint == "workspaces_slug_key":
		return ErrSlugTaken
	}
	return err
}

// The pages of the web app. /w/new must stay free, and the others would look like them in a link.
var reserved = []string{"account", "admin", "app-sign-in", "confirm-email", "forgot-password", "inbox", "invite", "new",
	"projects", "reset", "search", "settings", "setup", "sign-in", "views"}

var slugForm = regexp.MustCompile(`^[a-z0-9](-?[a-z0-9])*$`)

// Change leaves unchanged what is nil.
type Change struct {
	Name, Slug                                 *string
	MembersCreateProjects, MembersCreateTokens *bool
}

// check also takes away spaces around the name.
func (c *Change) check() error {
	var faults identity.Invalid
	if c.Name != nil {
		name := strings.TrimSpace(*c.Name)
		faults.CheckName("name", name, 80)
		c.Name = &name
	}
	if c.Slug != nil {
		if s := *c.Slug; len(s) < 2 || len(s) > 40 || !slugForm.MatchString(s) {
			faults.Refuse("slug", "invalid", "Use 2 to 40 lower-case letters, digits and single hyphens between them")
		} else if slices.Contains(reserved, s) {
			faults.Refuse("slug", "reserved", "This word is needed for a page of its own")
		}
	}
	if faults != nil {
		return faults
	}
	return nil
}

// Create makes a workspace that belongs to a person, and chooses it for the rest of the transaction. The database decides
// who may.
func Create(ctx context.Context, tx *db.Tx, by Actor, name, slug string) error {
	c := Change{Name: &name, Slug: &slug}
	if err := c.check(); err != nil {
		return err
	}
	if err := tx.ActAs(ctx, gen.ActAsParams{UserID: by.User}); err != nil {
		return err
	}
	var err error
	if by.Workspace, err = tx.CreateWorkspace(ctx, gen.CreateWorkspaceParams{Name: *c.Name, Slug: slug}); err != nil {
		return done(0, err)
	}
	if err := tx.ActAs(ctx, gen.ActAsParams{UserID: by.User, WorkspaceID: by.Workspace}); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, feed.MemberJoined{Person: by.User, Role: "owner", How: "created"})
}

// Update changes the settings of the workspace. Of two at the same moment the last one wins, field by field.
func Update(ctx context.Context, tx *db.Tx, by Actor, c Change) error {
	if err := c.check(); err != nil {
		return err
	}
	if err := lock(ctx, tx, access.WorkspaceManage); err != nil {
		return err
	}
	was, err := tx.ShowWorkspace(ctx)
	if err != nil {
		return err
	}
	changes := feed.WorkspaceUpdated{Name: differs(was.Name, c.Name), Slug: differs(was.Slug, c.Slug),
		MembersCreateProjects: differs(was.MembersCreateProjects, c.MembersCreateProjects),
		MembersCreateTokens:   differs(was.MembersCreateTokens, c.MembersCreateTokens)}
	if changes == (feed.WorkspaceUpdated{}) {
		return feed.ErrUnchanged
	}
	if changes.Slug != nil {
		if err := done(tx.ChangeSlug(ctx, *c.Slug)); err != nil {
			return err
		}
	}
	if err := done(tx.ChangeWorkspace(ctx, gen.ChangeWorkspaceParams{Name: c.Name, MembersCreateProjects: c.MembersCreateProjects, MembersCreateTokens: c.MembersCreateTokens})); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, changes)
}

func differs[T comparable](was T, becomes *T) *[2]T {
	if becomes == nil || *becomes == was {
		return nil
	}
	return &[2]T{was, *becomes}
}

// Delete deletes the workspace if name is its name. It can be restored for 30 days.
func Delete(ctx context.Context, tx *db.Tx, by Actor, name string) error {
	if err := lock(ctx, tx, access.WorkspaceDelete); err != nil {
		return err
	}
	w, err := tx.ShowWorkspace(ctx)
	if err != nil {
		return err
	}
	if name != w.Name {
		return identity.Invalid{{Field: "name", Code: "wrong", Message: "This is not the name of the workspace"}}
	}
	// The event comes first, because afterwards nobody has access any more.
	if err := feed.Add(ctx, tx, by.Origin, feed.WorkspaceDeleted{}); err != nil {
		return err
	}
	return done(tx.DeleteWorkspace(ctx))
}

// SetRole gives a member another role, or makes them an owner.
func SetRole(ctx context.Context, tx *db.Tx, by Actor, person uuid.UUID, wish Wish) error {
	p := access.MembersManage
	if wish.Role == "owner" {
		p = access.OwnersManage
	}
	was, err := member(ctx, tx, p, person)
	if err != nil {
		return err
	}
	becomes, err := wish.Find(ctx, tx, "workspace")
	if err != nil {
		return err
	}
	if Same(was, becomes) {
		return feed.ErrUnchanged
	}
	return changeRole(ctx, tx, by, person, was, becomes)
}

// RemoveOwner makes an owner an admin.
func RemoveOwner(ctx context.Context, tx *db.Tx, by Actor, person uuid.UUID) error {
	was, err := member(ctx, tx, access.OwnersManage, person)
	if err != nil {
		return err
	}
	if was.Role != "owner" {
		return access.ErrHidden
	}
	return changeRole(ctx, tx, by, person, was, feed.Given{Role: "admin"})
}

// member locks the workspace and finds a person who belongs to it now.
func member(ctx context.Context, tx *db.Tx, p access.Permission, person uuid.UUID) (feed.Given, error) {
	if err := lock(ctx, tx, p); err != nil {
		return feed.Given{}, err
	}
	was, err := tx.RoleOfMember(ctx, person)
	if errors.Is(err, pgx.ErrNoRows) {
		return feed.Given{}, access.ErrHidden
	}
	return Given(was.Role, was.RoleID, was.RoleName), err
}

// withEnded adds the events for the open invitations of a person. The database cancels them together with the change that
// follows, and the lock lets no other invitation come between.
func withEnded(ctx context.Context, tx *db.Tx, person uuid.UUID, events ...feed.Kind) ([]feed.Kind, error) {
	ids, err := tx.OpenInvitationsBy(ctx, person)
	for _, id := range ids {
		events = append(events, feed.InvitationCancelled{Invitation: id})
	}
	return events, err
}

func changeRole(ctx context.Context, tx *db.Tx, by Actor, person uuid.UUID, was, becomes feed.Given) (err error) {
	events := []feed.Kind{feed.MemberRoleChanged{Person: person, Old: was, New: becomes}, feed.AccessChanged{Person: person}}
	if becomes.Role != "owner" { // an owner may give everything, so their invitations stay
		if events, err = withEnded(ctx, tx, person, events...); err != nil {
			return err
		}
	}
	if err := done(tx.ChangeRole(ctx, gen.ChangeRoleParams{UserID: person, Role: becomes.Role, RoleID: IDOf(becomes)})); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, events...)
}

// Remove takes somebody out of the workspace.
func Remove(ctx context.Context, tx *db.Tx, by Actor, person uuid.UUID) error {
	if person == by.User {
		return Leave(ctx, tx, by)
	}
	if _, err := member(ctx, tx, access.MembersManage, person); err != nil {
		return err
	}
	events, err := withEnded(ctx, tx, person, feed.MemberRemoved{Person: person})
	if err != nil {
		return err
	}
	if err := done(tx.RemoveMember(ctx, person)); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, events...)
}

// Leave takes the person themselves out of the workspace.
func Leave(ctx context.Context, tx *db.Tx, by Actor) error {
	if err := lock(ctx, tx, access.WorkspaceRead); err != nil {
		return err
	}
	events, err := withEnded(ctx, tx, by.User, feed.MemberRemoved{Person: by.User, Left: true})
	if err != nil {
		return err
	}
	// The events come first, because afterwards the database takes nothing more from this person.
	if err := feed.Add(ctx, tx, by.Origin, events...); err != nil {
		return err
	}
	return done(1, tx.LeaveWorkspace(ctx))
}
