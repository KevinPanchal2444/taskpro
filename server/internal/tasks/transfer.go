package tasks

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

// mostTogether is how many tasks one task can take along. app.take_task_numbers gives no more at once.
const mostTogether = 1000

// Destination is the project into which tasks move. Statuses says for a status here which one it becomes there. What it
// leaves out gets the one that fits best.
type Destination struct {
	Project  uuid.UUID
	Statuses map[uuid.UUID]uuid.UUID
}

// Transfer moves these tasks to another project, each with everything below it, or none of them if one cannot go. A task
// whose parent stays behind goes to the top. Nothing is lost: old keys keep working, and values of extra fields that the
// project does not use stay stored. The ids of the answer are those of the tasks that moved, without what they took along.
func Transfer(ctx context.Context, tx *db.Tx, many []One, to Destination) ([]uuid.UUID, []feed.Kind, error) {
	return each(ctx, tx, many, access.TasksEdit, &to.Project, func(one One) ([]feed.Kind, error) {
		was, err := one.toChange(ctx, tx)
		if err != nil {
			return nil, err
		}
		if was.ProjectID == to.Project {
			return nil, feed.ErrUnchanged // or its parent has just taken it along
		}
		return transfer(ctx, tx, one.ID, was, to)
	})
}

func transfer(ctx context.Context, tx *db.Tx, id uuid.UUID, was row, to Destination) ([]feed.Kind, error) {
	all, err := tx.TasksToTransfer(ctx, gen.TasksToTransferParams{ID: id, Project: was.ProjectID})
	if err != nil {
		return nil, done(err)
	}
	if len(all) > mostTogether {
		return nil, identity.Invalid{{Field: "project_id", Code: "too_many", Message: "This task has more than 1,000 tasks below it. Move some of them first"}}
	}
	fits, err := fitting(ctx, tx, was.ProjectID, to)
	if err != nil {
		return nil, err
	}
	last, err := none(tx.LastRank(ctx, gen.LastRankParams{Project: to.Project}))
	if err != nil {
		return nil, err
	}
	first, err := tx.TakeTaskNumbers(ctx, gen.TakeTaskNumbersParams{Project: to.Project, HowMany: int32(len(all))}) // #nosec G115 -- far fewer, 200 and what is below them
	if err != nil {
		return nil, done(err)
	}
	move := gen.TransferTasksParams{Project: to.Project, Root: id}
	keys := make([]string, len(all))
	for i, t := range all {
		last = between(last, "")
		move.Ids, move.Ranks = append(move.Ids, t.ID), append(move.Ranks, last)
		move.Numbers, move.Statuses = append(move.Numbers, first+int32(i)), append(move.Statuses, fits[t.StatusID])
		keys[i] = t.Key
	}
	moved, err := tx.TransferTasks(ctx, move)
	if err != nil {
		return nil, done(err)
	}
	if len(moved) != len(all) {
		return nil, access.ErrForbidden
	}
	if err := tx.KeepOldKeys(ctx, gen.KeepOldKeysParams{Keys: keys, Project: to.Project, Ids: move.Ids}); err != nil {
		return nil, done(err)
	}
	now := map[uuid.UUID]gen.TransferTasksRow{}
	for _, m := range moved {
		now[m.ID] = m
	}
	var events []feed.Kind
	for _, t := range all {
		out := feed.TaskMovedOut{Project: was.ProjectID, Task: t.ID, To: to.Project}
		in := feed.TaskMovedIn{Project: to.Project, Task: t.ID, Version: now[t.ID].Version, OldKey: t.Key, NewKey: now[t.ID].Key,
			Changes: map[string][2]any{"status_id": {t.StatusID, fits[t.StatusID]}}}
		if t.ID == id && t.ParentID != nil {
			out.Parent, in.Changes["parent_id"] = t.ParentID, [2]any{t.ParentID, nil}
		}
		events = append(events, out, in)
	}
	return events, nil
}

// fitting gives for each status of a project the one that a task with it gets in another project.
func fitting(ctx context.Context, tx *db.Tx, from uuid.UUID, to Destination) (map[uuid.UUID]uuid.UUID, error) {
	here, err := tx.StatusesOf(ctx, from)
	if err != nil {
		return nil, err
	}
	there, err := tx.StatusesOf(ctx, to.Project)
	if err != nil {
		return nil, err
	}
	if len(there) == 0 {
		return nil, fmt.Errorf("the project %s has no status", to.Project)
	}
	fits := map[uuid.UUID]uuid.UUID{}
	for _, s := range here {
		if chosen, ok := to.Statuses[s.ID]; ok {
			if !slices.ContainsFunc(there, func(t gen.StatusesOfRow) bool { return t.ID == chosen }) {
				return nil, identity.Invalid{{Field: "statuses", Code: "unknown", Message: "This status does not exist in that project"}}
			}
			fits[s.ID] = chosen
			continue
		}
		at := slices.IndexFunc(there, func(t gen.StatusesOfRow) bool { return strings.EqualFold(t.Name, s.Name) })
		if at < 0 {
			at = slices.IndexFunc(there, func(t gen.StatusesOfRow) bool { return t.Category == s.Category })
		}
		fits[s.ID] = there[max(at, 0)].ID
	}
	return fits, nil
}

// Preview is what a transfer would change.
type Preview struct {
	Tasks        int // with everything below them, without what is in the bin
	Statuses     map[uuid.UUID]uuid.UUID
	HiddenFields []uuid.UUID
	LoseAccess   []gen.PeopleBeforeTransferRow
}

// BeforeTransfer looks at what Transfer would do and changes nothing. It asks for the same permissions, because it tells
// who can see a project.
func BeforeTransfer(ctx context.Context, tx *db.Tx, ids []uuid.UUID, project uuid.UUID) (p Preview, err error) {
	found, err := tx.TasksToChange(ctx, ids)
	if err != nil {
		return p, err
	}
	for _, id := range ids {
		if !slices.ContainsFunc(found, func(t gen.TasksToChangeRow) bool { return t.ID == id }) {
			return p, access.ErrHidden
		}
	}
	about := gen.PeopleBeforeTransferParams{Project: project}
	for _, t := range found {
		if !slices.Contains(about.Froms, t.ProjectID) {
			about.Froms = append(about.Froms, t.ProjectID)
			if err := tx.May(ctx, access.TasksEdit, t.ProjectID); err != nil {
				return p, err
			}
		}
	}
	if err := tx.May(ctx, access.TasksCreate, project); err != nil {
		return p, err
	}
	fits := map[uuid.UUID]map[uuid.UUID]uuid.UUID{}
	for _, from := range about.Froms {
		if fits[from], err = fitting(ctx, tx, from, Destination{Project: project}); err != nil {
			return p, err
		}
	}
	all, err := tx.BeforeTransfer(ctx, gen.BeforeTransferParams{Ids: ids, Project: project})
	if err != nil {
		return p, err
	}
	p.Tasks, p.Statuses = len(all), map[uuid.UUID]uuid.UUID{}
	for _, t := range all {
		about.Tasks = append(about.Tasks, t.ID)
		p.Statuses[t.StatusID] = fits[t.ProjectID][t.StatusID]
		p.HiddenFields = append(p.HiddenFields, t.HiddenFields...)
	}
	slices.SortFunc(p.HiddenFields, func(a, b uuid.UUID) int { return cmp.Compare(a.String(), b.String()) })
	p.HiddenFields = slices.Compact(p.HiddenFields)
	p.LoseAccess, err = tx.PeopleBeforeTransfer(ctx, about)
	return p, err
}
