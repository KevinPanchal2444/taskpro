// Package projects holds what people do with projects and with those who take part in them.
package projects

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// ErrKeyTaken is also the answer if the person cannot see the other project.
var ErrKeyTaken = errors.New("another project has this key")

// lock lets the changes of a workspace, its projects and their people happen one after another, because an invitation can
// depend on all three. While it waited, the person may have lost the permission.
func lock(ctx context.Context, tx *db.Tx, p access.Permission, project uuid.UUID) error {
	if err := tx.LockWorkspace(ctx); err != nil {
		return err
	}
	return tx.May(ctx, p, project)
}

// done turns the answer of the database to a change into ours.
func done(rows int64, err error) error {
	code, constraint := db.Refused(err)
	switch {
	case code == "42501", err == nil && rows == 0:
		return access.ErrForbidden
	case constraint == "projects_workspace_id_key_key":
		return ErrKeyTaken
	}
	return err
}

var keyForm = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

// New is a project that does not exist yet.
type New struct{ Key, Name, Visibility, DefaultRole string }

// Check looks at the name and the key. Whether the key is free shows only when the project is made.
func (p New) Check() error {
	var faults identity.Invalid
	faults.CheckName("name", strings.TrimSpace(p.Name), 120)
	if !keyForm.MatchString(p.Key) {
		faults.Refuse("key", "invalid", "Use 2 to 10 capital letters and digits, and begin with a letter")
	}
	if faults != nil {
		return faults
	}
	return nil
}

// Create makes a project. The person becomes its manager.
func Create(ctx context.Context, tx *db.Tx, by workspaces.Actor, p New) (uuid.UUID, error) {
	p.Name = strings.TrimSpace(p.Name)
	if err := p.Check(); err != nil {
		return uuid.Nil, err
	}
	if err := lock(ctx, tx, access.ProjectsCreate, uuid.Nil); err != nil {
		return uuid.Nil, err
	}
	id, err := tx.CreateProject(ctx, gen.CreateProjectParams{Key: p.Key, Name: p.Name, Visibility: p.Visibility, DefaultRole: p.DefaultRole,
		Statuses: []string{"To do", "In progress", "Done"}})
	if err != nil {
		return uuid.Nil, done(0, err)
	}
	return id, feed.Add(ctx, tx, by.Origin, feed.ProjectCreated{Project: id})
}

// Change leaves unchanged what is nil.
type Change struct {
	Name, Description, Visibility, DefaultRole *string
	Archived                                   *bool
}

func (c *Change) check() error {
	var faults identity.Invalid
	if c.Name != nil {
		name := strings.TrimSpace(*c.Name)
		faults.CheckName("name", name, 120)
		c.Name = &name
	}
	if c.Description != nil && utf8.RuneCountInString(*c.Description) > 20_000 {
		faults.Refuse("description", "too_long", "Use at most 20,000 characters")
	}
	if faults != nil {
		return faults
	}
	return nil
}

// may asks for what this change needs. Nothing in an archived project can change, except that it is brought back.
func (c Change) may(ctx context.Context, tx *db.Tx, project uuid.UUID) error {
	if c.Archived != nil && !*c.Archived && c == (Change{Archived: c.Archived}) {
		if may, err := tx.MayUnarchive(ctx, project); err != nil || may {
			return err
		}
		return access.ErrForbidden
	}
	if c.Name != nil || c.Description != nil || c.Archived != nil {
		if err := tx.May(ctx, access.ProjectManage, project); err != nil {
			return err
		}
	}
	if c.Visibility != nil || c.DefaultRole != nil {
		return tx.May(ctx, access.ProjectMembers, project)
	}
	return nil
}

