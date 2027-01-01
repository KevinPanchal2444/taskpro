package http

import (
	"context"
	"errors"
	"slices"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

func (s *Server) roleEndpoints() {
	read(s, "/roles", access.WorkspaceRead, roleList)
	change(s, "POST", "/roles", access.RolesManage, s.addRole)
	change(s, "PATCH", "/roles/{id}", access.RolesManage, s.changeRole)
	change(s, "DELETE", "/roles/{id}", access.RolesManage, s.deleteRole)
	read(s, "/members/{user_id}/access", access.MembersManage, accessOf)
}

// customRole is a role that the workspace has made itself.
type customRole struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func customOf(id *uuid.UUID, name *string) *customRole {
	if id == nil || name == nil {
		return nil
	}
	return &customRole{*id, *name}
}

type roleItem struct {
	ID          uuid.UUID `json:"id"`
	Scope       string    `json:"scope" enum:"workspace,project" doc:"workspace: it replaces what a member may do. project: it is given to somebody in a project"`
	Name        string    `json:"name"`
	Permissions []string  `json:"permissions"`
	MayChange   bool      `json:"may_change" doc:"False: this role allows more than the person who asks may do, or they may not change roles at all"`
	People      int64     `json:"people" doc:"How many have it. 0 for who may not change roles of this kind"`
	Projects    int64     `json:"projects" doc:"In how many projects, those that the person cannot see included"`
}

type rolesAnswer struct {
	Body List[roleItem]
}

func roleList(ctx context.Context, tx *db.Tx, _ *struct{}) (*rolesAnswer, error) {
	rows, err := tx.Roles(ctx)
	if err != nil {
		return nil, err
	}
	var out rolesAnswer
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, roleItem{r.ID, r.Scope, r.Name, r.Permissions, r.Changeable, r.People, r.Projects})
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

type madeRole struct {
	Body struct {
		ID uuid.UUID `json:"id"`
	}
}

func (s *Server) addRole(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Scope       string   `json:"scope" enum:"workspace,project"`
		Name        string   `json:"name"`
		Permissions []string `json:"permissions" maxItems:"50" doc:"With workspace.read or project.read. Nothing that the person may not do themselves"`
	}
}) (*madeRole, error) {
	var out madeRole
	var err error
	out.Body.ID, err = workspaces.AddRole(ctx, tx, s.actor(ctx), in.Body.Scope, in.Body.Name, in.Body.Permissions)
	return &out, err
}

func (s *Server) changeRole(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name        *string  `json:"name,omitempty"`
		Permissions []string `json:"permissions,omitempty" maxItems:"50" doc:"All of them, also those that stay"`
	}
}) (*struct{}, error) {
	return nil, workspaces.ChangeRole(ctx, tx, s.actor(ctx), in.ID, in.Body.Name, in.Body.Permissions)
}

func (s *Server) deleteRole(ctx context.Context, tx *db.Tx, in *struct {
	ID     uuid.UUID `path:"id"`
	MoveTo string    `query:"move_to" maxLength:"36" doc:"Who has this role gets that one: the name of a fixed role, or the id of an own one of the same kind"`
}) (*struct{}, error) {
	return nil, workspaces.DeleteRole(ctx, tx, s.actor(ctx), in.ID, in.MoveTo)
}

type accessAnswer struct {
	Body struct {
		Workspace  []accessReason  `json:"workspace" doc:"What this person may do apart from projects, and why"`
		Projects   []projectAccess `json:"projects" doc:"Only projects that the person who asks can see too"`
		NextCursor *string         `json:"next_cursor" doc:"For more projects; null: these are the last ones"`
		Seq        int64           `json:"seq"`
	}
}

type projectAccess struct {
	ID       uuid.UUID      `json:"id"`
	Key      string         `json:"key"`
	Name     string         `json:"name"`
	Archived bool           `json:"archived" doc:"True: whatever the reasons say, it can only be read, exported and deleted"`
	Reasons  []accessReason `json:"reasons" doc:"All of them count together"`
}

type accessReason struct {
	Because     string      `json:"because" enum:"workspace_role,setting,project_role,open_project" doc:"workspace_role: the role in the workspace. setting: what the workspace allows its members. project_role: given to them in this project. open_project: the project is open to the workspace"`
	Role        string      `json:"role"`
	CustomRole  *customRole `json:"custom_role" doc:"Its permissions count instead of those of role"`
	Permissions []string    `json:"permissions"`
}

func (*accessReason) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return orNull(s, "custom_role")
}

// reason is the role that somebody was given. The same rule stands in app.my_permissions and app.project_access.
func reason(because, role string, id *uuid.UUID, name *string, own []string, fixed map[string][]string) accessReason {
	r := accessReason{because, role, customOf(id, name), fixed[role]}
	if id != nil {
		r.Permissions = append([]string{}, own...)
	}
	return r
}

func accessOf(ctx context.Context, tx *db.Tx, in *struct {
	UserID uuid.UUID `path:"user_id"`
	Page
}) (*accessAnswer, error) {
	after, err := in.after(uuid.Nil)
	if err != nil {
		return nil, err
	}
	m, err := tx.AccessOfMember(ctx, in.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, access.ErrHidden
	}
	if err != nil {
		return nil, err
	}
	rules, out := access.All(), accessAnswer{}
	role := reason("workspace_role", m.Role, m.RoleID, m.RoleName, m.RolePermissions, rules.Workspace)
	out.Body.Workspace = []accessReason{role}
	if more := rules.WorkspaceIfAllowed[m.Role]; m.RoleID == nil && m.MembersCreateProjects && more != nil {
		out.Body.Workspace = append(out.Body.Workspace, accessReason{"setting", m.Role, nil, more})
	}
	rows, err := tx.AccessInProjects(ctx, gen.AccessInProjectsParams{Person: in.UserID, After: after, IsGuest: m.Role == "guest", Most: in.Limit})
	if err != nil {
		return nil, err
	}
	out.Body.Projects = make([]projectAccess, len(rows))
	for i, r := range rows {
		p := projectAccess{r.ID, r.Key, r.Name, r.ArchivedAt != nil, nil}
		if r.Role != nil {
			p.Reasons = append(p.Reasons, reason("project_role", *r.Role, r.RoleID, r.RoleName, r.RolePermissions, rules.Project))
		}
		if r.Visibility == "workspace" && m.Role != "guest" {
			open := r.DefaultRole
			if slices.Contains(role.Permissions, string(access.ProjectsManageOpen)) {
				open = "manager"
			}
			p.Reasons = append(p.Reasons, accessReason{"open_project", open, nil, rules.Project[open]})
		}
		out.Body.Projects[i] = p
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.next(len(rows), rows[len(rows)-1].ID)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

// roleIn is what somebody may do in a project, as the highest fixed role whose permissions they all have.
func roleIn(p gen.ShowProjectRow, r gen.ProjectPeopleAfterRow) string {
	var may []string
	if r.OwnRole != nil {
		may = append(may, access.All().Project[*r.OwnRole]...)
		if r.RoleID != nil {
			may = slices.Clone(r.RolePermissions)
		}
	}
	if p.Visibility == "workspace" && r.InWorkspace != "guest" {
		open := p.DefaultRole
		if r.InWorkspace == "owner" || r.InWorkspace == "admin" || r.ManagesOpen {
			open = "manager"
		}
		may = append(may, access.All().Project[open]...)
	}
	return level(may)
}
