package http

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

func (s *Server) viewEndpoints() {
	read(s, "/views", access.WorkspaceRead, views)
	create(s, "/views", access.ViewsOwn, []access.Permission{access.ViewsOwn}, s.addView)
	change(s, "PATCH", "/views/{id}", access.ViewsOwn, s.changeView)
	change(s, "DELETE", "/views/{id}", access.ViewsOwn, func(ctx context.Context, tx *db.Tx, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		return nil, workspaces.DeleteView(ctx, tx, s.actor(ctx), in.ID)
	})
}

type viewItem struct {
	ID        uuid.UUID            `json:"id"`
	Name      string               `json:"name"`
	Layout    string               `json:"layout" enum:"list,board,calendar"`
	ProjectID *uuid.UUID           `json:"project_id" nullable:"true" doc:"null: it goes across projects"`
	OwnerID   uuid.UUID            `json:"owner_id" doc:"Only this person changes it"`
	Shared    bool                 `json:"shared" doc:"With everybody who can see the project, or without one with all members except guests"`
	Query     workspaces.ViewQuery `json:"query"`
}

type viewList struct {
	Body struct {
		Items []viewItem `json:"items" doc:"One's own and those that others share, by name"`
		Seq   int64      `json:"seq" doc:"Number of the newest event"`
	}
}

func views(ctx context.Context, tx *db.Tx, _ *struct{}) (*viewList, error) {
	rows, err := tx.Views(ctx)
	if err != nil {
		return nil, err
	}
	var out viewList
	out.Body.Items = []viewItem{}
	for _, r := range rows {
		item := viewItem{ID: r.ID, Name: r.Name, Layout: r.Layout, ProjectID: r.ProjectID, OwnerID: r.OwnerID, Shared: r.Shared}
		if err := json.Unmarshal(r.Query, &item.Query); err != nil {
			return nil, err
		}
		out.Body.Items = append(out.Body.Items, item)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

type made struct {
	Body struct {
		ID uuid.UUID `json:"id"`
	}
}

func (s *Server) addView(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Name      string               `json:"name"`
		Layout    string               `json:"layout" enum:"list,board,calendar"`
		ProjectID *uuid.UUID           `json:"project_id,omitempty"`
		Shared    bool                 `json:"shared,omitempty"`
		Query     workspaces.ViewQuery `json:"query"`
	}
}) (*made, error) {
	b := in.Body
	id, err := workspaces.AddView(ctx, tx, s.actor(ctx), workspaces.View{Project: b.ProjectID, Name: b.Name, Layout: b.Layout, Shared: b.Shared, Query: b.Query})
	var out made
	out.Body.ID = id
	return &out, err
}

func (s *Server) changeView(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name   sent[string]               `json:"name,omitzero"`
		Layout sent[string]               `json:"layout,omitzero" enum:"list,board,calendar"`
		Shared sent[bool]                 `json:"shared,omitzero"`
		Query  sent[workspaces.ViewQuery] `json:"query,omitzero"`
	}
}) (*struct{}, error) {
	b := in.Body
	if err := notEmpty(map[string]bool{"name": b.Name.null(), "layout": b.Layout.null(), "shared": b.Shared.null(), "query": b.Query.null()}); err != nil {
		return nil, err
	}
	return nil, workspaces.ChangeView(ctx, tx, s.actor(ctx), in.ID, func(v *workspaces.View) {
		v.Name, v.Layout, v.Shared, v.Query = or(b.Name.Value, v.Name), or(b.Layout.Value, v.Layout), or(b.Shared.Value, v.Shared), or(b.Query.Value, v.Query)
	})
}

// or is what was sent, or else what was there.
func or[T any](sent *T, was T) T {
	if sent != nil {
		return *sent
	}
	return was
}
