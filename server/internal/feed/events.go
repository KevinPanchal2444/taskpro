package feed

import "github.com/google/uuid"

// Kind is one kind of event, with the fields that it always has. There is no other way to write an event, so clients
// never meet one that they do not know. testdata/events.txt shows what each becomes.
type Kind interface{ row() row }

// WorkspaceUpdated holds the settings that have changed, each old and new.
type WorkspaceUpdated struct {
	Name                  *[2]string `json:"name,omitempty"`
	Slug                  *[2]string `json:"slug,omitempty"`
	MembersCreateProjects *[2]bool   `json:"members_create_projects,omitempty"`
	MembersCreateTokens   *[2]bool   `json:"members_create_tokens,omitempty"`
}

func (e WorkspaceUpdated) row() row {
	return row{Kind: "workspace.updated", Audience: "workspace", Audit: true, Data: map[string]any{"changes": e}}
}

type WorkspaceDeleted struct{}

func (WorkspaceDeleted) row() row {
	return row{Kind: "workspace.deleted", Audience: "members", Audit: true}
}

type MemberJoined struct {
	Person uuid.UUID `json:"-"`
	Role   string    `json:"role"`
	How    string    `json:"how"` // created (the workspace), invitation or provider
}

func (e MemberJoined) row() row {
	return row{Kind: "member.joined", Audience: "members", Audit: true, PersonID: &e.Person, Data: e}
}

type MemberRoleChanged struct {
	Person   uuid.UUID
	Old, New string
}

func (e MemberRoleChanged) row() row {
	return row{Kind: "member.role_changed", Audience: "members", Audit: true, PersonID: &e.Person,
		Data: map[string]any{"changes": map[string][2]string{"role": {e.Old, e.New}}}}
}

type MemberRemoved struct {
	Person uuid.UUID `json:"-"`
	Left   bool      `json:"left"` // by themselves
}

func (e MemberRemoved) row() row {
	return row{Kind: "member.removed", Audience: "members", Audit: true, PersonID: &e.Person, Data: e}
}

// AccessChanged tells the clients of one person to load everything again.
type AccessChanged struct{ Person uuid.UUID }

func (e AccessChanged) row() row {
	return row{Kind: "access.changed", Audience: "person", PersonID: &e.Person}
}

type InvitationCreated struct {
	Invitation uuid.UUID  `json:"-"`
	Project    *uuid.UUID `json:"-"` // nil: into the workspace only
	Role       string     `json:"role"`
}

func (e InvitationCreated) row() row {
	return row{Kind: "invitation.created", Audience: "admins", Audit: true, SubjectID: &e.Invitation, ProjectID: e.Project, Data: e}
}

type InvitationCancelled struct{ Invitation uuid.UUID }

func (e InvitationCancelled) row() row {
	return row{Kind: "invitation.cancelled", Audience: "admins", Audit: true, SubjectID: &e.Invitation}
}

// TaskPurged is all that stays of a task that is deleted for good.
type TaskPurged struct {
	Project uuid.UUID `json:"-"`
	Task    uuid.UUID `json:"-"`
	Key     string    `json:"key"`
}

func (e TaskPurged) row() row {
	return row{Kind: "task.purged", Audience: "project", Audit: true, ProjectID: &e.Project, TaskID: &e.Task, Data: e}
}
