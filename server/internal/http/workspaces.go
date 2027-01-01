package http

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

func (s *Server) workspaceEndpoints() {
	account(s, "GET", "/api/v1/setup", access.Public, s.setupState)
	account(s, "POST", "/api/v1/setup", access.Public, s.setUp)
	account(s, "POST", "/api/v1/workspaces", access.Self, s.createWorkspace)
	read(s, "", access.WorkspaceRead, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*workspace, error) { return showWorkspace(ctx, tx) })
	change(s, "PATCH", "", access.WorkspaceManage, s.changeWorkspace)
	change(s, "DELETE", "", access.WorkspaceDelete, s.deleteWorkspace)
	change(s, "POST", "/leave", access.WorkspaceRead, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*struct{}, error) {
		return nil, workspaces.Leave(ctx, tx, s.actor(ctx))
	})
	read(s, "/changes", access.WorkspaceRead, s.changes)
	read(s, "/people", access.WorkspaceRead, people)
	read(s, "/members", access.MembersRead, members)
	change(s, "PATCH", "/members/{user_id}", access.MembersManage, func(ctx context.Context, tx *db.Tx, in *roleChange) (*struct{}, error) {
		return nil, workspaces.SetRole(ctx, tx, s.actor(ctx), in.UserID, workspaces.Wish{Role: in.Body.Role, Own: in.Body.RoleID})
	})
	change(s, "DELETE", "/members/{user_id}", access.MembersManage, func(ctx context.Context, tx *db.Tx, in *person) (*struct{}, error) {
		return nil, workspaces.Remove(ctx, tx, s.actor(ctx), in.UserID)
	})
	change(s, "PUT", "/owners/{user_id}", access.OwnersManage, func(ctx context.Context, tx *db.Tx, in *person) (*struct{}, error) {
		return nil, workspaces.SetRole(ctx, tx, s.actor(ctx), in.UserID, workspaces.Wish{Role: "owner"})
	})
	change(s, "DELETE", "/owners/{user_id}", access.OwnersManage, func(ctx context.Context, tx *db.Tx, in *person) (*struct{}, error) {
		return nil, workspaces.RemoveOwner(ctx, tx, s.actor(ctx), in.UserID)
	})
}

func (s *Server) actor(ctx context.Context) workspaces.Actor {
	_, session := s.from(ctx)
	return workspaces.Actor{User: session.UserID, Origin: s.sentFrom(ctx)}
}

type setupState struct {
	Body struct {
		Open bool `json:"open" doc:"True: nobody has set up this server yet"`
	}
}

func (s *Server) setupState(ctx context.Context, _ *struct{}) (*setupState, error) {
	open, err := s.Accounts.SetupOpen(ctx)
	var out setupState
	out.Body.Open = open
	return &out, err
}

