package http

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

func (s *Server) projectEndpoints() {
	read(s, "/projects", access.WorkspaceRead, projectList)
	read(s, "/projects/private", access.ProjectsJoin, privateProjects)
	create(s, "/projects", access.ProjectsCreate, []access.Permission{access.ProjectsCreate}, s.createProject)
	const one = "/projects/{id}"
	read(s, one, access.ProjectRead, func(ctx context.Context, tx *db.Tx, in *projectID) (*project, error) {
		return showProject(ctx, tx, in.ID)
	})
	changeIf(s, "PATCH", one, []access.Permission{access.ProjectManage, access.ProjectMembers}, s.changeProject)
	change(s, "DELETE", one, access.ProjectDelete, func(ctx context.Context, tx *db.Tx, in *projectID) (*struct{}, error) {
		return nil, projects.Delete(ctx, tx, s.actor(ctx), in.ID)
	})
	change(s, "POST", one+"/restore", access.ProjectDelete, func(ctx context.Context, tx *db.Tx, in *projectID) (*struct{}, error) {
		return nil, projects.Restore(ctx, tx, s.actor(ctx), in.ID)
	})
	change(s, "POST", one+"/join", access.ProjectsJoin, func(ctx context.Context, tx *db.Tx, in *projectID) (*struct{}, error) {
		return nil, projects.Join(ctx, tx, s.actor(ctx), in.ID)
	})
	read(s, one+"/members", access.ProjectRead, projectPeople)
	change(s, "PUT", one+"/members/{user_id}", access.ProjectMembers, func(ctx context.Context, tx *db.Tx, in *projectRole) (*struct{}, error) {
		return nil, projects.SetRole(ctx, tx, s.actor(ctx), in.ID, in.UserID, workspaces.Wish{Role: in.Body.Role, Own: in.Body.RoleID})
	})
	changeIf(s, "DELETE", one+"/members/{user_id}", []access.Permission{access.ProjectMembers}, func(ctx context.Context, tx *db.Tx, in *projectPerson) (*struct{}, error) {
		return nil, projects.Remove(ctx, tx, s.actor(ctx), in.ID, in.UserID)
	})
}

type projectID struct {
	ID uuid.UUID `path:"id"`
}

type projectPerson struct {
	ID     uuid.UUID `path:"id"`
	UserID uuid.UUID `path:"user_id"`
}

type projectRole struct {
	ID     uuid.UUID `path:"id"`
	UserID uuid.UUID `path:"user_id"`
	Body   struct {
		Role   string     `json:"role,omitempty" enum:"manager,contributor,commenter,viewer"`
		RoleID *uuid.UUID `json:"role_id,omitempty" doc:"Instead of role: one of the workspace's own roles for projects"`
	}
}

// ranking begins with the role that may do most.
var ranking = []string{"manager", "contributor", "commenter", "viewer"}

// level is the highest fixed role that is contained in these permissions.
func level(permissions []string) string {
	for _, role := range ranking {
		if !slices.ContainsFunc(access.All().Project[role], func(p string) bool { return !slices.Contains(permissions, p) }) {
			return role
		}
	}
	return ranking[len(ranking)-1]
}

type ProjectItem struct {
	ID           uuid.UUID  `json:"id"`
	Key          string     `json:"key" doc:"Stands before the number of each task and never changes"`
	Name         string     `json:"name"`
	Visibility   string     `json:"visibility" enum:"workspace,private" doc:"workspace: open to everybody in it except guests"`
	DefaultRole  string     `json:"default_role" enum:"contributor,commenter,viewer" doc:"What an open project lets members do"`
	Role         string     `json:"role" enum:"manager,contributor,commenter,viewer" doc:"Of the person who asks: the highest one whose permissions they all have"`
	CreatesTasks bool       `json:"creates_tasks" doc:"Whether the person who asks may create tasks here. A role of the workspace's own can allow this without more"`
	ArchivedAt   *time.Time `json:"archived_at"`
	DeletedAt    *time.Time `json:"deleted_at" doc:"It can be restored for 30 days"`
}

