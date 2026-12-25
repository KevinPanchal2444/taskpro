package http

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

func (s *Server) labelEndpoints() {
	read(s, "/labels", access.WorkspaceRead, labels)
	create(s, "/labels", access.LabelsCreate, []access.Permission{access.LabelsCreate}, s.addLabel)
	change(s, "PATCH", "/labels/{id}", access.LabelsManage, s.changeLabel)
	change(s, "DELETE", "/labels/{id}", access.LabelsManage, func(ctx context.Context, tx *db.Tx, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		return nil, workspaces.DeleteLabel(ctx, tx, s.actor(ctx), in.ID)
	})
	read(s, "/task-types", access.WorkspaceRead, taskTypes)
}

type labelItem struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Color string    `json:"color" enum:"gray,blue,cyan,green,amber,red,pink,violet"`
}

type label struct {
	Body labelItem
}

type labelList struct {
	Body struct {
		Items []labelItem `json:"items" doc:"All of them, by name. Guests get those that are used in their projects"`
		Seq   int64       `json:"seq" doc:"Number of the newest event"`
	}
}

func labels(ctx context.Context, tx *db.Tx, _ *struct{}) (*labelList, error) {
	rows, err := tx.Labels(ctx)
	if err != nil {
		return nil, err
	}
	var out labelList
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, labelItem(r))
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

func (s *Server) addLabel(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Name  string `json:"name"`
		Color string `json:"color" enum:"gray,blue,cyan,green,amber,red,pink,violet"`
	}
}) (*label, error) {
	r, err := workspaces.AddLabel(ctx, tx, s.actor(ctx), in.Body.Name, in.Body.Color)
	if err != nil {
		return nil, err
	}
	return &label{labelItem(r)}, nil
}

func (s *Server) changeLabel(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name  sent[string] `json:"name,omitzero"`
		Color sent[string] `json:"color,omitzero" enum:"gray,blue,cyan,green,amber,red,pink,violet"`
	}
}) (*struct{}, error) {
	if err := notEmpty(map[string]bool{"name": in.Body.Name.null(), "color": in.Body.Color.null()}); err != nil {
		return nil, err
	}
	return nil, workspaces.ChangeLabel(ctx, tx, s.actor(ctx), in.ID, in.Body.Name.Value, in.Body.Color.Value)
}

type taskTypeItem struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Icon       string     `json:"icon"`
	Color      string     `json:"color" enum:"gray,blue,cyan,green,amber,red,pink,violet"`
	Position   int32      `json:"position"`
	IsDefault  bool       `json:"is_default" doc:"Of a new task, if nothing else is chosen"`
	ArchivedAt *time.Time `json:"archived_at" doc:"Old tasks keep it, new ones cannot get it"`
}

type taskTypeList struct {
	Body struct {
		Items []taskTypeItem `json:"items" doc:"In their order"`
		Seq   int64          `json:"seq" doc:"Number of the newest event"`
	}
}

func taskTypes(ctx context.Context, tx *db.Tx, _ *struct{}) (*taskTypeList, error) {
	rows, err := tx.TaskTypes(ctx)
	if err != nil {
		return nil, err
	}
	var out taskTypeList
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, taskTypeItem{r.ID, r.Name, r.Icon, r.Color, r.Position, r.IsDefault, inUTC(r.ArchivedAt)})
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}
