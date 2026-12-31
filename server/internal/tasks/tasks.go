// Package tasks holds what people do with tasks.
package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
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
)

const (
	longestTitle       = 500
	longestDescription = 100_000
	mostLevels         = 4
)

// Conflict names the fields that somebody else has changed since the version from which an edit started.
type Conflict struct{ Fields []string }

func (c Conflict) Error() string { return "changed meanwhile: " + strings.Join(c.Fields, ", ") }

// Optional is a field that may be left out of a change. A Value of nil empties it.
type Optional[T any] struct {
	Is    bool
	Value *T
}

// Change holds the fields of a task that a request names.
type Change struct {
	Title, Description *string
	Type, Status       *uuid.UUID
	Priority           *int16
	Parent, Assignee   Optional[uuid.UUID]
	Start, Due         Optional[time.Time]
	AddLabels          []uuid.UUID
	RemoveLabels       []uuid.UUID
	Custom             map[string]any // extra fields by their id. nil empties one
}

type row = gen.TaskToChangeRow

func short(t row) feed.TaskFields {
	return feed.TaskFields{Title: t.Title, Type: t.TypeID, Status: t.StatusID, Parent: t.ParentID, Priority: t.Priority, Assignee: t.AssigneeID,
		Start: feed.DayOf(t.StartDate), Due: feed.DayOf(t.DueDate)}
}

// apply gives back the task as it becomes. The names of the changed fields are those in the API.
func (c Change) apply(t row) row {
	set(&t.Title, c.Title)
	set(&t.Description, c.Description)
	set(&t.TypeID, c.Type)
	set(&t.StatusID, c.Status)
	set(&t.Priority, c.Priority)
	c.Parent.set(&t.ParentID)
	c.Assignee.set(&t.AssigneeID)
	c.Start.set(&t.StartDate)
	c.Due.set(&t.DueDate)
	return t
}

func set[T any](field, value *T) {
	if value != nil {
		*field = *value
	}
}

func (o Optional[T]) set(field **T) {
	if o.Is {
		*field = o.Value
	}
}

// changes compares two states of a task field by field, old and new, under the names of the API.
func changes(was, becomes row) (map[string][2]any, error) {
	var sides [2]map[string]any
	for i, t := range []row{was, becomes} {
		text, err := json.Marshal(short(t))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(text, &sides[i]); err != nil {
			return nil, err
		}
	}
	changed := map[string][2]any{}
	for name, old := range sides[0] {
		if value := sides[1][name]; value != old {
			changed[name] = [2]any{old, value}
		}
	}
	return changed, nil
}

// check looks at the fields that differ, so that a task whose assignee has lost the project, for example, can still be edited.
func check(ctx context.Context, tx *db.Tx, id uuid.UUID, was, t row) error {
	var faults identity.Invalid
	if t.Title != was.Title {
		faults.CheckName("title", t.Title, longestTitle)
	}
	if utf8.RuneCountInString(t.Description) > longestDescription {
		faults.Refuse("description", "too_long", "Use at most 100,000 characters")
	}
	if t.StartDate != nil && t.DueDate != nil && t.DueDate.Before(*t.StartDate) {
		faults.Refuse("due_date", "before_start", "The due date is before the start date")
	}
	if t.TypeID != was.TypeID || t.TypeID == uuid.Nil {
		if ok, err := tx.IsType(ctx, t.TypeID); err != nil {
			return err
		} else if !ok {
			faults.Refuse("type_id", "unknown", "This type does not exist here")
		}
	}
	if t.StatusID != was.StatusID || t.StatusID == uuid.Nil {
		if project, err := tx.ProjectOfStatus(ctx, t.StatusID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		} else if project != t.ProjectID {
			faults.Refuse("status_id", "unknown", "This status does not exist in this project")
		}
	}
	if t.AssigneeID != nil && (was.AssigneeID == nil || *was.AssigneeID != *t.AssigneeID) {
		if sees, err := tx.SeesProject(ctx, gen.SeesProjectParams{Project: t.ProjectID, Person: *t.AssigneeID}); err != nil {
			return err
		} else if !sees {
			faults.Refuse("assignee_id", "no_access", "This person cannot see the project. Add them to it first")
		}
	}
	if t.ParentID != nil && (was.ParentID == nil || *was.ParentID != *t.ParentID) {
		if err := checkParent(ctx, tx, &faults, id, t); err != nil {
			return err
		}
	}
	if faults != nil {
		return faults
	}
	return nil
}

// checkParent needs the lock of the project. Otherwise two tasks could become each other's parent at the same moment.
func checkParent(ctx context.Context, tx *db.Tx, faults *identity.Invalid, id uuid.UUID, t row) error {
	above, err := tx.TasksAbove(ctx, gen.TasksAboveParams{ID: *t.ParentID, Project: t.ProjectID})
	if err != nil {
		return err
	}
	if len(above) == 0 {
		faults.Refuse("parent_id", "unknown", "This task does not exist in this project")
		return nil
	}
	if slices.Contains(above, id) {
		faults.Refuse("parent_id", "loop", "A task cannot be below itself")
		return nil
	}
	levels, err := tx.LevelsBelow(ctx, gen.LevelsBelowParams{ID: id, Project: t.ProjectID})
	if err != nil {
		return err
	}
	if len(above)+int(levels) > mostLevels {
		faults.Refuse("parent_id", "too_deep", fmt.Sprintf("Subtasks can have %d levels at most", mostLevels))
	}
	return nil
}

