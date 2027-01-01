package http

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

func (s *Server) taskEndpoints() {
	// These find the project only in the request, so tasks.Create asks for the permission, and the rules of the database decide
	// who finds a key.
	create(s, "/tasks", "", []access.Permission{access.TasksCreate}, s.createTask)
	const some = "/tasks/read"
	s.withoutEvent["POST "+inWorkspace+some] = "it only reads"
	workspaceEndpoint(s, "POST", some, access.WorkspaceRead, s.DB.Read, readTasks)
	endpointAsking(s, "GET", "/task-keys/{key}", "", []access.Permission{access.ProjectRead}, s.DB.Read, place(taskByKey), taskByKey)
	read(s, "/tasks/{id}", access.ProjectRead, func(ctx context.Context, tx *db.Tx, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*task, error) {
		return showTask(ctx, tx, in.ID)
	})
	endpointAsking(s, "POST", "/tasks/bulk", "", []access.Permission{access.TasksEdit, access.TasksDelete, access.TasksCreate}, s.changing(), place(s.changeTasks), s.changeTasks)
	moving := []access.Permission{access.TasksEdit, access.TasksCreate} // the first one here and the second one there
	endpointAsking(s, "POST", "/tasks/{id}/transfer", access.TasksEdit, moving, s.changing(), place(s.transferTask), s.transferTask)
	const preview = "/tasks/transfer/preview"
	s.withoutEvent["POST "+inWorkspace+preview] = "it only reads"
	endpointAsking(s, "POST", preview, "", moving, s.DB.Read, place(beforeTransfer), beforeTransfer)
	change(s, "PATCH", "/tasks/{id}", access.TasksEdit, s.changeTask)
	change(s, "POST", "/tasks/{id}/move", access.TasksEdit, s.moveTask)
	change(s, "DELETE", "/tasks/{id}", access.TasksDelete, s.deleteTask)
	change(s, "POST", "/tasks/{id}/restore", access.TasksDelete, s.restoreTask)
	changeWithoutEvent(s, "POST", "/tasks/{id}/purge", access.TasksPurge, "the job purge_tasks deletes the task and writes the event", func(ctx context.Context, tx *db.Tx, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		return nil, tasks.ToPurge(ctx, tx, s.sentFrom(ctx), answerOf(ctx).session.UserID, in.ID)
	})
	read(s, "/projects/{id}/bin", access.ProjectRead, bin)
}

