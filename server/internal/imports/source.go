// Package imports brings tasks from elsewhere: from a table, from Jira, and from an export of this product. Each of them is
// a source, and the rest is the same for all: what becomes what, a trial run, and a run that can be stopped at any moment
// and repeated later.
package imports

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// source gives the tasks of an import. Whoever asks twice gets the same, unless the source itself has changed.
type source interface {
	// settings are those of the import with everything that was found out or suggested.
	settings() (Options, Mapping)
	// fields are complete after outline.
	fields() []Field
	// outline names all tasks, without asking for each of them.
	outline(ctx context.Context) ([]Outline, error)
	// items gives these tasks. Those that are gone meanwhile are missing.
	items(ctx context.Context, ids []string) ([]Item, error)
}

// Failure ends an import: trying again at once would not help. The page has a sentence for each.
type Failure string

func (f Failure) Error() string { return "the import cannot go on: " + string(f) }

// Outline is what the order of the work needs. Parents come before what is below them.
type Outline struct {
	ID         string // in the source
	Project    string // in the source
	Number     int32  // the task keeps it in a project that the import makes; 0 for none
	Line       int
	Parent     string
	LostParent string // named, but not in the source
	Stamp      string // another one means that the source has changed
	Fault      string // why a task has no ID. It is left out
	Name       string // for the list of problems, if there is no line
}

// Item is a task as the source has it.
type Item struct {
	Outline
	Key                         string // under which people know it there
	OldKeys                     []string
	Rank                        string // keeps the order that people gave, in a project that the import makes
	Title, Description          string
	Status, Type, Priority      string
	Assignee, Author            string // as in IntoPerson.From
	Start, Due                  *time.Time
	Created, Updated, Completed *time.Time
	IsDone                      bool
	Labels                      []string
	Custom                      map[string]any // by Field.Key: a text, a number, or a list of texts
	Comments                    []Comment
	Files                       []File
	Links                       []Link
	Problems                    []ImportProblem
}

func (i *Item) name() string {
	switch {
	case i.Key != "":
		return strings.TrimSpace(i.Key + " " + i.Title)
	case i.Title != "":
		return i.Title
	}
	return i.ID
}

// Field is an extra field of the source. With ID it is one that the workspace has.
type Field struct {
	Key, ID, Name, Kind string
	Options             []string
	Colours             map[string]string // of the options, by their name; without one it is made of the name
	Projects            []string          // From of those that use it; nil: all
}

type Comment struct {
	ID, Author, Body string
	Created, Edited  *time.Time
}

type File struct {
	ID, Name, Author, Comment string // Comment is the ID of one of the same task, or empty
	Bytes                     int64
	Created                   *time.Time
	open                      func(context.Context) (io.ReadCloser, error)
	as                        uuid.UUID // the id that it gets, if a text names it already
}

// Link goes from the task to another one of the source.
type Link struct {
	Kind, To string
	Name     string // what people call the other one
}

const mostLevels = 4

// arrange puts parents before what is below them. Where a parent cannot stay, the task gets one of its own level, and a
// link instead if the two are not in a circle.
func arrange(all []Outline) (sorted []Outline, linked map[string]string, problems map[string][]ImportProblem) {
	at := make(map[string]int, len(all))
	for i, o := range all {
		if _, twice := at[o.ID]; !twice {
			at[o.ID] = i
		}
	}
	sorted, linked, problems = slices.Clone(all), map[string]string{}, map[string][]ImportProblem{}
	levels := make([]int, len(all)) // 0: not looked at, -1: being looked at
	tell := func(o Outline, code, value string) {
		problems[o.ID] = append(problems[o.ID], ImportProblem{Line: o.Line, Field: "parent", Code: code, Value: short(value)})
	}
	var level func(i int) int
	level = func(i int) int {
		if levels[i] != 0 {
			return levels[i]
		}
		o := &sorted[i]
		levels[i] = -1
		if o.LostParent != "" {
			tell(*o, "no_parent", o.LostParent)
		}
		above, ok := at[o.Parent]
		if o.Parent == "" || !ok {
			if o.Parent != "" {
				tell(*o, "no_parent", o.Parent)
				o.Parent = ""
			}
			levels[i] = 1
			return 1
		}
		n := level(above) + 1
		switch {
		case n == 0: // the one above waits for this one
			tell(*o, "parent_loop", o.Parent)
			o.Parent, n = "", 1
		case sorted[above].Project != o.Project:
			linked[o.ID] = o.Parent
			o.Parent, n = "", 1
		case n > mostLevels:
			tell(*o, "too_deep", o.Parent)
			linked[o.ID] = o.Parent
			o.Parent, n = "", 1
		}
		levels[i] = n
		return n
	}
	byLevel := make([][]Outline, mostLevels+1)
	for i := range sorted {
		n := level(i)
		byLevel[n] = append(byLevel[n], sorted[i])
	}
	return slices.Concat(byLevel...), linked, problems
}
