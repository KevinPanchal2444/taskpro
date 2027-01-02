package feed

import (
	"time"

	"github.com/google/uuid"
)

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

// WorkspaceRestored is the work of an administrator of the installation.
type WorkspaceRestored struct{}

func (WorkspaceRestored) row() row {
	return row{Kind: "workspace.restored", Audience: "members", Audit: true}
}

type MemberJoined struct {
	Person uuid.UUID `json:"-"`
	Role   string    `json:"role"`
	How    string    `json:"how"` // created (the workspace), invitation or provider
}

func (e MemberJoined) row() row {
	return row{Kind: "member.joined", Audience: "members", Audit: true, PersonID: &e.Person, Data: e}
}

// OwnRole is a role that a workspace has made itself. The name is there because history outlives the role.
type OwnRole struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Given is the role of somebody: a fixed one, or one of the workspace's own, which stands on member or viewer.
type Given struct {
	Role string   `json:"role"`
	Own  *OwnRole `json:"custom_role,omitempty"`
}

func changed(was, becomes Given) map[string]any {
	changes := map[string]any{"role": [2]string{was.Role, becomes.Role}}
	if was.Own != nil || becomes.Own != nil {
		changes["custom_role"] = [2]*OwnRole{was.Own, becomes.Own}
	}
	return map[string]any{"changes": changes}
}

type MemberRoleChanged struct {
	Person   uuid.UUID
	Old, New Given
}

