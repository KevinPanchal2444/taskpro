package tasks

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

// Place is where somebody has dropped a task: in the column of a status, or just in the order if Status is nil, between
// the neighbours that they saw.
type Place struct{ Status, After, Before *uuid.UUID }

// Move never fails because somebody else has moved something. The task goes directly after After. If that is gone from the
// column, it goes before Before, and if that is gone too, to the end. The caller adds the events, as with Create.
func Move(ctx context.Context, tx *db.Tx, id uuid.UUID, to Place) ([]feed.Kind, error) {
	project, err := tx.ProjectOfTask(ctx, id)
	if err != nil {
		return nil, db.Found(err)
	}
	if err := tx.LockProject(ctx, project); err != nil {
		return nil, err
	}
	if err := stayed(ctx, tx, id, project); err != nil {
		return nil, err
	}
	was, err := tx.TaskToChange(ctx, id)
	if err != nil {
		return nil, db.Found(err)
	}
	becomes := was
	if set(&becomes.StatusID, to.Status); becomes.StatusID != was.StatusID {
		if in, err := tx.ProjectOfStatus(ctx, becomes.StatusID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		} else if in != project {
			return nil, identity.Invalid{{Field: "status_id", Code: "unknown", Message: "This status does not exist in this project"}}
		}
	}
	var events []feed.Kind
	before, after, err := to.neighbours(ctx, tx, project, id)
	if err != nil {
		return nil, err
	}
	if before < was.Rank && (after == "" || was.Rank < after) {
		becomes.Rank = was.Rank // it is there already
	} else {
		// Two tasks can have the same rank after one has come back from the bin.
		if full := after != "" && after <= before; !full {
			becomes.Rank = between(before, after)
		}
		if becomes.Rank == was.Rank || len(becomes.Rank) > longestRank {
			if err := spreadOut(ctx, tx, project); err != nil {
				return nil, err
			}
			events = append(events, feed.ProjectReordered{Project: project})
			if before, after, err = to.neighbours(ctx, tx, project, id); err != nil {
				return nil, err
			}
			if was, err = tx.TaskToChange(ctx, id); err != nil {
				return nil, err
			}
			becomes.Rank = between(before, after)
		}
	}
	changed := map[string][2]any{}
	if becomes.StatusID != was.StatusID {
		changed["status_id"] = [2]any{was.StatusID, becomes.StatusID}
	}
	if becomes.Rank != was.Rank {
		changed["rank"] = [2]any{was.Rank, becomes.Rank}
	}
	if len(changed) == 0 {
		return nil, feed.ErrUnchanged
	}
	version, err := tx.MoveTask(ctx, gen.MoveTaskParams{ID: id, Status: becomes.StatusID, Rank: becomes.Rank})
	if err != nil {
		return nil, done(err)
	}
	return append(events, feed.TaskUpdated{Project: project, Task: id, Version: version, Changes: changed}), nil
}

// neighbours gives the ranks between which the task belongs. "" means that there is none on that side.
func (to Place) neighbours(ctx context.Context, tx *db.Tx, project, id uuid.UUID) (before, after string, err error) {
	rankOf := func(neighbour *uuid.UUID) (string, error) {
		if neighbour == nil || *neighbour == id {
			return "", nil
		}
		return none(tx.PlaceOf(ctx, gen.PlaceOfParams{ID: *neighbour, Project: project, Status: to.Status}))
	}
	if before, err = rankOf(to.After); err != nil || before != "" {
		if err == nil {
			var next gen.TaskAfterRow
			next, err = none(tx.TaskAfter(ctx, gen.TaskAfterParams{Project: project, Without: id, Rank: before, ID: *to.After}))
			after = next.Rank
		}
		return before, after, err
	}
	if after, err = rankOf(to.Before); err != nil || after != "" {
		if err == nil {
			var last gen.TaskBeforeRow
			last, err = none(tx.TaskBefore(ctx, gen.TaskBeforeParams{Project: project, Without: id, Rank: after, ID: *to.Before}))
			before = last.Rank
		}
		return before, after, err
	}
	before, err = none(tx.LastRank(ctx, gen.LastRankParams{Project: project, Without: id}))
	return before, "", err
}

// none gives back the empty value if there is no row.
func none[T any](value T, err error) (T, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return value, err
}

// spreadOut gives all tasks of a project new ranks in the order that they have. That is no edit of them.
func spreadOut(ctx context.Context, tx *db.Tx, project uuid.UUID) error {
	ids, err := tx.TasksInOrder(ctx, project)
	if err != nil {
		return err
	}
	if err := tx.NotAnEdit(ctx, true); err != nil {
		return err
	}
	if err := tx.SpreadTasks(ctx, gen.SpreadTasksParams{Ids: ids, Ranks: spread(len(ids))}); err != nil {
		return done(err)
	}
	return tx.NotAnEdit(ctx, false)
}
