// Package access knows the permissions, what each role may do, and what each endpoint needs.
package access

import (
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
)

// What db.Tx.May answers besides yes. The package http turns them into 404 and 403.
var (
	ErrHidden    = errors.New("this does not exist, or the person may not know about it")
	ErrForbidden = errors.New("the person sees this, but may not do it")
)

// Permission is one name from permissions.json. A test compares the two lists.
type Permission string

const (
	WorkspaceRead      Permission = "workspace.read"
	MembersRead        Permission = "members.read"
	ViewsOwn           Permission = "views.own"
	LabelsCreate       Permission = "labels.create"
	ProjectsCreate     Permission = "projects.create"
	LabelsManage       Permission = "labels.manage"
	TypesManage        Permission = "types.manage"
	FieldsManage       Permission = "fields.manage"
	InvitationsManage  Permission = "invitations.manage"
	MembersManage      Permission = "members.manage"
	RolesManage        Permission = "roles.manage"
	ProjectsManageOpen Permission = "projects.manage_open"
	ProjectsJoin       Permission = "projects.join"
	ImportsRun         Permission = "imports.run"
	WorkspaceExport    Permission = "workspace.export"
	WebhooksManage     Permission = "webhooks.manage"
	AuditRead          Permission = "audit.read"
	WorkspaceManage    Permission = "workspace.manage"
	OwnersManage       Permission = "owners.manage"
	WorkspaceDelete    Permission = "workspace.delete"

	ProjectRead      Permission = "project.read"
	CommentsWrite    Permission = "comments.write"
	FilesWrite       Permission = "files.write"
	TasksCreate      Permission = "tasks.create"
	TasksEdit        Permission = "tasks.edit"
	TasksDelete      Permission = "tasks.delete"
	CommentsModerate Permission = "comments.moderate"
	TasksPurge       Permission = "tasks.purge"
	ProjectExport    Permission = "project.export"
	ProjectMembers   Permission = "project.members"
	ProjectManage    Permission = "project.manage"
	ProjectDelete    Permission = "project.delete"

	Public   Permission = "public"
	Self     Permission = "self"
	Device   Permission = "device"
	Instance Permission = "instance"
)

// Scope says where a permission is held: "workspace", "project", or its own name for the four that no role contains.
func (p Permission) Scope() string {
	for _, known := range All().Permissions {
		if known.Name == p {
			return known.Scope
		}
	}
	return ""
}

//go:embed permissions.json
var source []byte

// Rules is the content of permissions.json.
type Rules struct {
	Permissions []struct {
		Name   Permission `json:"name"`
		Needs  Permission `json:"needs"` // in an own role; empty for most
		Scope  string     `json:"scope"`
		Allows string     `json:"allows"`
	} `json:"permissions"`
	// Endpoints maps method and pattern to what a request needs. With several, the handler decides which one counts.
	Endpoints map[string][]Permission `json:"endpoints"`
	// Tokens says which scope an API token needs for an endpoint: "read", "write" or "never". See ScopeOfToken.
	Tokens map[string][]string `json:"tokens"`
	// Workspace and Project list the permissions of the fixed roles.
	Workspace map[string][]string `json:"workspace"`
	// WorkspaceIfAllowed holds what a workspace can switch on for a role.
	WorkspaceIfAllowed map[string][]string `json:"workspace_if_allowed"`
	// InProjects says for both kinds of project (open to the workspace, private) what a role in the workspace is in it:
	// "manager", "default" (the project's default role) or "given" (only what somebody gave them there).
	InProjects map[string]map[string]string `json:"in_projects"`
	Project    map[string][]string          `json:"project"`
}

// All returns what permissions.json says. Nobody may change it.
var All = sync.OnceValue(func() Rules {
	var r Rules
	if err := json.Unmarshal(source, &r); err != nil {
		panic(err) // the file is part of the program
	}
	return r
})

// ForOwnRole brings what an own role of a scope allows into the order of permissions.json. wrong is one that no such role
// can have, missing one that it needs. The checks of the table roles say the same, and a test compares them.
func (r Rules) ForOwnRole(scope string, wanted []string) (sorted []string, wrong, missing string) {
	known := map[string]bool{}
	for _, p := range r.Permissions {
		name := string(p.Name)
		if p.Scope != scope || p.Name == OwnersManage || p.Name == WorkspaceDelete {
			continue
		}
		known[name] = true
		has := slices.Contains(wanted, name)
		switch {
		case !has && (p.Name == WorkspaceRead || p.Name == ProjectRead):
			missing = name
		case has && p.Needs != "" && !slices.Contains(wanted, string(p.Needs)):
			missing = string(p.Needs)
		}
		if has {
			sorted = append(sorted, name)
		}
	}
	for _, name := range wanted {
		if !known[name] {
			wrong = name
		}
	}
	return sorted, wrong, missing
}

// scopes of an API token. Each one allows everything that those before it allow.
var scopes = []string{"read", "write", "manage"}

// ScopeOfToken says what an API token needs for an endpoint. What changes something and is not in the list needs the most.
// It is empty for what no token can reach: everything outside a workspace, and what only an owner does.
func (r Rules) ScopeOfToken(endpoint string) string {
	method, path, _ := strings.Cut(endpoint, " ")
	if !strings.HasPrefix(path, "/api/v1/workspaces/{workspace_id}") || slices.Contains(r.Tokens["never"], endpoint) {
		return ""
	}
	for _, scope := range scopes {
		if slices.Contains(r.Tokens[scope], endpoint) {
			return scope
		}
	}
	if method == "GET" {
		return "read"
	}
	return "manage"
}

// TokenMay says whether a token with this scope is enough for an endpoint.
func (r Rules) TokenMay(scope, endpoint string) bool {
	needs := slices.Index(scopes, r.ScopeOfToken(endpoint))
	return needs >= 0 && slices.Index(scopes, scope) >= needs
}
