package http

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

func (s *Server) fieldEndpoints() {
	read(s, "/fields", access.WorkspaceRead, fields)
	create(s, "/fields", access.FieldsManage, []access.Permission{access.FieldsManage}, s.addField)
	change(s, "PATCH", "/fields/{id}", access.FieldsManage, s.changeField)
	change(s, "PUT", "/projects/{id}/fields/{field_id}", access.ProjectManage, func(ctx context.Context, tx *db.Tx, in *struct {
		ID      uuid.UUID `path:"id"`
		FieldID uuid.UUID `path:"field_id"`
		Body    struct {
			Position int32 `json:"position" minimum:"0" maximum:"1000" doc:"The lowest comes first"`
			Required bool  `json:"required" doc:"New tasks need a value, and nobody can empty it. Old tasks stay as they are"`
		}
	}) (*struct{}, error) {
		return nil, projects.UseField(ctx, tx, s.actor(ctx), in.ID, in.FieldID, in.Body.Position, in.Body.Required)
	})
	change(s, "DELETE", "/projects/{id}/fields/{field_id}", access.ProjectManage, func(ctx context.Context, tx *db.Tx, in *projectField) (*struct{}, error) {
		return nil, projects.DropField(ctx, tx, s.actor(ctx), in.ID, in.FieldID)
	})
}

type projectField struct {
	ID      uuid.UUID `path:"id"`
	FieldID uuid.UUID `path:"field_id"`
}

type fieldOption struct {
	ID       string `json:"id" doc:"Tasks hold it. Only the server gives ids"`
	Name     string `json:"name"`
	Color    string `json:"color" enum:"gray,blue,cyan,green,amber,red,pink,violet"`
	Archived bool   `json:"archived" doc:"Old tasks keep it, and nobody can choose it any more"`
}

type FieldItem struct {
	ID         uuid.UUID     `json:"id"`
	Name       string        `json:"name"`
	Kind       string        `json:"kind" enum:"text,number,date,select,multi_select,checkbox,url,person"`
	Options    []fieldOption `json:"options" doc:"Of select and multi_select, in their order"`
	ArchivedAt *time.Time    `json:"archived_at" doc:"No task shows it any more. Its values stay stored"`
}

func fieldOf(r gen.FieldsRow) (f FieldItem, err error) {
	f = FieldItem{ID: r.ID, Name: r.Name, Kind: r.Kind, Options: []fieldOption{}, ArchivedAt: inUTC(r.ArchivedAt)}
	return f, json.Unmarshal(r.Options, &f.Options)
}

type field struct {
	Body FieldItem
}

type fieldList struct {
	Body struct {
		Items []FieldItem `json:"items" doc:"All of them, by name. Guests get those of their projects"`
		Seq   int64       `json:"seq" doc:"Number of the newest event"`
	}
}

func fields(ctx context.Context, tx *db.Tx, _ *struct{}) (*fieldList, error) {
	rows, err := tx.Fields(ctx)
	if err != nil {
		return nil, err
	}
	var out fieldList
	for _, r := range rows {
		f, err := fieldOf(r)
		if err != nil {
			return nil, err
		}
		out.Body.Items = append(out.Body.Items, f)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

type optionToSave struct {
	ID       string `json:"id,omitempty" maxLength:"20" doc:"Of an option that is there already. Without it, a new one is made"`
	Name     string `json:"name"`
	Color    string `json:"color" enum:"gray,blue,cyan,green,amber,red,pink,violet"`
	Archived bool   `json:"archived,omitempty"`
}

func optionsFrom(sent []optionToSave) []workspaces.Option {
	options := make([]workspaces.Option, len(sent))
	for i, o := range sent {
		options[i] = workspaces.Option(o)
	}
	return options
}

func (s *Server) addField(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Name    string         `json:"name"`
		Kind    string         `json:"kind" enum:"text,number,date,select,multi_select,checkbox,url,person" doc:"It can never be changed"`
		Options []optionToSave `json:"options,omitempty" maxItems:"100"`
	}
}) (*field, error) {
	r, err := workspaces.AddField(ctx, tx, s.actor(ctx), in.Body.Name, in.Body.Kind, optionsFrom(in.Body.Options))
	if err != nil {
		return nil, err
	}
	f, err := fieldOf(r)
	return &field{f}, err
}

func (s *Server) changeField(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name     sent[string]         `json:"name,omitzero"`
		Options  sent[[]optionToSave] `json:"options,omitzero" maxItems:"300" doc:"All of them, in their new order. Those that are missing become archived"`
		Archived sent[bool]           `json:"archived,omitzero"`
	}
}) (*struct{}, error) {
	b := in.Body
	if err := notEmpty(map[string]bool{"name": b.Name.null(), "options": b.Options.null(), "archived": b.Archived.null()}); err != nil {
		return nil, err
	}
	c := workspaces.FieldChange{Name: b.Name.Value, Archived: b.Archived.Value}
	if b.Options.Value != nil {
		options := optionsFrom(*b.Options.Value)
		c.Options = &options
	}
	return nil, workspaces.ChangeField(ctx, tx, s.actor(ctx), in.ID, c)
}
