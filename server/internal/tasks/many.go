package tasks

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

// One of the tasks that a request changes together. With a Version it is left out if it is gone or has another one now,
// so that taking a change back does not undo what somebody else has done since. Without one it must be there.
type One struct {
	ID      uuid.UUID
	Version int32
}

// ChangeMany gives all of these tasks the same values, or none of them if one cannot get them. The ids of the answer are
// those of the tasks that changed. The caller adds the events, as with Create.
func ChangeMany(ctx context.Context, tx *db.Tx, many []One, c Change) ([]uuid.UUID, []feed.Kind, error) {
	return each(ctx, tx, many, access.TasksEdit, func(one One) ([]feed.Kind, error) {
		was, err := tx.TaskToChange(ctx, one.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows) && one.Version == 0:
			return nil, access.ErrHidden
		case errors.Is(err, pgx.ErrNoRows), err == nil && one.Version != 0 && one.Version != was.Version:
			return nil, feed.ErrUnchanged
		case err != nil:
			return nil, err
		}
		event, err := edit(ctx, tx, one.ID, was, was.Version, c)
		return []feed.Kind{event}, err
	})
}

// DeleteMany puts these tasks into the bin with everything below them. RestoreMany takes them out again.
func DeleteMany(ctx context.Context, tx *db.Tx, many []One) ([]uuid.UUID, []feed.Kind, error) {
	return each(ctx, tx, many, access.TasksDelete, func(one One) ([]feed.Kind, error) { return Delete(ctx, tx, one.ID) })
}

func RestoreMany(ctx context.Context, tx *db.Tx, many []One) ([]uuid.UUID, []feed.Kind, error) {
	return each(ctx, tx, many, access.TasksDelete, func(one One) ([]feed.Kind, error) { return Restore(ctx, tx, one.ID) })
}

// each does one after the other, in the order of their ids but parents first: a task that came back before its parent
// would lose it. All projects are locked before the first task, so that two such requests never wait for each other.
func each(ctx context.Context, tx *db.Tx, many []One, needs access.Permission, do func(One) ([]feed.Kind, error)) (changed []uuid.UUID, events []feed.Kind, err error) {
	ids := make([]uuid.UUID, len(many))
	versions := map[uuid.UUID]int32{}
	for i, one := range many {
		ids[i], versions[one.ID] = one.ID, one.Version
	}
	found, err := tx.TasksToChange(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	at := map[uuid.UUID]gen.TasksToChangeRow{}
	var projects []uuid.UUID
	for _, t := range found {
		at[t.ID] = t
		projects = append(projects, t.ProjectID)
	}
	for id, version := range versions {
		if _, ok := at[id]; !ok && version == 0 {
			return nil, nil, access.ErrHidden
		}
	}
	slices.SortFunc(projects, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	projects = slices.Compact(projects)
	for _, project := range projects {
		if err := tx.May(ctx, needs, project); err != nil {
			return nil, nil, err
		}
	}
	// Longer than the usual 5 seconds, because the others may change just as many.
	if _, err := tx.Exec(ctx, "set local lock_timeout = '15s'"); err != nil {
		return nil, nil, err
	}
	for _, project := range projects {
		if err := tx.LockProject(ctx, project); err != nil {
			return nil, nil, err
		}
	}

	seen := map[uuid.UUID]bool{}
	var visit func(t gen.TasksToChangeRow) error
	visit = func(t gen.TasksToChangeRow) error {
		if seen[t.ID] {
			return nil
		}
		seen[t.ID] = true
		if t.ParentID != nil {
			if parent, ok := at[*t.ParentID]; ok {
				if err := visit(parent); err != nil {
					return err
				}
			}
		}
		own, err := do(One{t.ID, versions[t.ID]})
		if errors.Is(err, feed.ErrUnchanged) {
			return nil
		}
		if invalid, ok := errors.AsType[identity.Invalid](err); ok && len(many) > 1 { // which of them it is
			for i := range invalid {
				invalid[i].Message = t.Key + ": " + invalid[i].Message
			}
		}
		changed, events = append(changed, t.ID), append(events, own...)
		return err
	}
	for _, t := range found {
		if err := visit(t); err != nil {
			return nil, nil, err
		}
	}
	return changed, events, nil
}
