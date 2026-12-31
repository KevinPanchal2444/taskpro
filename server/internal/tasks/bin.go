package tasks

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const daysInBin = 30

// Delete puts a task with everything below it in the bin. There is one event for each of them, which the caller adds.
func Delete(ctx context.Context, tx *db.Tx, id uuid.UUID) ([]feed.Kind, error) {
	was, err := inOrNot(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if was.DeletedAt != nil {
		return nil, feed.ErrUnchanged
	}
	together, err := tx.TasksTogether(ctx, gen.TasksTogetherParams{ID: id, Project: was.ProjectID})
	if err != nil {
		return nil, err
	}
	gone, err := tx.PutInBin(ctx, together)
	if err != nil {
		return nil, done(err)
	}
	var events []feed.Kind
	for _, t := range gone {
		events = append(events, feed.TaskDeleted{Project: was.ProjectID, Task: t.ID, Version: t.Version, Parent: t.ParentID})
	}
	return events, nil
}

// inOrNot takes the lock of the project first. Otherwise a task could get a subtask while it goes to the bin.
func inOrNot(ctx context.Context, tx *db.Tx, id uuid.UUID) (was gen.TaskInBinOrNotRow, err error) {
	project, err := tx.ProjectOfTask(ctx, id)
	if err != nil {
		return was, db.Found(err)
	}
	if err := tx.May(ctx, access.TasksDelete, project); err != nil {
		return was, err
	}
	if err := tx.LockProject(ctx, project); err != nil {
		return was, err
	}
	if err := stayed(ctx, tx, id, project); err != nil {
		return was, err
	}
	was, err = tx.TaskInBinOrNot(ctx, id)
	return was, db.Found(err)
}

// Restore takes a task out of the bin, with those below it that went there at the same moment. If its parent is still in
// the bin, it goes to the top.
func Restore(ctx context.Context, tx *db.Tx, id uuid.UUID) ([]feed.Kind, error) {
	was, err := inOrNot(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if was.DeletedAt == nil {
		return nil, feed.ErrUnchanged
	}
	// The database refuses it too, because the nightly cleaning may have begun with it.
	if time.Since(*was.DeletedAt) > daysInBin*24*time.Hour {
		return nil, identity.Invalid{{Field: "id", Code: "too_old", Message: "This task was deleted more than 30 days ago and cannot be restored"}}
	}
	top := false
	if was.ParentID != nil {
		if top, err = tx.IsInBin(ctx, *was.ParentID); err != nil {
			return nil, err
		}
	}
	together, err := tx.TasksTogether(ctx, gen.TasksTogetherParams{ID: id, Project: was.ProjectID, DeletedAt: was.DeletedAt})
	if err != nil {
		return nil, err
	}
	back, err := tx.TakeFromBin(ctx, gen.TakeFromBinParams{ID: id, ToTheTop: top, Ids: together})
	if err != nil {
		return nil, done(err)
	}
	var events []feed.Kind
	for _, t := range back {
		event := feed.TaskRestored{Project: was.ProjectID, Task: t.ID, Version: t.Version}
		if top && t.ID == id {
			event.Parent = was.ParentID
		}
		events = append(events, event)
	}
	return events, nil
}

// Purge is the job that deletes a task in the bin for good, with everything below it. Requests have no right to do that.
type Purge struct {
	Task      uuid.UUID `json:"task"`
	Workspace uuid.UUID `json:"workspace"`
	Person    uuid.UUID `json:"person"` // for the audit log
	Via       string    `json:"via"`
}

func (Purge) Kind() string  { return "purge_tasks" }
func (Purge) Queue() string { return "default" }
func (Purge) Priority() int { return 1 }

// ToPurge asks for the job.
func ToPurge(ctx context.Context, tx *db.Tx, by feed.Origin, person, id uuid.UUID) error {
	if binned, err := tx.IsInBin(ctx, id); err != nil {
		return db.Found(err)
	} else if !binned {
		return identity.Invalid{{Field: "id", Code: "not_in_bin", Message: "Delete this task first. Only what is in the bin can be deleted for good"}}
	}
	return tx.Queue(ctx, Purge{Task: id, Workspace: by.Workspace, Person: person, Via: by.Via})
}
