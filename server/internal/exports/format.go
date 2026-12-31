package exports

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// The names of the parts. In them, each line of a .jsonl is one JSON object.
const (
	Format  = "taskpro-export"
	Version = 1

	AboutPart    = "workspace.json" // the last one, because it says how much the others hold
	TasksPart    = "tasks.jsonl"
	CommentsPart = "comments.jsonl" // by task, and those of a task in their order
	TablePart    = "tasks.csv"
	FilesFolder  = "files/" // then the id of the file, and its name below that
)

// About is the content of AboutPart.
type About struct {
	Format       string      `json:"format"`
	Version      int         `json:"version"`
	What         string      `json:"what"` // project or workspace
	Workspace    string      `json:"workspace"`
	ExportedAt   time.Time   `json:"exported_at"`
	People       []Person    `json:"people"`
	Types        []Named     `json:"task_types"`
	Labels       []Named     `json:"labels"`
	Fields       []Field     `json:"fields"`
	Projects     []Project   `json:"projects"`
	Tasks        int         `json:"tasks"`
	Comments     int         `json:"comments"`
	Files        int         `json:"files"`
	MissingFiles []uuid.UUID `json:"missing_files,omitempty"` // the server has lost their content
}

type Person struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email,omitempty"`
}

type Named struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Color string    `json:"color"`
	Icon  string    `json:"icon,omitempty"`
}

// Field is an extra field. Its options are those that a value names by their id.
type Field struct {
	ID       uuid.UUID       `json:"id"`
	Name     string          `json:"name"`
	Kind     string          `json:"kind"`
	Options  json.RawMessage `json:"options"`
	Archived bool            `json:"archived,omitempty"`
}

type Project struct {
	Key         string      `json:"key"`
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Visibility  string      `json:"visibility"`
	DefaultRole string      `json:"default_role"`
	Archived    bool        `json:"archived,omitempty"`
	Statuses    []Status    `json:"statuses"`
	Fields      []uuid.UUID `json:"fields"`
	Tasks       int         `json:"tasks"`
}

type Status struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Category string    `json:"category"`
	Color    string    `json:"color"`
}

// Task is a line of TasksPart. Statuses, types, labels, fields and people are named by their id in About.
type Task struct {
	ID             uuid.UUID       `json:"id"`
	Project        string          `json:"project"`
	Number         int32           `json:"number"`
	Rank           string          `json:"rank"` // tasks of a project in the order of these texts are in the order that people gave them
	OldKeys        []string        `json:"old_keys,omitempty"`
	Title          string          `json:"title"`
	Description    string          `json:"description,omitempty"`
	Type           uuid.UUID       `json:"type"`
	Status         uuid.UUID       `json:"status"`
	Priority       int16           `json:"priority"`
	Parent         *uuid.UUID      `json:"parent,omitempty"`
	Assignee       *uuid.UUID      `json:"assignee,omitempty"`
	Author         uuid.UUID       `json:"author"`
	ExternalAuthor string          `json:"external_author,omitempty"` // who wrote it, if it was imported and they have no account
	Start          string          `json:"start,omitempty"`
	Due            string          `json:"due,omitempty"`
	Created        time.Time       `json:"created"`
	Updated        time.Time       `json:"updated"`
	Completed      *time.Time      `json:"completed,omitempty"`
	Labels         []uuid.UUID     `json:"labels,omitempty"`
	Custom         json.RawMessage `json:"custom,omitempty"` // by the id of the field
	Links          []Link          `json:"links,omitempty"`
	Files          []File          `json:"files,omitempty"`
}

// Link stands with the task where it begins. Kind is blocks, relates or duplicates.
type Link struct {
	Kind string    `json:"kind"`
	To   uuid.UUID `json:"to"`
	Key  string    `json:"key"`
}

type File struct {
	ID      uuid.UUID  `json:"id"`
	Comment *uuid.UUID `json:"comment,omitempty"`
	Name    string     `json:"name"`
	Type    string     `json:"content_type"`
	Bytes   int64      `json:"bytes"`
	SHA256  string     `json:"sha256"`
	Author  uuid.UUID  `json:"author"`
	Created time.Time  `json:"created"`
}

// Comment is a line of CommentsPart.
type Comment struct {
	ID             uuid.UUID  `json:"id"`
	Task           uuid.UUID  `json:"task"`
	Author         uuid.UUID  `json:"author"`
	ExternalAuthor string     `json:"external_author,omitempty"`
	Body           string     `json:"body"`
	Created        time.Time  `json:"created"`
	Edited         *time.Time `json:"edited,omitempty"`
}

// Entry is a line of the audit log.
type Entry struct {
	Number  int64           `json:"number"`
	At      time.Time       `json:"at"`
	Kind    string          `json:"kind"`
	Person  *uuid.UUID      `json:"person,omitempty"` // who did it
	Name    string          `json:"name,omitempty"`
	Via     string          `json:"via"`
	Project *uuid.UUID      `json:"project,omitempty"`
	Task    *uuid.UUID      `json:"task,omitempty"`
	About   *uuid.UUID      `json:"about,omitempty"` // the person whom it concerns
	Subject *uuid.UUID      `json:"subject,omitempty"`
	Data    json.RawMessage `json:"data"`
}