func inUTC(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	utc := at.UTC()
	return &utc
}

type projectPage struct {
	Body List[ProjectItem]
}

func projectList(ctx context.Context, tx *db.Tx, in *struct {
	Page
	State string `query:"state" enum:"active,archived,deleted" default:"active" doc:"deleted: only those that one may restore"`
}) (*projectPage, error) {
	after, err := in.after(uuid.Nil)
	if err != nil {
		return nil, err
	}
	rows, err := tx.ProjectsAfter(ctx, gen.ProjectsAfterParams{After: after, State: in.State, Most: in.Limit})
	if err != nil {
		return nil, err
	}
	var out projectPage
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, ProjectItem{r.ID, r.Key, r.Name, r.Visibility, r.DefaultRole, level(r.Permissions), slices.Contains(r.Permissions, string(access.TasksCreate)), inUTC(r.ArchivedAt), inUTC(r.DeletedAt)})
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.next(len(rows), rows[len(rows)-1].ID)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

type privateList struct {
	Body List[privateItem]
}

type privateItem struct {
	ID       uuid.UUID   `json:"id"`
	Key      string      `json:"key"`
	Name     string      `json:"name"`
	Managers []uuid.UUID `json:"managers"`
}

func privateProjects(ctx context.Context, tx *db.Tx, in *struct{ Page }) (*privateList, error) {
	after, err := in.after(uuid.Nil)
	if err != nil {
		return nil, err
	}
	rows, err := tx.PrivateProjectsAfter(ctx, gen.PrivateProjectsAfterParams{After: after, Most: in.Limit})
	if err != nil {
		return nil, err
	}
	var out privateList
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, privateItem{r.ID, r.Key, r.Name, r.Managers})
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.next(len(rows), rows[len(rows)-1].ID)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

type project struct {
	Body struct {
		ProjectItem
		Description string       `json:"description"`
		Permissions []string     `json:"permissions" doc:"Of the person who asks. In an archived project only reading, exporting, deleting and bringing it back work"`
		Statuses    []statusItem `json:"statuses" doc:"In their order"`
		Fields      []usedField  `json:"fields" doc:"The extra fields that it uses, in their order. Tasks show no values of archived ones"`
		Seq         int64        `json:"seq" doc:"Number of the newest event"`
	}
}

type statusItem struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Category string    `json:"category" enum:"backlog,todo,in_progress,done,cancelled"`
	Color    string    `json:"color" enum:"gray,blue,cyan,green,amber,red,pink,violet"`
	Position int32     `json:"position"`
}

type usedField struct {
	FieldItem
	Position int32 `json:"position"`
	Required bool  `json:"required" doc:"New tasks need a value, and nobody can empty it"`
}