// Update changes the settings of a project. Of two at the same moment the last one wins, field by field.
func Update(ctx context.Context, tx *db.Tx, by workspaces.Actor, project uuid.UUID, c Change) error {
	if err := c.check(); err != nil {
		return err
	}
	if err := lock(ctx, tx, access.ProjectRead, project); err != nil {
		return err
	}
	if err := c.may(ctx, tx, project); err != nil {
		return err
	}
	was, err := tx.ShowProject(ctx, project)
	if err != nil {
		return err
	}
	var events []feed.Kind
	settings := feed.ProjectUpdated{Project: project, Name: differs(was.Name, c.Name), Visibility: differs(was.Visibility, c.Visibility),
		DefaultRole: differs(was.DefaultRole, c.DefaultRole), Description: differs(was.Description, c.Description) != nil}
	if settings.Visibility != nil && *c.Visibility == "private" {
		if events, err = stay(ctx, tx, by, project); err != nil {
			return err
		}
	}
	opened := settings.Visibility != nil || settings.DefaultRole != nil
	if opened || settings.Name != nil || settings.Description {
		events = append(events, settings)
	}
	if opened {
		events = append(events, feed.ProjectAccessChanged{Project: project})
	}
	if archived := differs(was.ArchivedAt != nil, c.Archived); archived != nil {
		if archived[1] {
			events = append(events, feed.ProjectArchived{Project: project})
		} else {
			events = append(events, feed.ProjectUnarchived{Project: project})
		}
	}
	if events == nil {
		return feed.ErrUnchanged
	}
	if err := done(tx.ChangeProject(ctx, gen.ChangeProjectParams{ID: project, Name: c.Name, Description: c.Description, Visibility: c.Visibility,
		DefaultRole: c.DefaultRole, Archived: c.Archived})); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, events...)
}

func differs[T comparable](was T, becomes *T) *[2]T {
	if becomes == nil || *becomes == was {
		return nil
	}
	return &[2]T{was, *becomes}
}

// stay gives a role of their own to whoever makes a project private and is its manager only because it was open.
// Otherwise they would lock themselves out, and perhaps everybody.
func stay(ctx context.Context, tx *db.Tx, by workspaces.Actor, project uuid.UUID) ([]feed.Kind, error) {
	may, err := tx.MayGiveIn(ctx, gen.MayGiveInParams{Project: project, Role: "manager"})
	if err != nil || !may {
		return nil, err
	}
	return put(ctx, tx, project, by.User, feed.Given{Role: "manager"})
}

// Delete deletes a project. It can be restored for 30 days.
func Delete(ctx context.Context, tx *db.Tx, by workspaces.Actor, project uuid.UUID) error {
	if err := lock(ctx, tx, access.ProjectDelete, project); err != nil {
		return err
	}
	was, err := tx.ShowProject(ctx, project)
	if err != nil {
		return err
	}
	if was.DeletedAt != nil {
		return feed.ErrUnchanged
	}
	if err := done(tx.DeleteProject(ctx, project)); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, feed.ProjectDeleted{Project: project})
}

// Restore brings a deleted project back.
func Restore(ctx context.Context, tx *db.Tx, by workspaces.Actor, project uuid.UUID) error {
	if err := lock(ctx, tx, access.ProjectDelete, project); err != nil {
		return err
	}
	was, err := tx.ShowProject(ctx, project)
	if err != nil {
		return err
	}
	if was.DeletedAt == nil {
		return feed.ErrUnchanged
	}
	// The database refuses it too, because the nightly cleaning may have begun with it.
	if time.Since(*was.DeletedAt) > 30*24*time.Hour {
		return identity.Invalid{{Field: "id", Code: "too_old", Message: "This project was deleted more than 30 days ago and cannot be restored"}}
	}
	if err := done(tx.RestoreProject(ctx, project)); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, feed.ProjectRestored{Project: project})
}

// Join makes an administrator the manager of a private project. Everybody in it can see that.
func Join(ctx context.Context, tx *db.Tx, by workspaces.Actor, project uuid.UUID) error {
	if err := lock(ctx, tx, access.ProjectsJoin, uuid.Nil); err != nil {
		return err
	}
	row, err := tx.RoleInProject(ctx, gen.RoleInProjectParams{Project: project, Person: by.User})
	hadOne := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if row.Role == "manager" {
		return feed.ErrUnchanged
	}
	if err := tx.JoinProject(ctx, project); err != nil {
		return done(0, err)
	}
	switch becomes, err := role(ctx, tx, project, by.User); {
	case err != nil:
		return err
	case becomes != "manager": // open, deleted, or not there. An open one needs no joining
		return access.ErrHidden
	}
	events := []feed.Kind{feed.ProjectJoined{Project: project, Person: by.User}}
	if hadOne {
		events = append(events, feed.ProjectMemberChanged{Project: project, Person: by.User, Old: workspaces.Given(row.Role, row.RoleID, row.RoleName), New: feed.Given{Role: "manager"}})
	}
	return feed.Add(ctx, tx, by.Origin, append(events, feed.AccessChanged{Person: by.User})...)
}

