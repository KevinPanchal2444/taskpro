package projects

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// MostStatuses is for a project. Each one is a column on the board.
const MostStatuses = 30

// ErrStatusTaken means a name, whatever its capital letters.
var ErrStatusTaken = errors.New("another status of this project has this name")

// StatusInUse says how many tasks need another status before this one can go.
type StatusInUse struct{ Tasks int64 }

func (e StatusInUse) Error() string { return fmt.Sprintf("%d tasks have this status", e.Tasks) }

func statusDone(rows int64, err error) error {
	if _, constraint := db.Refused(err); constraint == "statuses_name" {
		return ErrStatusTaken
	}
	return done(rows, err)
}

func checkStatusName(name *string) error {
	var faults identity.Invalid
	*name = strings.TrimSpace(*name)
	faults.CheckName("name", *name, 40)
	if faults != nil {
		return faults
	}
	return nil
}

// AddStatus puts a new status behind the others.
func AddStatus(ctx context.Context, tx *db.Tx, by workspaces.Actor, project uuid.UUID, name, category, color string) (s gen.StatusesOfRow, err error) {
	if err := checkStatusName(&name); err != nil {
		return s, err
	}
	if err := lock(ctx, tx, access.ProjectManage, project); err != nil {
		return s, err
	}
	all, err := tx.StatusesOf(ctx, project)
	if err != nil {
		return s, err
	}
	if len(all) >= MostStatuses {
		return s, identity.Invalid{{Field: "name", Code: "too_many", Message: fmt.Sprintf("A project can have %d statuses. Delete one first", MostStatuses)}}
	}
	s = gen.StatusesOfRow{Name: name, Category: category, Color: color, Position: 1}
	if len(all) > 0 {
		s.Position = all[len(all)-1].Position + 1
	}
	if s.ID, err = tx.AddStatus(ctx, gen.AddStatusParams{Project: project, Name: name, Category: category, Color: color, Position: s.Position}); err != nil {
		return s, statusDone(0, err)
	}
	return s, feed.Add(ctx, tx, by.Origin, feed.StatusCreated{Project: project, Status: s.ID, Name: name, Category: category, Color: color, Position: s.Position})
}

// StatusChange leaves unchanged what is nil.
type StatusChange struct{ Name, Category, Color *string }

// ChangeStatus changes a status. With another category, the database corrects which of its tasks count as done.
func ChangeStatus(ctx context.Context, tx *db.Tx, by workspaces.Actor, status uuid.UUID, c StatusChange) error {
	if c.Name != nil {
		if err := checkStatusName(c.Name); err != nil {
			return err
		}
	}
	project, was, err := lockStatus(ctx, tx, status)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(was, func(s gen.StatusesOfRow) bool { return s.ID == status })
	event := feed.StatusUpdated{Project: project, Status: status, Name: differs(was[i].Name, c.Name), Category: differs(was[i].Category, c.Category), Color: differs(was[i].Color, c.Color)}
	if event.Name == nil && event.Category == nil && event.Color == nil {
		return feed.ErrUnchanged
	}
	if event.Category != nil { // it writes tasks, and so does the bin. Without the lock they could wait for each other
		if err := tx.LockProject(ctx, project); err != nil {
			return err
		}
	}
	if err := statusDone(tx.ChangeStatus(ctx, gen.ChangeStatusParams{ID: status, Name: c.Name, Category: c.Category, Color: c.Color})); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, event)
}

// lockStatus gives back all statuses of the project, among them this one.
func lockStatus(ctx context.Context, tx *db.Tx, status uuid.UUID) (project uuid.UUID, all []gen.StatusesOfRow, err error) {
	if project, err = tx.ProjectOfStatus(ctx, status); err != nil {
		return project, nil, db.Found(err)
	}
	if err = lock(ctx, tx, access.ProjectManage, project); err != nil {
		return project, nil, err
	}
	if all, err = tx.StatusesOf(ctx, project); err == nil && !slices.ContainsFunc(all, func(s gen.StatusesOfRow) bool { return s.ID == status }) {
		err = access.ErrHidden // deleted while this waited
	}
	return project, all, err
}

// OrderStatuses puts the statuses of a project into this order.
func OrderStatuses(ctx context.Context, tx *db.Tx, by workspaces.Actor, project uuid.UUID, order []uuid.UUID) error {
	if err := lock(ctx, tx, access.ProjectManage, project); err != nil {
		return err
	}
	all, err := tx.StatusesOf(ctx, project)
	if err != nil {
		return err
	}
	places := map[uuid.UUID]int32{}
	for i, id := range order {
		places[id] = int32(i) + 1 // #nosec G115 -- at most MostStatuses
	}
	var events []feed.Kind
	for _, s := range all {
		place, ok := places[s.ID]
		if !ok || len(order) != len(all) {
			return identity.Invalid{{Field: "ids", Code: "incomplete", Message: "The statuses of this project have changed meanwhile. Look at them again"}}
		}
		if place == s.Position {
			continue
		}
		if err := done(tx.PlaceStatus(ctx, gen.PlaceStatusParams{ID: s.ID, Position: place})); err != nil {
			return err
		}
		events = append(events, feed.StatusUpdated{Project: project, Status: s.ID, Position: &[2]int32{s.Position, place}})
	}
	if events == nil {
		return feed.ErrUnchanged
	}
	return feed.Add(ctx, tx, by.Origin, events...)
}

// DeleteStatus deletes a status. If tasks have it, they get another one, which the person must choose.
func DeleteStatus(ctx context.Context, tx *db.Tx, by workspaces.Actor, status uuid.UUID, moveTo *uuid.UUID) error {
	project, all, err := lockStatus(ctx, tx, status)
	if err != nil {
		return err
	}
	if len(all) == 1 {
		return identity.Invalid{{Field: "id", Code: "last", Message: "A project needs at least one status"}}
	}
	if moveTo != nil && (*moveTo == status || !slices.ContainsFunc(all, func(s gen.StatusesOfRow) bool { return s.ID == *moveTo })) {
		return identity.Invalid{{Field: "move_to", Code: "unknown", Message: "Choose another status of this project"}}
	}
	if err := tx.LockProject(ctx, project); err != nil { // as in ChangeStatus
		return err
	}
	if err := tx.LockStatus(ctx, status); err != nil {
		return err
	}
	n, err := tx.TasksWithStatus(ctx, gen.TasksWithStatusParams{Project: project, Status: status})
	switch {
	case err != nil:
		return err
	case n == 0:
		moveTo = nil
	case moveTo == nil:
		return StatusInUse{n}
	default:
		if err := tx.ReplaceStatus(ctx, gen.ReplaceStatusParams{Replacement: *moveTo, Project: project, Status: status}); err != nil {
			return done(0, err)
		}
	}
	if err := done(tx.DeleteStatus(ctx, status)); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, feed.StatusDeleted{Project: project, Status: status, MovedTo: moveTo})
}
