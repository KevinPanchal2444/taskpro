package http

import (
	"cmp"
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

// newStatus says which status a task gets in another project.
type newStatus struct {
	From uuid.UUID `json:"from"`
	To   uuid.UUID `json:"to"`
}

type transferTo struct {
	ProjectID uuid.UUID   `json:"project_id"`
	Statuses  []newStatus `json:"statuses,omitempty" maxItems:"200" doc:"What is missing here gets the status with the same name, or else the first one of the same category"`
}

func (t transferTo) destination() tasks.Destination {
	to := tasks.Destination{Project: t.ProjectID, Statuses: map[uuid.UUID]uuid.UUID{}}
	for _, s := range t.Statuses {
		to.Statuses[s.From] = s.To
	}
	return to
}

// transferTask is changeTasks for a single task, with its whole content as the answer.
func (s *Server) transferTask(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body transferTo
}) (*task, error) {
	moved, events, err := tasks.Transfer(ctx, tx, []tasks.One{{ID: in.ID}}, in.Body.destination())
	if err != nil {
		return nil, err
	}
	if len(moved) == 0 {
		out, err := showTask(ctx, tx, in.ID)
		return out, cmp.Or(err, feed.ErrUnchanged)
	}
	return s.showChanged(ctx, tx, in.ID, events...)
}

type transferPreview struct {
	Body struct {
		Tasks        int         `json:"tasks" doc:"How many tasks move, with all below them. Those that are in the project already do not count"`
		Statuses     []newStatus `json:"statuses" doc:"The status that a task with each of these gets, if the request does not say another one"`
		HiddenFields []uuid.UUID `json:"hidden_fields" doc:"Extra fields with a value that the project does not use. The values stay, and are seen again when the task comes back"`
		LoseAccess   []struct {
			UserID    uuid.UUID `json:"user_id"`
			Concerned bool      `json:"concerned" doc:"Assigned to one of the tasks, watching it, or named in it"`
		} `json:"lose_access" doc:"Who sees the tasks now and cannot see the project"`
	}
}

func beforeTransfer(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		TaskIDs   []uuid.UUID `json:"task_ids" minItems:"1" maxItems:"200"`
		ProjectID uuid.UUID   `json:"project_id"`
	}
}) (*transferPreview, error) {
	p, err := tasks.BeforeTransfer(ctx, tx, in.Body.TaskIDs, in.Body.ProjectID)
	if err != nil {
		return nil, err
	}
	var out transferPreview
	out.Body.Tasks, out.Body.HiddenFields = p.Tasks, p.HiddenFields
	for from, to := range p.Statuses {
		out.Body.Statuses = append(out.Body.Statuses, newStatus{from, to})
	}
	slices.SortFunc(out.Body.Statuses, func(a, b newStatus) int { return cmp.Compare(a.From.String(), b.From.String()) })
	for _, who := range p.LoseAccess {
		out.Body.LoseAccess = append(out.Body.LoseAccess, struct {
			UserID    uuid.UUID `json:"user_id"`
			Concerned bool      `json:"concerned" doc:"Assigned to one of the tasks, watching it, or named in it"`
		}(who))
	}
	return &out, nil
}