// stayed is asked after a wait for a lock, or after a write that keeps the task in its project. What was read before then
// counts only if nobody has moved the task to another project meanwhile.
func stayed(ctx context.Context, tx *db.Tx, task, project uuid.UUID) error {
	now, err := tx.ProjectOfTask(ctx, task)
	if err != nil {
		return db.Found(err)
	}
	if now != project {
		return fmt.Errorf("%w: the task has just moved to another project", db.ErrBusy)
	}
	return nil
}

func done(err error) error {
	switch code, _ := db.Refused(err); code {
	case "42501":
		return access.ErrForbidden
	case "23503": // a status, a label or a person has gone since check looked. Trying again says which
		return fmt.Errorf("%w: %w", db.ErrBusy, err)
	}
	return err
}

// label adds and removes labels, and gives back all of the task before and after. No two such edits can conflict.
func (c Change) label(ctx context.Context, tx *db.Tx, project, id uuid.UUID) (was, becomes []uuid.UUID, err error) {
	if was, err = tx.LabelsOfTask(ctx, id); err != nil || len(c.AddLabels)+len(c.RemoveLabels) == 0 {
		return was, was, err
	}
	add := slices.Clone(c.AddLabels)
	slices.SortFunc(add, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) // in one order, whoever comes first
	add = slices.Compact(add)
	if n, err := tx.CountLabels(ctx, add); err != nil {
		return nil, nil, err
	} else if int(n) != len(add) {
		return nil, nil, identity.Invalid{{Field: "labels_add", Code: "unknown", Message: "One of these labels does not exist here"}}
	}
	if err := tx.RemoveTaskLabels(ctx, gen.RemoveTaskLabelsParams{Task: id, Ids: c.RemoveLabels}); err != nil {
		return nil, nil, done(err)
	}
	if err := tx.AddTaskLabels(ctx, gen.AddTaskLabelsParams{Project: project, Task: id, Ids: add}); err != nil {
		return nil, nil, done(err)
	}
	becomes, err = tx.LabelsOfTask(ctx, id)
	return was, becomes, err
}

// Create makes a task at the end of the manual order. What the request leaves out gets a sensible value. The caller adds
// the event as the last step, because from there on the whole workspace waits.
func Create(ctx context.Context, tx *db.Tx, project uuid.UUID, c Change) (uuid.UUID, feed.Kind, error) {
	if err := tx.May(ctx, access.TasksCreate, project); err != nil {
		return uuid.Nil, nil, err
	}
	was := row{ProjectID: project}
	if c.Type == nil {
		id, err := tx.DefaultType(ctx)
		if err != nil {
			return uuid.Nil, nil, err
		}
		was.TypeID = id
	}
	if c.Status == nil {
		statuses, err := tx.StatusesOf(ctx, project)
		if err != nil {
			return uuid.Nil, nil, err
		}
		if len(statuses) == 0 {
			return uuid.Nil, nil, fmt.Errorf("the project %s has no status", project)
		}
		was.StatusID = statuses[0].ID
	}
	trim(&c)
	t := c.apply(was)
	custom, filled, err := c.customize(ctx, tx, project, []byte("{}"), true)
	if err != nil {
		return uuid.Nil, nil, err
	}
	if t.Title == "" {
		return uuid.Nil, nil, identity.Invalid{{Field: "title", Code: "required", Message: "This needs a value"}}
	}
	if err := tx.LockProject(ctx, project); err != nil {
		return uuid.Nil, nil, err
	}
	if err := check(ctx, tx, uuid.Nil, was, t); err != nil {
		return uuid.Nil, nil, err
	}
	last, err := none(tx.LastRank(ctx, gen.LastRankParams{Project: project}))
	if err != nil {
		return uuid.Nil, nil, err
	}
	rank := between(last, "")
	number, err := tx.TakeTaskNumber(ctx, project)
	if err != nil {
		return uuid.Nil, nil, done(err)
	}
	id, err := tx.CreateTask(ctx, gen.CreateTaskParams{Project: project, Number: number, Type: t.TypeID, Status: t.StatusID, Parent: t.ParentID, Title: t.Title,
		Description: t.Description, Priority: t.Priority, Assignee: t.AssigneeID, StartDate: t.StartDate, DueDate: t.DueDate, Rank: rank, Custom: custom})
	if err != nil {
		return uuid.Nil, nil, done(err)
	}
	if err := tx.WatchAsMyself(ctx, id); err != nil {
		return uuid.Nil, nil, done(err)
	}
	if t.AssigneeID != nil {
		if err := tx.Watch(ctx, gen.WatchParams{Task: id, Person: *t.AssigneeID}); err != nil {
			return uuid.Nil, nil, done(err)
		}
	}
	_, labels, err := c.label(ctx, tx, project, id)
	event := feed.TaskCreated{Project: project, Task: id, Number: number, Rank: rank, TaskFields: short(t), Labels: labels, Custom: map[string]any{}, Mentioned: mentioned("", t.Description)}
	for name, values := range filled {
		event.Custom[strings.TrimPrefix(name, customName(""))] = values[1]
	}
	return id, event, err
}

