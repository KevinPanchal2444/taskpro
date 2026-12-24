// Package workspaces holds what people do with a workspace and its members.
package workspaces

import (
	"context"
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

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

// Actor is who changes something, where, and from which address.
type Actor struct {
	User, Workspace uuid.UUID
	IP              netip.Addr
}

// add writes the events of a change.
func (by Actor) add(ctx context.Context, tx *db.Tx, events ...feed.NewEvent) error {
	for i := range events {
		events[i].Via, events[i].IP = "web", &by.IP
	}
	_, err := feed.Add(ctx, tx.DBTX.(pgx.Tx), by.Workspace, events...)
	return err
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
		if n := utf8.RuneCountInString(name); n == 0 || n > 80 || strings.ContainsFunc(name, unicode.IsControl) {
			faults.Refuse("name", "invalid", "The name needs 1 to 80 characters, in one line")
		}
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
	return by.add(ctx, tx, feed.NewEvent{Kind: "member.joined", Audience: "members", Audit: true, PersonID: &by.User,
		Data: map[string]string{"role": "owner", "how": "created"}})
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
	changes := map[string][2]any{}
	note(changes, "name", was.Name, c.Name)
	note(changes, "slug", was.Slug, c.Slug)
	note(changes, "members_create_projects", was.MembersCreateProjects, c.MembersCreateProjects)
	note(changes, "members_create_tokens", was.MembersCreateTokens, c.MembersCreateTokens)
	if len(changes) == 0 {
		return nil
	}
	if err := done(tx.ChangeWorkspace(ctx, gen.ChangeWorkspaceParams(c))); err != nil {
		return err
	}
	return by.add(ctx, tx, feed.NewEvent{Kind: "workspace.updated", Audience: "workspace", Audit: true, Data: map[string]any{"changes": changes}})
}

func note[T comparable](changes map[string][2]any, field string, was T, becomes *T) {
	if becomes != nil && *becomes != was {
		changes[field] = [2]any{was, *becomes}
	}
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
	if err := by.add(ctx, tx, feed.NewEvent{Kind: "workspace.deleted", Audience: "members", Audit: true}); err != nil {
		return err
	}
	return done(tx.DeleteWorkspace(ctx))
}

// SetRole gives a member another role, or makes them an owner.
func SetRole(ctx context.Context, tx *db.Tx, by Actor, person uuid.UUID, role string) error {
	p := access.MembersManage
	if role == "owner" {
		p = access.OwnersManage
	}
	was, err := member(ctx, tx, p, person)
	if err != nil || was.Role == role && was.RoleID == nil {
		return err
	}
	return changeRole(ctx, tx, by, person, was.Role, role)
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
	return changeRole(ctx, tx, by, person, was.Role, "admin")
}

// member locks the workspace and finds a person who belongs to it now.
func member(ctx context.Context, tx *db.Tx, p access.Permission, person uuid.UUID) (was gen.RoleOfMemberRow, err error) {
	if err := lock(ctx, tx, p); err != nil {
		return was, err
	}
	was, err = tx.RoleOfMember(ctx, person)
	if errors.Is(err, pgx.ErrNoRows) {
		return was, access.ErrHidden
	}
	return was, err
}

func changeRole(ctx context.Context, tx *db.Tx, by Actor, person uuid.UUID, was, becomes string) error {
	if err := done(tx.ChangeRole(ctx, gen.ChangeRoleParams{UserID: person, Role: becomes})); err != nil {
		return err
	}
	return by.add(ctx, tx,
		feed.NewEvent{Kind: "member.role_changed", Audience: "members", Audit: true, PersonID: &person,
			Data: map[string]any{"changes": map[string][2]string{"role": {was, becomes}}}},
		feed.NewEvent{Kind: "access.changed", Audience: "person", PersonID: &person})
}

// Remove takes somebody out of the workspace.
func Remove(ctx context.Context, tx *db.Tx, by Actor, person uuid.UUID) error {
	if person == by.User {
		return Leave(ctx, tx, by)
	}
	if _, err := member(ctx, tx, access.MembersManage, person); err != nil {
		return err
	}
	if err := done(tx.RemoveMember(ctx, person)); err != nil {
		return err
	}
	return by.add(ctx, tx, removed(person, "removed"))
}

// Leave takes the person themselves out of the workspace.
func Leave(ctx context.Context, tx *db.Tx, by Actor) error {
	if err := lock(ctx, tx, access.WorkspaceRead); err != nil {
		return err
	}
	// The event comes first, because afterwards the database takes nothing more from this person.
	if err := by.add(ctx, tx, removed(by.User, "left")); err != nil {
		return err
	}
	return done(1, tx.LeaveWorkspace(ctx))
}

func removed(person uuid.UUID, how string) feed.NewEvent {
	return feed.NewEvent{Kind: "member.removed", Audience: "members", Audit: true, PersonID: &person, Data: map[string]string{"how": how}}
}