func (e MemberRoleChanged) row() row {
	return row{Kind: "member.role_changed", Audience: "members", Audit: true, PersonID: &e.Person, Data: changed(e.Old, e.New)}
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

// TaskDeleted names the parent, because whoever shows it counts its subtasks and can no longer ask for this one.
type TaskDeleted struct {
	Project, Task uuid.UUID
	Version       int32
	Parent        *uuid.UUID
}

func (e TaskDeleted) row() row {
	return row{Kind: "task.deleted", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, Version: &e.Version, Data: map[string]any{"parent_id": e.Parent}}
}

// TaskRestored holds the parent only if the task has lost it, because that is still in the bin.
type TaskRestored struct {
	Project, Task uuid.UUID
	Version       int32
	Parent        *uuid.UUID
}

func (e TaskRestored) row() row {
	r := row{Kind: "task.restored", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, Version: &e.Version}
	if e.Parent != nil {
		r.Data = map[string]any{"changes": map[string][2]*uuid.UUID{"parent_id": {e.Parent, nil}}}
	}
	return r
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

// TaskMovedOut is for those who see the project that a task has left. They may not know the other one, so it has only its id.
type TaskMovedOut struct {
	Project uuid.UUID  `json:"-"`
	Task    uuid.UUID  `json:"-"`
	To      uuid.UUID  `json:"to_project_id"`
	Parent  *uuid.UUID `json:"parent_id"` // the task that stays behind and has one subtask less
}

func (e TaskMovedOut) row() row {
	return row{Kind: "task.moved_out", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, Data: e}
}

// TaskMovedIn is the edit itself. Changes holds what is always another one in another project.
type TaskMovedIn struct {
	Project uuid.UUID         `json:"-"`
	Task    uuid.UUID         `json:"-"`
	Version int32             `json:"-"`
	OldKey  string            `json:"old_key"`
	NewKey  string            `json:"new_key"`
	Changes map[string][2]any `json:"changes"`
}

func (e TaskMovedIn) row() row {
	return row{Kind: "task.moved_in", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, Version: &e.Version, Data: e}
}

type ProjectCreated struct{ Project uuid.UUID }

func (e ProjectCreated) row() row {
	return row{Kind: "project.created", Audience: "workspace", Audit: true, ProjectID: &e.Project}
}

// ProjectUpdated holds what has changed, old and new. The description is only named.
type ProjectUpdated struct {
	Project     uuid.UUID  `json:"-"`
	Name        *[2]string `json:"name,omitempty"`
	Visibility  *[2]string `json:"visibility,omitempty"`
	DefaultRole *[2]string `json:"default_role,omitempty"`
	Description bool       `json:"-"`
}

func (e ProjectUpdated) row() row {
	data := map[string]any{"changes": e}
	if e.Description {
		data["description_changed"] = true
	}
	return row{Kind: "project.updated", Audience: "project", Audit: true, ProjectID: &e.Project, Data: data}
}

// ProjectAccessChanged goes to everybody, because those who have lost the project must hear of it too. What has changed
// stands in ProjectUpdated, for those who still see the project.
type ProjectAccessChanged struct{ Project uuid.UUID }

func (e ProjectAccessChanged) row() row {
	return row{Kind: "project.access_changed", Audience: "workspace", ProjectID: &e.Project}
}

type ProjectArchived struct{ Project uuid.UUID }

func (e ProjectArchived) row() row {
	return row{Kind: "project.archived", Audience: "project", Audit: true, ProjectID: &e.Project}
}

type ProjectUnarchived struct{ Project uuid.UUID }

func (e ProjectUnarchived) row() row {
	return row{Kind: "project.unarchived", Audience: "project", Audit: true, ProjectID: &e.Project}
}

type ProjectDeleted struct{ Project uuid.UUID }

func (e ProjectDeleted) row() row {
	return row{Kind: "project.deleted", Audience: "workspace", Audit: true, ProjectID: &e.Project}
}

type ProjectRestored struct{ Project uuid.UUID }

func (e ProjectRestored) row() row {
	return row{Kind: "project.restored", Audience: "workspace", Audit: true, ProjectID: &e.Project}
}

// ProjectJoined says that an administrator has let themselves into a private project.
type ProjectJoined struct{ Project, Person uuid.UUID }

func (e ProjectJoined) row() row {
	return row{Kind: "project.joined", Audience: "project", Audit: true, ProjectID: &e.Project, PersonID: &e.Person}
}

type ProjectMemberAdded struct {
	Project uuid.UUID `json:"-"`
	Person  uuid.UUID `json:"-"`
	Given
}

func (e ProjectMemberAdded) row() row {
	return row{Kind: "project.member_added", Audience: "project", Audit: true, ProjectID: &e.Project, PersonID: &e.Person, Data: e, Tells: true}
}

type ProjectMemberChanged struct {
	Project, Person uuid.UUID
	Old, New        Given
}

func (e ProjectMemberChanged) row() row {
	return row{Kind: "project.member_changed", Audience: "project", Audit: true, ProjectID: &e.Project, PersonID: &e.Person, Data: changed(e.Old, e.New)}
}

type ProjectMemberRemoved struct {
	Project uuid.UUID `json:"-"`
	Person  uuid.UUID `json:"-"`
	Left    bool      `json:"left"` // by themselves
}

func (e ProjectMemberRemoved) row() row {
	return row{Kind: "project.member_removed", Audience: "project", Audit: true, ProjectID: &e.Project, PersonID: &e.Person, Data: e}
}

type StatusCreated struct {
	Project  uuid.UUID `json:"-"`
	Status   uuid.UUID `json:"-"`
	Name     string    `json:"name"`
	Category string    `json:"category"`
	Color    string    `json:"color"`
	Position int32     `json:"position"`
}

func (e StatusCreated) row() row {
	return row{Kind: "status.created", Audience: "project", ProjectID: &e.Project, SubjectID: &e.Status, Data: e}
}

// StatusUpdated holds what has changed, old and new. After another category, tasks count as done that did not before, or
// the other way round.
type StatusUpdated struct {
	Project  uuid.UUID  `json:"-"`
	Status   uuid.UUID  `json:"-"`
	Name     *[2]string `json:"name,omitempty"`
	Category *[2]string `json:"category,omitempty"`
	Color    *[2]string `json:"color,omitempty"`
	Position *[2]int32  `json:"position,omitempty"`
}

func (e StatusUpdated) row() row {
	return row{Kind: "status.updated", Audience: "project", ProjectID: &e.Project, SubjectID: &e.Status, Data: map[string]any{"changes": e}}
}

type StatusDeleted struct {
	Project uuid.UUID  `json:"-"`
	Status  uuid.UUID  `json:"-"`
	MovedTo *uuid.UUID `json:"moved_to"` // nil: it had no tasks
}

func (e StatusDeleted) row() row {
	return row{Kind: "status.deleted", Audience: "project", ProjectID: &e.Project, SubjectID: &e.Status, Data: e}
}

// Day is a date without a time, written 2027-03-01.
type Day string

// DayOf gives back nil for nil.
func DayOf(t *time.Time) *Day {
	if t == nil {
		return nil
	}
	day := Day(t.Format(time.DateOnly))
	return &day
}

// TaskFields are the short fields of a task, under their names in the API. A client that has them needs not ask again.
type TaskFields struct {
	Title    string     `json:"title"`
	Type     uuid.UUID  `json:"type_id"`
	Status   uuid.UUID  `json:"status_id"`
	Parent   *uuid.UUID `json:"parent_id"`
	Priority int16      `json:"priority"`
	Assignee *uuid.UUID `json:"assignee_id"`
	Start    *Day       `json:"start_date"`
	Due      *Day       `json:"due_date"`
}

// TaskCreated has version 1. Its description, if it has one, is not here.
type TaskCreated struct {
	Project uuid.UUID `json:"-"`
	Task    uuid.UUID `json:"-"`
	Number  int32     `json:"number"`
	Rank    string    `json:"rank"`
	TaskFields
	Labels []uuid.UUID    `json:"label_ids"`
	Custom map[string]any `json:"custom,omitempty"` // values of extra fields by the id of the field
	// Whom the description names. Only the job fan_out gets it, as in the other events with this field.
	Mentioned []uuid.UUID `json:"-"`
}

func (e TaskCreated) row() row {
	version := int32(1)
	return row{Kind: "task.created", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, Version: &version, Data: e,
		Tells: e.Assignee != nil || e.Mentioned != nil, Mentioned: e.Mentioned}
}

// TaskUpdated holds the changed fields, old and new, under the names of TaskFields, and rank and label_ids. The description is only named.
type TaskUpdated struct {
	Project, Task uuid.UUID
	Version       int32
	Changes       map[string][2]any
	Description   bool
	Mentioned     []uuid.UUID
}

func (e TaskUpdated) row() row {
	data := map[string]any{"changes": e.Changes}
	if e.Description {
		data["description_changed"] = true
	}
	_, given := e.Changes["assignee_id"]
	_, moved := e.Changes["status_id"]
	return row{Kind: "task.updated", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, Version: &e.Version, Data: data,
		Tells: given || moved || e.Mentioned != nil, Mentioned: e.Mentioned}
}

// ProjectReordered says that all tasks of a project have new ranks in the same order as before. Their versions stay.
type ProjectReordered struct{ Project uuid.UUID }

func (e ProjectReordered) row() row {
	return row{Kind: "project.reordered", Audience: "project", ProjectID: &e.Project}
}

// LabelCreated and the two after it carry no name, because guests get them too, who see only some labels.
type LabelCreated struct{ Label uuid.UUID }

func (e LabelCreated) row() row {
	return row{Kind: "label.created", Audience: "workspace", SubjectID: &e.Label}
}

type LabelUpdated struct{ Label uuid.UUID }

func (e LabelUpdated) row() row {
	return row{Kind: "label.updated", Audience: "workspace", SubjectID: &e.Label}
}

// LabelDeleted means that no task has this label any more. The versions of the tasks stay.
type LabelDeleted struct{ Label uuid.UUID }

func (e LabelDeleted) row() row {
	return row{Kind: "label.deleted", Audience: "workspace", SubjectID: &e.Label}
}

// TypeChanged means that a type of tasks was made or changed.
type TypeChanged struct{ Type uuid.UUID }

func (e TypeChanged) row() row {
	return row{Kind: "type.changed", Audience: "workspace", SubjectID: &e.Type}
}

// TaskLinked is written once for each end. The database shows it only to those who see the other task too.
type TaskLinked struct {
	Project  uuid.UUID `json:"-"`
	Task     uuid.UUID `json:"-"`
	Link     uuid.UUID `json:"-"`
	Kind     string    `json:"kind"` // as seen from this task
	Other    uuid.UUID `json:"other_task_id"`
	OtherKey string    `json:"other_key"`
}

func (e TaskLinked) row() row {
	return row{Kind: "task.linked", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, SubjectID: &e.Link, Data: e}
}

type TaskUnlinked TaskLinked

func (e TaskUnlinked) row() row {
	return row{Kind: "task.unlinked", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, SubjectID: &e.Link, Data: e}
}

// FieldChanged means that an extra field was defined or changed, or that a project uses it otherwise than before. It says
// no more, because guests get it too, who see only the fields of their projects.
type FieldChanged struct{ Field uuid.UUID }

func (e FieldChanged) row() row {
	return row{Kind: "field.changed", Audience: "workspace", SubjectID: &e.Field}
}

// CommentCreated and the two after it carry no text. Clients ask for it, if somebody looks at the task.
type CommentCreated struct {
	Project, Task, Comment uuid.UUID
	Mentioned              []uuid.UUID
}

func (e CommentCreated) row() row {
	return row{Kind: "comment.created", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, SubjectID: &e.Comment, Tells: true, Mentioned: e.Mentioned}
}

type CommentUpdated struct {
	Project, Task, Comment uuid.UUID
	Mentioned              []uuid.UUID
}

func (e CommentUpdated) row() row {
	return row{Kind: "comment.updated", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, SubjectID: &e.Comment, Tells: e.Mentioned != nil, Mentioned: e.Mentioned}
}

type CommentDeleted struct{ Project, Task, Comment uuid.UUID }

func (e CommentDeleted) row() row {
	return row{Kind: "comment.deleted", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, SubjectID: &e.Comment}
}

// FileAdded and FileRemoved carry no name, as with comments.
type FileAdded struct{ Project, Task, File uuid.UUID }

func (e FileAdded) row() row {
	return row{Kind: "file.added", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, SubjectID: &e.File}
}

type FileRemoved struct{ Project, Task, File uuid.UUID }

func (e FileRemoved) row() row {
	return row{Kind: "file.removed", Audience: "project", ProjectID: &e.Project, TaskID: &e.Task, SubjectID: &e.File}
}

// ViewChanged means that a saved view was made, changed or deleted. Only its owner hears of a private one.
type ViewChanged struct {
	View, Owner uuid.UUID
	Project     *uuid.UUID
	Shared      bool // now or before
}

func (e ViewChanged) row() row {
	switch {
	case !e.Shared:
		return row{Kind: "view.changed", Audience: "person", PersonID: &e.Owner, SubjectID: &e.View}
	case e.Project == nil:
		return row{Kind: "view.changed", Audience: "members", SubjectID: &e.View}
	}
	return row{Kind: "view.changed", Audience: "project", ProjectID: e.Project, SubjectID: &e.View}
}

// NotificationCreated tells the clients of one person that something new is in their inbox.
type NotificationCreated struct{ Person, Notification uuid.UUID }

func (e NotificationCreated) row() row {
	return row{Kind: "notification.created", Audience: "person", PersonID: &e.Person, SubjectID: &e.Notification}
}

// NotificationRead means that a person has read some of their notifications, or marked them as unread again.
type NotificationRead struct {
	Person uuid.UUID   `json:"-"`
	IDs    []uuid.UUID `json:"ids,omitempty"` // left out if they are many: everything may have changed
}

func (e NotificationRead) row() row {
	return row{Kind: "notification.read", Audience: "person", PersonID: &e.Person, Data: e}
}

type RoleCreated struct {
	Role        uuid.UUID `json:"-"`
	Scope       string    `json:"scope"` // workspace or project
	Name        string    `json:"name"`
	Permissions []string  `json:"permissions"`
}

func (e RoleCreated) row() row {
	return row{Kind: "role.created", Audience: "members", Audit: true, SubjectID: &e.Role, Data: e}
}

// RoleUpdated says what the role allows now and did not before, and the other way round. Name is the present one. Those who
// have the role get an AccessChanged as well.
type RoleUpdated struct {
	Role    uuid.UUID `json:"-"`
	Scope   string    `json:"scope"`
	Name    string    `json:"name"`
	OldName string    `json:"old_name,omitempty"` // only if it is another one
	Added   []string  `json:"added"`
	Removed []string  `json:"removed"`
}

func (e RoleUpdated) row() row {
	return row{Kind: "role.updated", Audience: "members", Audit: true, SubjectID: &e.Role, Data: e}
}

type RoleDeleted struct {
	Role    uuid.UUID `json:"-"`
	Scope   string    `json:"scope"`
	Name    string    `json:"name"`
	MovedTo *Given    `json:"moved_to"` // null: nobody had it
}

func (e RoleDeleted) row() row {
	return row{Kind: "role.deleted", Audience: "members", Audit: true, SubjectID: &e.Role, Data: e}
}

// ImportStarted stands in the audit log. A trial run is none, because it writes no task.
type ImportStarted struct {
	Import uuid.UUID `json:"-"`
	Source string    `json:"source"`
}

func (e ImportStarted) row() row {
	return row{Kind: "import.started", Audience: "admins", Audit: true, SubjectID: &e.Import, Data: e}
}

// ImportFinished is also for one that failed or was cancelled.
type ImportFinished struct {
	Import  uuid.UUID `json:"-"`
	State   string    `json:"state"`
	Created int       `json:"created"`
	Changed int       `json:"changed"`
	LeftOut int       `json:"left_out"`
}

func (e ImportFinished) row() row {
	return row{Kind: "import.finished", Audience: "admins", Audit: true, SubjectID: &e.Import, Data: e}
}

// ExportCreated stands in the audit log, because somebody takes much along at once.
type ExportCreated struct {
	Export  uuid.UUID  `json:"-"`
	Project *uuid.UUID `json:"-"`
	What    string     `json:"what"`
}

func (e ExportCreated) row() row {
	return row{Kind: "export.created", Audience: "admins", Audit: true, ProjectID: e.Project, SubjectID: &e.Export, Data: e}
}

// TasksImported stands for up to 200 tasks of a project that an import has written. One event for each would make every open
// page ask for each task.
type TasksImported struct {
	Project uuid.UUID `json:"-"`
	Tasks   int       `json:"tasks"`
}

func (e TasksImported) row() row {
	return row{Kind: "tasks.imported", Audience: "project", ProjectID: &e.Project, Data: e}
}

// TokenCreated says that somebody has made an API token, and what it may do. Its name is theirs alone.
type TokenCreated struct {
	Token     uuid.UUID `json:"-"`
	Scopes    []string  `json:"scopes"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (e TokenCreated) row() row {
	return row{Kind: "token.created", Audience: "admins", Audit: true, SubjectID: &e.Token, Data: e}
}

type TokenRevoked struct{ Token uuid.UUID }

func (e TokenRevoked) row() row {
	return row{Kind: "token.revoked", Audience: "admins", Audit: true, SubjectID: &e.Token}
}

// AboutWebhook is what the audit log says about a webhook. Its whole address can hold a secret.
type AboutWebhook struct {
	Webhook uuid.UUID  `json:"-"`
	Project *uuid.UUID `json:"-"` // nil: for the whole workspace
	Host    string     `json:"host"`
	Kinds   []string   `json:"event_kinds"`
}

func (e AboutWebhook) as(kind string) row {
	return row{Kind: kind, Audience: "admins", Audit: true, ProjectID: e.Project, SubjectID: &e.Webhook, Data: e}
}

type WebhookCreated struct{ AboutWebhook }

func (e WebhookCreated) row() row { return e.as("webhook.created") }

type WebhookUpdated struct{ AboutWebhook }

func (e WebhookUpdated) row() row { return e.as("webhook.updated") }

type WebhookDeleted struct{ AboutWebhook }

func (e WebhookDeleted) row() row { return e.as("webhook.deleted") }

// WebhookTested is the only event of this kind that is sent to a webhook: to the one that it names.
type WebhookTested struct{ AboutWebhook }

func (e WebhookTested) row() row { return e.as("webhook.tested") }

// ForWebhooks are the kinds that somebody can choose for a webhook: what happens in a project, and who comes and goes. The
// last ones only if it is for the whole workspace.
var ForWebhooks = []string{
	"task.created", "task.updated", "task.deleted", "task.restored", "task.purged", "task.moved_out", "task.moved_in", "task.linked", "task.unlinked", "tasks.imported",
	"comment.created", "comment.updated", "comment.deleted", "file.added", "file.removed", "status.created", "status.updated", "status.deleted",
	"project.updated", "project.archived", "project.unarchived", "project.joined", "project.member_added", "project.member_changed", "project.member_removed",
	"member.joined", "member.role_changed", "member.removed",
}