// role is empty for somebody without a role of their own.
func role(ctx context.Context, tx *db.Tx, project, person uuid.UUID) (string, error) {
	r, err := tx.RoleInProject(ctx, gen.RoleInProjectParams{Project: project, Person: person})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return r.Role, err
}

// SetRole adds somebody to a project or gives them another role in it.
func SetRole(ctx context.Context, tx *db.Tx, by workspaces.Actor, project, person uuid.UUID, wish workspaces.Wish) error {
	if err := lock(ctx, tx, access.ProjectMembers, project); err != nil {
		return err
	}
	if member, err := tx.IsMember(ctx, person); err != nil {
		return err
	} else if !member {
		return access.ErrHidden
	}
	becomes, err := wish.Find(ctx, tx, "project")
	if err != nil {
		return err
	}
	events, err := put(ctx, tx, project, person, becomes)
	if err != nil {
		return err
	}
	if events == nil {
		return feed.ErrUnchanged
	}
	return feed.Add(ctx, tx, by.Origin, events...)
}

// put answers no events if the person has this role already.
func put(ctx context.Context, tx *db.Tx, project, person uuid.UUID, becomes feed.Given) ([]feed.Kind, error) {
	row, err := tx.RoleInProject(ctx, gen.RoleInProjectParams{Project: project, Person: person})
	added := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !added {
		return nil, err
	}
	was := workspaces.Given(row.Role, row.RoleID, row.RoleName)
	if workspaces.Same(was, becomes) {
		return nil, nil
	}
	events := []feed.Kind{feed.ProjectMemberAdded{Project: project, Person: person, Given: becomes}, feed.AccessChanged{Person: person}}
	if !added {
		events[0] = feed.ProjectMemberChanged{Project: project, Person: person, Old: was, New: becomes}
		if becomes.Role != "manager" { // a manager may give everything, so their invitations stay
			if events, err = withEnded(ctx, tx, project, person, events...); err != nil {
				return nil, err
			}
		}
	}
	return events, done(1, tx.PutProjectMember(ctx, gen.PutProjectMemberParams{Project: project, Person: person, Role: becomes.Role, RoleID: workspaces.IDOf(becomes)}))
}

// withEnded adds the events for the open invitations of a person into this project. The database cancels them together
// with the change that follows.
func withEnded(ctx context.Context, tx *db.Tx, project, person uuid.UUID, events ...feed.Kind) ([]feed.Kind, error) {
	ids, err := tx.OpenInvitationsIn(ctx, gen.OpenInvitationsInParams{Project: project, Person: person})
	for _, id := range ids {
		events = append(events, feed.InvitationCancelled{Invitation: id})
	}
	return events, err
}

// Remove takes away the role that somebody has in a project. Everybody may do that to themselves, also in an archived one.
func Remove(ctx context.Context, tx *db.Tx, by workspaces.Actor, project, person uuid.UUID) error {
	needs := access.ProjectMembers
	if person == by.User {
		needs = access.ProjectRead
	}
	if err := lock(ctx, tx, needs, project); err != nil {
		return err
	}
	if was, err := role(ctx, tx, project, person); err != nil {
		return err
	} else if was == "" {
		return access.ErrHidden
	}
	events, err := withEnded(ctx, tx, project, person, feed.ProjectMemberRemoved{Project: project, Person: person, Left: person == by.User}, feed.AccessChanged{Person: person})
	if err != nil {
		return err
	}
	// The events come first, because whoever leaves a private project may write nothing about it afterwards.
	if err := feed.Add(ctx, tx, by.Origin, events...); err != nil {
		return err
	}
	return done(tx.RemoveProjectMember(ctx, gen.RemoveProjectMemberParams{Project: project, Person: person}))
}