func showProject(ctx context.Context, tx *db.Tx, id uuid.UUID) (*project, error) {
	p, err := tx.ShowProject(ctx, id)
	if err != nil {
		return nil, err
	}
	statuses, err := tx.StatusesOf(ctx, id)
	if err != nil {
		return nil, err
	}
	var out project
	b := &out.Body
	b.ProjectItem = ProjectItem{p.ID, p.Key, p.Name, p.Visibility, p.DefaultRole, level(p.Permissions), slices.Contains(p.Permissions, string(access.TasksCreate)), inUTC(p.ArchivedAt), inUTC(p.DeletedAt)}
	b.Description = p.Description
	unique := map[string]bool{}
	for _, permission := range p.Permissions { // a role of one's own and an open project can give the same
		unique[permission] = true
	}
	b.Permissions = slices.Sorted(maps.Keys(unique))
	for _, r := range statuses {
		b.Statuses = append(b.Statuses, statusItem{r.ID, r.Name, r.Category, r.Color, r.Position})
	}
	used, err := tx.FieldsOf(ctx, id)
	if err != nil {
		return nil, err
	}
	b.Fields = make([]usedField, len(used))
	for i, f := range used {
		item, err := fieldOf(gen.FieldsRow{ID: f.ID, Name: f.Name, Kind: f.Kind, Options: f.Options, ArchivedAt: f.ArchivedAt})
		if err != nil {
			return nil, err
		}
		b.Fields[i] = usedField{item, f.Position, f.Required}
	}
	b.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

func (s *Server) createProject(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Key         string `json:"key" doc:"2 to 10 capital letters and digits, beginning with a letter. It can never be changed"`
		Name        string `json:"name"`
		Visibility  string `json:"visibility,omitempty" enum:"workspace,private" default:"workspace"`
		DefaultRole string `json:"default_role,omitempty" enum:"contributor,commenter,viewer" default:"contributor"`
	}
}) (*project, error) {
	b := in.Body
	id, err := projects.Create(ctx, tx, s.actor(ctx), projects.New{Key: b.Key, Name: b.Name, Visibility: b.Visibility, DefaultRole: b.DefaultRole})
	if err != nil {
		return nil, err
	}
	return showProject(ctx, tx, id)
}

func (s *Server) changeProject(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name        sent[string] `json:"name,omitzero"`
		Description sent[string] `json:"description,omitzero"`
		Visibility  sent[string] `json:"visibility,omitzero" enum:"workspace,private" doc:"Whoever makes a project private stays its manager"`
		DefaultRole sent[string] `json:"default_role,omitzero" enum:"contributor,commenter,viewer"`
		Archived    sent[bool]   `json:"archived,omitzero" doc:"False, alone, is the only change that an archived project takes"`
	}
}) (*project, error) {
	b := in.Body
	if err := notEmpty(map[string]bool{"name": b.Name.null(), "description": b.Description.null(), "visibility": b.Visibility.null(),
		"default_role": b.DefaultRole.null(), "archived": b.Archived.null()}); err != nil {
		return nil, err
	}
	changed := projects.Update(ctx, tx, s.actor(ctx), in.ID, projects.Change{Name: b.Name.Value, Description: b.Description.Value,
		Visibility: b.Visibility.Value, DefaultRole: b.DefaultRole.Value, Archived: b.Archived.Value})
	if changed != nil && !errors.Is(changed, feed.ErrUnchanged) {
		return nil, changed
	}
	out, err := showProject(ctx, tx, in.ID)
	return out, cmp.Or(err, changed)
}

type projectPeopleList struct {
	Body List[projectPersonItem]
}

type projectPersonItem struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Avatar  *string   `json:"avatar" doc:"null: no picture. Another value whenever it changes, for ?v= in its address"`
	Role    string    `json:"role" enum:"manager,contributor,commenter,viewer" doc:"What this person may do here"`
	OwnRole *string   `json:"own_role" enum:"manager,contributor,commenter,viewer" doc:"Given to them in this project; null: they are here only because it is open"`
	// CustomRole counts instead of OwnRole.
	CustomRole *customRole `json:"custom_role" doc:"A role of the workspace's own that was given to them in this project. It counts instead of own_role"`
}

func (*projectPersonItem) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return orNull(s, "custom_role")
}

func projectPeople(ctx context.Context, tx *db.Tx, in *struct {
	ID uuid.UUID `path:"id"`
	Page
}) (*projectPeopleList, error) {
	after, err := in.after(uuid.Nil)
	if err != nil {
		return nil, err
	}
	p, err := tx.ShowProject(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.ProjectPeopleAfter(ctx, gen.ProjectPeopleAfterParams{Project: in.ID, After: after, Most: in.Limit})
	if err != nil {
		return nil, err
	}
	var out projectPeopleList
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, projectPersonItem{r.ID, r.Name, r.AvatarKey, roleIn(p, r), r.OwnRole, customOf(r.RoleID, r.RoleName)})
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.next(len(rows), rows[len(rows)-1].ID)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}