type setupRequest struct {
	Body struct {
		Token     string `json:"token" doc:"What stands after # in the address from the log of the server"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		Password  string `json:"password"`
		Workspace struct {
			Name string `json:"name"`
			Slug string `json:"slug"`
		} `json:"workspace"`
	}
}

type setUpDone struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
}

func (s *Server) setUp(ctx context.Context, in *setupRequest) (*setUpDone, error) {
	client, _ := s.from(ctx)
	b := in.Body
	token, err := s.Accounts.SetUp(ctx, client, identity.FirstPerson{Token: b.Token, Name: b.Name, Email: b.Email, Password: b.Password},
		func(tx *db.Tx, user uuid.UUID) error {
			err := workspaces.Create(ctx, tx, workspaces.Actor{User: user, Origin: s.sentFrom(ctx)}, b.Workspace.Name, b.Workspace.Slug)
			if faults, ok := errors.AsType[identity.Invalid](err); ok {
				for i := range faults {
					faults[i].Field = "workspace." + faults[i].Field
				}
			}
			return err
		})
	if err != nil {
		return nil, err
	}
	return &setUpDone{sessionCookie(token)}, nil
}

type workspace struct {
	Body struct {
		ID                    uuid.UUID `json:"id"`
		Name                  string    `json:"name"`
		Slug                  string    `json:"slug" doc:"The part of the address that stands for this workspace"`
		MembersCreateProjects bool      `json:"members_create_projects"`
		MembersCreateTokens   bool      `json:"members_create_tokens"`
		Role                  string    `json:"role" enum:"owner,admin,member,guest" doc:"Of the person who asks"`
		Permissions           []string  `json:"permissions" doc:"Of the person who asks, apart from projects"`
		Seq                   int64     `json:"seq" doc:"Number of the newest event"`
	}
}

func showWorkspace(ctx context.Context, tx *db.Tx) (*workspace, error) {
	w, err := tx.ShowWorkspace(ctx)
	var out workspace
	b := &out.Body
	b.ID, b.Name, b.Slug, b.MembersCreateProjects, b.MembersCreateTokens = w.ID, w.Name, w.Slug, w.MembersCreateProjects, w.MembersCreateTokens
	b.Role, b.Permissions, b.Seq = w.Role, w.Permissions, w.LastSeq
	return &out, err
}

func (s *Server) createWorkspace(ctx context.Context, in *struct {
	Body struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
}) (out *workspace, err error) {
	by := s.actor(ctx)
	err = s.DB.Change(ctx, db.Who{User: by.User}, func(tx *db.Tx) (err error) {
		if err := workspaces.Create(ctx, tx, by, in.Body.Name, in.Body.Slug); err != nil {
			return err
		}
		out, err = showWorkspace(ctx, tx)
		return err
	})
	return out, err
}

func (s *Server) changeWorkspace(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Name                  sent[string] `json:"name,omitzero"`
		Slug                  sent[string] `json:"slug,omitzero"`
		MembersCreateProjects sent[bool]   `json:"members_create_projects,omitzero"`
		MembersCreateTokens   sent[bool]   `json:"members_create_tokens,omitzero"`
	}
}) (*workspace, error) {
	b := in.Body
	if err := notEmpty(map[string]bool{"name": b.Name.null(), "slug": b.Slug.null(),
		"members_create_projects": b.MembersCreateProjects.null(), "members_create_tokens": b.MembersCreateTokens.null()}); err != nil {
		return nil, err
	}
	changed := workspaces.Update(ctx, tx, s.actor(ctx), workspaces.Change{Name: b.Name.Value, Slug: b.Slug.Value,
		MembersCreateProjects: b.MembersCreateProjects.Value, MembersCreateTokens: b.MembersCreateTokens.Value})
	if changed != nil && !errors.Is(changed, feed.ErrUnchanged) {
		return nil, changed
	}
	out, err := showWorkspace(ctx, tx)
	return out, cmp.Or(err, changed)
}

func (s *Server) deleteWorkspace(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Name string `json:"name" doc:"The name of the workspace, typed by the person"`
	}
}) (*struct{}, error) {
	_, session := s.from(ctx)
	if err := s.Accounts.Confirmed(session); err != nil {
		return nil, err
	}
	return nil, workspaces.Delete(ctx, tx, s.actor(ctx), in.Body.Name)
}

type person struct {
	UserID uuid.UUID `path:"user_id"`
}

type roleChange struct {
	UserID uuid.UUID `path:"user_id"`
	Body   struct {
		Role   string     `json:"role,omitempty" enum:"admin,member,guest"`
		RoleID *uuid.UUID `json:"role_id,omitempty" doc:"Instead of role: one of the workspace's own roles"`
	}
}

type personList struct {
	Body List[personItem]
}

type personItem struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Avatar *string   `json:"avatar" doc:"null: no picture. Another value whenever it changes, for ?v= in its address"`
	Email  *string   `json:"email" doc:"null if this person has left, or if the person who asks may not see addresses"`
	Active bool      `json:"active" doc:"False: this person has left, but old tasks still name them"`
}

func people(ctx context.Context, tx *db.Tx, in *struct{ Page }) (*personList, error) {
	after, err := in.after(uuid.Nil)
	if err != nil {
		return nil, err
	}
	rows, err := tx.PeopleAfter(ctx, gen.PeopleAfterParams{After: after, Most: in.Limit})
	if err != nil {
		return nil, err
	}
	var out personList
	for _, r := range rows {
		item := personItem{ID: r.ID, Name: r.Name, Avatar: r.AvatarKey, Active: r.Active}
		if r.Email != "" {
			item.Email = &r.Email
		}
		out.Body.Items = append(out.Body.Items, item)
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.next(len(rows), rows[len(rows)-1].ID)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

type memberList struct {
	Body List[memberItem]
}

type memberItem struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Avatar *string   `json:"avatar" doc:"null: no picture. Another value whenever it changes, for ?v= in its address"`
	Email  string    `json:"email"`
	Role   string    `json:"role" enum:"owner,admin,member,guest"`
	// CustomRole counts instead of Role.
	CustomRole *customRole `json:"custom_role" doc:"A role of the workspace's own, which counts instead of role"`
	JoinedAt   time.Time   `json:"joined_at"`
}

func (*memberItem) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return orNull(s, "custom_role")
}

func members(ctx context.Context, tx *db.Tx, in *struct{ Page }) (*memberList, error) {
	after, err := in.after(uuid.Nil)
	if err != nil {
		return nil, err
	}
	rows, err := tx.MembersAfter(ctx, gen.MembersAfterParams{After: after, Most: in.Limit})
	if err != nil {
		return nil, err
	}
	var out memberList
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, memberItem{r.ID, r.Name, r.AvatarKey, r.Email, r.Role, customOf(r.RoleID, r.RoleName), r.JoinedAt.UTC()})
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.next(len(rows), rows[len(rows)-1].ID)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}
