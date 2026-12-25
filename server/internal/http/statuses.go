package http

import (
	"context"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
)

func (s *Server) statusEndpoints() {
	create(s, "/projects/{id}/statuses", access.ProjectManage, []access.Permission{access.ProjectManage}, s.addStatus)
	change(s, "PUT", "/projects/{id}/statuses/order", access.ProjectManage, func(ctx context.Context, tx *db.Tx, in *struct {
		ID   uuid.UUID `path:"id"`
		Body struct {
			IDs []uuid.UUID `json:"ids" minItems:"1" maxItems:"30" doc:"All statuses of the project, in their new order"`
		}
	}) (*struct{}, error) {
		return nil, projects.OrderStatuses(ctx, tx, s.actor(ctx), in.ID, in.Body.IDs)
	})
	change(s, "PATCH", "/statuses/{id}", access.ProjectManage, s.changeStatus)
	change(s, "DELETE", "/statuses/{id}", access.ProjectManage, func(ctx context.Context, tx *db.Tx, in *struct {
		ID     uuid.UUID `path:"id"`
		MoveTo string    `query:"move_to" format:"uuid" doc:"The status that takes over its tasks. Without it, a status with tasks is still_in_use"`
	}) (*struct{}, error) {
		var to *uuid.UUID
		if in.MoveTo != "" {
			id, err := uuid.Parse(in.MoveTo)
			if err != nil {
				return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"move_to", "invalid", "This is not an id"}}}
			}
			to = &id
		}
		return nil, projects.DeleteStatus(ctx, tx, s.actor(ctx), in.ID, to)
	})
}

type status struct {
	Body statusItem
}

func (s *Server) addStatus(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name     string `json:"name"`
		Category string `json:"category" enum:"backlog,todo,in_progress,done,cancelled"`
		Color    string `json:"color" enum:"gray,blue,cyan,green,amber,red,pink,violet"`
	}
}) (*status, error) {
	r, err := projects.AddStatus(ctx, tx, s.actor(ctx), in.ID, in.Body.Name, in.Body.Category, in.Body.Color)
	if err != nil {
		return nil, err
	}
	return &status{statusItem{r.ID, r.Name, r.Category, r.Color, r.Position}}, nil
}

func (s *Server) changeStatus(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name     sent[string] `json:"name,omitzero"`
		Category sent[string] `json:"category,omitzero" enum:"backlog,todo,in_progress,done,cancelled" doc:"Its tasks count as done with done and cancelled"`
		Color    sent[string] `json:"color,omitzero" enum:"gray,blue,cyan,green,amber,red,pink,violet"`
	}
}) (*struct{}, error) {
	b := in.Body
	if err := notEmpty(map[string]bool{"name": b.Name.null(), "category": b.Category.null(), "color": b.Color.null()}); err != nil {
		return nil, err
	}
	return nil, projects.ChangeStatus(ctx, tx, s.actor(ctx), in.ID, projects.StatusChange{Name: b.Name.Value, Category: b.Category.Value, Color: b.Color.Value})
}