func trim(c *Change) {
	if c.Title != nil {
		title := strings.TrimSpace(*c.Title)
		c.Title = &title
	}
}

// Update applies an edit that started from the version base. If somebody else has changed the same fields since then, it
// fails with a Conflict; edits of different fields are both kept. The caller adds the event, as with Create.
func Update(ctx context.Context, tx *db.Tx, id uuid.UUID, base int32, c Change) (feed.Kind, error) {
	project, err := tx.ProjectOfTask(ctx, id)
	if err != nil {
		return nil, db.Found(err)
	}
	if c.Parent.Is { // before the row of the task, as everywhere
		if err := tx.LockProject(ctx, project); err != nil {
			return nil, err
		}
		if err := stayed(ctx, tx, id, project); err != nil {
			return nil, err
		}
	}
	was, err := tx.TaskToChange(ctx, id)
	if err != nil {
		return nil, db.Found(err) // in the bin nothing can be edited
	}
	if base > was.Version {
		return nil, identity.Invalid{{Field: "base_version", Code: "unknown", Message: "This task has no such version yet"}}
	}
	return edit(ctx, tx, id, was, base, c)
}

// edit changes a task whose row is locked.
func edit(ctx context.Context, tx *db.Tx, id uuid.UUID, was row, base int32, c Change) (feed.Kind, error) {
	project := was.ProjectID
	trim(&c)
	t := c.apply(was)
	changed, err := changes(was, t)
	if err != nil {
		return nil, err
	}
	custom, others, err := c.customize(ctx, tx, project, was.Custom, false)
	if err != nil {
		return nil, err
	}
	maps.Copy(changed, others)
	described := t.Description != was.Description
	if base < was.Version { // before the labels are written, because the answer to a conflict shows the task as it is
		if err := conflicts(ctx, tx, id, base, was.Version, changed, described); err != nil {
			return nil, err
		}
	}
	labelled, labels, err := c.label(ctx, tx, project, id)
	if err != nil {
		return nil, err
	}
	relabelled := !slices.Equal(labelled, labels)
	if len(changed) == 0 && !described && !relabelled {
		return nil, feed.ErrUnchanged // also if somebody else has done the same
	}
	if err := check(ctx, tx, id, was, t); err != nil {
		return nil, err
	}
	if relabelled {
		changed["label_ids"] = [2]any{labelled, labels}
	}
	version, err := tx.ChangeTask(ctx, gen.ChangeTaskParams{ID: id, TypeID: t.TypeID, StatusID: t.StatusID, ParentID: t.ParentID, Title: t.Title,
		Description: t.Description, Priority: t.Priority, AssigneeID: t.AssigneeID, StartDate: t.StartDate, DueDate: t.DueDate, Custom: custom})
	if err != nil {
		return nil, done(err)
	}
	if _, given := changed["assignee_id"]; given && t.AssigneeID != nil {
		if err := tx.Watch(ctx, gen.WatchParams{Task: id, Person: *t.AssigneeID}); err != nil {
			return nil, done(err)
		}
	}
	return feed.TaskUpdated{Project: project, Task: id, Version: version, Changes: changed, Description: described, Mentioned: mentioned(was.Description, t.Description)}, nil
}

// conflicts looks for the fields of this edit in the edits after base.
func conflicts(ctx context.Context, tx *db.Tx, id uuid.UUID, base, version int32, changed map[string][2]any, described bool) error {
	edits, err := tx.EditsSince(ctx, gen.EditsSinceParams{Task: &id, Version: base})
	if err != nil {
		return err
	}
	theirs := map[string]bool{}
	for _, edit := range edits {
		var data struct {
			Changes     map[string]json.RawMessage `json:"changes"`
			Description bool                       `json:"description_changed"`
		}
		if err := json.Unmarshal(edit.Data, &data); err != nil {
			return err
		}
		for name := range data.Changes {
			theirs[name] = true
		}
		theirs["description"] = theirs["description"] || data.Description
	}
	if len(edits) < int(version-base) {
		theirs["status_id"] = true // when a status is deleted, its tasks get another one without an event of their own
	}
	var both []string
	for name := range changed {
		if theirs[name] {
			both = append(both, name)
		}
	}
	if described && theirs["description"] {
		both = append(both, "description")
	}
	if both == nil {
		return nil
	}
	slices.Sort(both)
	return Conflict{both}
}