type TaskItem struct {
	ID             uuid.UUID      `json:"id"`
	Key            string         `json:"key"`
	ProjectID      uuid.UUID      `json:"project_id"`
	Number         int32          `json:"number"`
	TypeID         uuid.UUID      `json:"type_id"`
	StatusID       uuid.UUID      `json:"status_id"`
	ParentID       *uuid.UUID     `json:"parent_id" nullable:"true"`
	Title          string         `json:"title"`
	Priority       int16          `json:"priority" doc:"0: none, 1: low, 2: medium, 3: high, 4: urgent"`
	AssigneeID     *uuid.UUID     `json:"assignee_id" nullable:"true"`
	StartDate      *feed.Day      `json:"start_date" format:"date"`
	DueDate        *feed.Day      `json:"due_date" format:"date"`
	Rank           string         `json:"rank" doc:"Place in the manual order: sorts by its bytes, then by id. It cannot be sent"`
	LabelIDs       []uuid.UUID    `json:"label_ids"`
	Custom         map[string]any `json:"custom" doc:"Values of the extra fields that the project uses, by the id of the field: a text, a number, a day like 2027-03-01, the id of an option or a list of them, true, an address, or the id of a person. Those without a value are missing"`
	Version        int32          `json:"version"`
	CreatedBy      uuid.UUID      `json:"created_by"`
	ExternalAuthor *string        `json:"external_author" doc:"Name from the old system, for an imported task whose author has no account"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	CompletedAt    *time.Time     `json:"completed_at"`
	DeletedAt      *time.Time     `json:"deleted_at" doc:"It is in the bin"`
	BlockedBy      []uuid.UUID    `json:"blocked_by" doc:"The tasks that block this one, finished ones too, as far as the person can see them"`
	Blocked        bool           `json:"blocked" doc:"At least one of them is still open. It prevents nothing"`
	Counts         struct {
		Comments     int64 `json:"comments"`
		Files        int64 `json:"files"`
		Subtasks     int64 `json:"subtasks"`
		SubtasksDone int64 `json:"subtasks_done"`
	} `json:"counts"`
}

// taskItems gives back the tasks in the order of ids, without those that the person cannot see.
func taskItems(ctx context.Context, tx *db.Tx, ids []uuid.UUID) ([]TaskItem, error) {
	rows, err := tx.TasksByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make([]TaskItem, len(rows))
	for i, r := range rows {
		items[i] = TaskItem{ID: r.ID, Key: r.Key + "-" + strconv.Itoa(int(r.Number)), ProjectID: r.ProjectID, Number: r.Number, TypeID: r.TypeID, StatusID: r.StatusID,
			ParentID: r.ParentID, Title: r.Title, Priority: r.Priority, AssigneeID: r.AssigneeID, StartDate: feed.DayOf(r.StartDate), DueDate: feed.DayOf(r.DueDate),
			Rank: r.Rank, LabelIDs: r.LabelIds, Version: r.Version, CreatedBy: r.CreatedBy, ExternalAuthor: r.ExternalAuthor, CreatedAt: r.CreatedAt.UTC(),
			UpdatedAt: r.UpdatedAt.UTC(), CompletedAt: inUTC(r.CompletedAt), DeletedAt: inUTC(r.DeletedAt), BlockedBy: r.BlockedBy, Blocked: r.Blocked}
		if err := json.Unmarshal(r.Custom, &items[i].Custom); err != nil {
			return nil, err
		}
		c := &items[i].Counts
		c.Comments, c.Files, c.Subtasks, c.SubtasksDone = r.Comments, r.Files, r.Subtasks, r.SubtasksDone
	}
	return items, nil
}

type taskBody struct {
	TaskItem
	Description string      `json:"description" doc:"Markdown"`
	Subtasks    []TaskItem  `json:"subtasks" doc:"The first 200 of those directly below, in the manual order"`
	Links       []linkItem  `json:"links" doc:"Those of which the person can see both tasks"`
	Files       []fileItem  `json:"files" doc:"The first 500, those of its comments too, in the order of uploading"`
	WatcherIDs  []uuid.UUID `json:"watcher_ids" doc:"Who hears about the task"`
	Seq         int64       `json:"seq" doc:"Number of the newest event"`
}

type task struct {
	Body taskBody
}

func showTask(ctx context.Context, tx *db.Tx, id uuid.UUID) (*task, error) {
	items, err := taskItems(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, access.ErrHidden
	}
	out := task{taskBody{TaskItem: items[0]}}
	if out.Body.Description, err = tx.DescriptionOf(ctx, id); err != nil {
		return nil, err
	}
	below, err := tx.SubtasksOf(ctx, gen.SubtasksOfParams{Project: items[0].ProjectID, Parent: &id})
	if err != nil {
		return nil, err
	}
	if out.Body.Subtasks, err = taskItems(ctx, tx, below); err != nil {
		return nil, err
	}
	if out.Body.Links, err = linksOf(ctx, tx, id); err != nil {
		return nil, err
	}
	attached, err := tx.FilesOfTask(ctx, &id)
	if err != nil {
		return nil, err
	}
	out.Body.Files = make([]fileItem, len(attached))
	for i, f := range attached {
		out.Body.Files[i] = fileOf(gen.ShowFileRow(f))
	}
	if out.Body.WatcherIDs, err = tx.WatchersOf(ctx, id); err != nil {
		return nil, err
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

var taskKey = regexp.MustCompile(`^([A-Z][A-Z0-9]{1,9})-([1-9][0-9]{0,8})$`)

func taskByKey(ctx context.Context, tx *db.Tx, in *struct {
	Key string `path:"key" doc:"Such as OPS-12. An old key works too; the answer has the new one"`
}) (*task, error) {
	parts := taskKey.FindStringSubmatch(strings.ToUpper(in.Key))
	if parts == nil {
		return nil, access.ErrHidden
	}
	number, err := strconv.ParseInt(parts[2], 10, 32)
	if err != nil {
		return nil, err
	}
	id, err := tx.TaskByKey(ctx, gen.TaskByKeyParams{Key: parts[1], Number: int32(number)})
	if err != nil {
		return nil, db.Found(err)
	}
	return showTask(ctx, tx, id)
}

type taskList struct {
	Body struct {
		Items []TaskItem `json:"items" doc:"In the order in which they were asked for. Those that do not exist, or that one may not see, are missing"`
		Seq   int64      `json:"seq" doc:"Number of the newest event"`
	}
}

func readTasks(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"200"`
	}
}) (*taskList, error) {
	var out taskList
	var err error
	if out.Body.Items, err = taskItems(ctx, tx, in.Body.IDs); err != nil {
		return nil, err
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

// TaskFields are what a request can say about a task. What is not sent stays as it is.
type TaskFields struct {
	Title       sent[string]    `json:"title,omitzero" doc:"A new task needs one"`
	Description sent[string]    `json:"description,omitzero" doc:"Markdown"`
	ParentID    sent[uuid.UUID] `json:"parent_id,omitzero" nullable:"true" doc:"Another task of the project. Four levels at most"`
	SharedFields
}

// SharedFields are those that many tasks can get at once.
type SharedFields struct {
	TypeID     sent[uuid.UUID] `json:"type_id,omitzero"`
	StatusID   sent[uuid.UUID] `json:"status_id,omitzero"`
	Priority   sent[int16]     `json:"priority,omitzero" minimum:"0" maximum:"4" doc:"0: none, 1: low, 2: medium, 3: high, 4: urgent"`
	AssigneeID sent[uuid.UUID] `json:"assignee_id,omitzero" nullable:"true" doc:"Somebody who can see the project. /people has the ids, names and addresses"`
	StartDate  sent[string]    `json:"start_date,omitzero" format:"date" nullable:"true"`
	DueDate    sent[string]    `json:"due_date,omitzero" format:"date" nullable:"true"`
	LabelsAdd  []uuid.UUID     `json:"labels_add,omitempty" maxItems:"50" doc:"Ids of labels that are added. The answer has all of them as label_ids"`
	Custom     map[string]any  `json:"custom,omitempty" doc:"Extra fields by their id. Those that are not here stay as they are, and null empties one"`
}

func (f TaskFields) change() (tasks.Change, error) {
	if err := notEmpty(map[string]bool{"title": f.Title.null(), "description": f.Description.null(), "type_id": f.TypeID.null(),
		"status_id": f.StatusID.null(), "priority": f.Priority.null()}); err != nil {
		return tasks.Change{}, err
	}
	c := tasks.Change{Title: f.Title.Value, Description: f.Description.Value, Type: f.TypeID.Value, Status: f.StatusID.Value, Priority: f.Priority.Value,
		Parent: tasks.Optional[uuid.UUID](f.ParentID), Assignee: tasks.Optional[uuid.UUID](f.AssigneeID), AddLabels: f.LabelsAdd, Custom: f.Custom}
	c.Start.Is, c.Due.Is = f.StartDate.Is, f.DueDate.Is
	for _, d := range []struct {
		name string
		from *string
		to   **time.Time
	}{{"start_date", f.StartDate.Value, &c.Start.Value}, {"due_date", f.DueDate.Value, &c.Due.Value}} {
		if d.from == nil {
			continue
		}
		t, err := time.Parse(time.DateOnly, *d.from)
		if err != nil || t.Year() < 1 {
			return c, Fault{Code: ValidationFailed, Fields: []FieldFault{{d.name, "invalid", "Write a day like 2027-03-01"}}}
		}
		*d.to = &t
	}
	return c, nil
}

// showChanged adds the event after everything has been read, so that the rest of the workspace waits as short as possible.
func (s *Server) showChanged(ctx context.Context, tx *db.Tx, id uuid.UUID, events ...feed.Kind) (*task, error) {
	out, err := showTask(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	err = feed.Add(ctx, tx, s.sentFrom(ctx), events...)
	out.Body.Seq = tx.NewestEvent
	return out, err
}

type newTask struct {
	Body struct {
		ProjectID uuid.UUID `json:"project_id"`
		TaskFields
	}
}

func (n *newTask) project() uuid.UUID { return n.Body.ProjectID }

func (s *Server) createTask(ctx context.Context, tx *db.Tx, in *newTask) (*task, error) {
	c, err := in.Body.change()
	if err != nil {
		return nil, err
	}
	id, event, err := tasks.Create(ctx, tx, in.Body.ProjectID, c)
	if err != nil {
		return nil, err
	}
	return s.showChanged(ctx, tx, id, event)
}

func (s *Server) changeTask(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		BaseVersion int32 `json:"base_version" minimum:"1" doc:"The version that the person had before them"`
		Changes     struct {
			TaskFields
			LabelsRemove []uuid.UUID `json:"labels_remove,omitempty" maxItems:"50" doc:"Ids of labels that are taken away"`
		} `json:"changes"`
	}
}) (*task, error) {
	c, err := in.Body.Changes.change()
	if err != nil {
		return nil, err
	}
	c.RemoveLabels = in.Body.Changes.LabelsRemove
	event, changed := tasks.Update(ctx, tx, in.ID, in.Body.BaseVersion, c)
	if changed == nil {
		return s.showChanged(ctx, tx, in.ID, event)
	}
	conflict, both := errors.AsType[tasks.Conflict](changed)
	if !both && !errors.Is(changed, feed.ErrUnchanged) {
		return nil, changed
	}
	out, err := showTask(ctx, tx, in.ID)
	if err != nil {
		return nil, err
	}
	if both {
		fault := Fault{Code: Conflict, Current: out.Body}
		for _, field := range conflict.Fields {
			fault.Fields = append(fault.Fields, FieldFault{field, "conflict", "Somebody else has changed this meanwhile"})
		}
		return nil, fault
	}
	return out, changed
}

func (s *Server) moveTask(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		StatusID *uuid.UUID `json:"status_id,omitempty" doc:"The column. Without it the status stays, and neighbours can have any status"`
		AfterID  *uuid.UUID `json:"after_id,omitempty" doc:"The task above. It decides if both are sent and are no longer next to each other"`
		BeforeID *uuid.UUID `json:"before_id,omitempty" doc:"The task below. Without both, or if both are gone: to the end"`
	}
}) (*task, error) {
	events, err := tasks.Move(ctx, tx, in.ID, tasks.Place{Status: in.Body.StatusID, After: in.Body.AfterID, Before: in.Body.BeforeID})
	if err != nil && !errors.Is(err, feed.ErrUnchanged) {
		return nil, err
	}
	if err != nil {
		out, wrong := showTask(ctx, tx, in.ID)
		return out, cmp.Or(wrong, err)
	}
	return s.showChanged(ctx, tx, in.ID, events...)
}
