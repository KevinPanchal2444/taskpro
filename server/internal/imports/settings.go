package imports

import (
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// Options says how the source is read.
type Options struct {
	Format
	Columns []string      `json:"columns,omitempty" maxItems:"200" doc:"What each column of a table is: id, title, description, status, type, priority, assignee, author, labels, parent, start, due, created, completed, new (an extra field that is made for it), field: with the id of an extra field, or empty for nothing"`
	Address string        `json:"address,omitempty" maxLength:"500" doc:"Of Jira, without anything behind it"`
	Chosen  []string      `json:"projects,omitempty" maxItems:"200" doc:"Keys of the projects of Jira or of an export that come over"`
	Fields  []SourceField `json:"fields,omitempty" maxItems:"500" doc:"Extra fields of Jira"`
}

// SourceField is an extra field of Jira, and what becomes of it.
type SourceField struct {
	ID   string `json:"id" maxLength:"100"`
	Name string `json:"name" maxLength:"500"`
	Kind string `json:"kind" enum:"text,number,date,select,multi_select,checkbox,person,url" doc:"The kind that is made for it"`
	As   string `json:"as" maxLength:"50" doc:"new, field: with the id of an extra field, or empty for nothing"`
}

// Mapping says what becomes what. The server fills in suggestions for everything that is missing.
type Mapping struct {
	Projects   []IntoProject  `json:"projects,omitempty" maxItems:"200"`
	Statuses   []IntoStatus   `json:"statuses,omitempty" maxItems:"5000"`
	People     []IntoPerson   `json:"people,omitempty" maxItems:"5000"`
	Priorities []IntoPriority `json:"priorities,omitempty" maxItems:"200"`
}

// IntoProject is a project that is there already, or with Key and Name one that the import makes. A table has one, whose From is empty.
type IntoProject struct {
	From string     `json:"from" maxLength:"100"`
	ID   *uuid.UUID `json:"id,omitempty" nullable:"true"`
	Key  string     `json:"key,omitempty" maxLength:"10"`
	Name string     `json:"name,omitempty" maxLength:"120"`
	Made bool       `json:"made,omitempty" doc:"This import has made the project"`
}

type IntoStatus struct {
	Project  string     `json:"project" maxLength:"100" doc:"The from of its project"`
	From     string     `json:"from" maxLength:"500"`
	To       *uuid.UUID `json:"to,omitempty" nullable:"true" doc:"In a project that is there already"`
	Category string     `json:"category,omitempty" enum:"backlog,todo,in_progress,done,cancelled" doc:"In a new project, which gets a status with the name in from"`
}

type IntoPerson struct {
	From string     `json:"from" maxLength:"500" doc:"How the source calls them"`
	Name string     `json:"name,omitempty" maxLength:"500"`
	User *uuid.UUID `json:"user_id" nullable:"true" doc:"null: somebody without an account"`
}

type IntoPriority struct {
	From string `json:"from" maxLength:"500"`
	To   int16  `json:"to" minimum:"0" maximum:"4"`
}

// Found is what the source contains.
type Found struct {
	Columns     []string       `json:"columns,omitempty" doc:"Names in the first line of a table"`
	Rows        [][]string     `json:"rows,omitempty" doc:"The first ten, each cell with 200 characters at most"`
	Tasks       int            `json:"tasks"`
	DatesUnsure bool           `json:"dates_unsure,omitempty" doc:"Every date can be read as day and month or the other way round"`
	Projects    []FoundProject `json:"projects,omitempty" doc:"All that the token can read in Jira, or that an export holds"`
	NotTaken    []NotTaken     `json:"not_taken,omitempty" doc:"What of the source has no place here"`
}

type FoundProject struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Tasks   int    `json:"tasks"`
	Private bool   `json:"private,omitempty" doc:"In an export: only its members could see it. A new project becomes private too"`
}

type NotTaken struct {
	What  string `json:"what" doc:"sprints, worklogs, permissions, workflows, boards, history, or field"`
	Name  string `json:"name,omitempty"`
	Count int    `json:"count,omitempty"`
}

// Result is what a run has done, or what it would do.
type Result struct {
	Created   int `json:"created"`
	Changed   int `json:"changed"`
	Unchanged int `json:"unchanged"`
	LeftOut   int `json:"left_out"`
	Comments  int `json:"comments"`
	Files     int `json:"files"`
	Links     int `json:"links"`
}

// here is what the workspace has already, as far as the person may see it.
type here struct {
	people []gen.PeopleForImportRow
	fields []gen.FieldsRow
	types  []gen.TaskTypesRow
	labels []gen.LabelsRow
}

func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

// person finds somebody by the mail address, or by the name if only one is called so.
func (h here) person(names ...string) *uuid.UUID {
	for _, name := range names {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		for _, p := range h.people {
			if p.Email != "" && same(p.Email, name) {
				return new(p.ID)
			}
		}
		var found []uuid.UUID
		for _, p := range h.people {
			if same(p.Name, name) {
				found = append(found, p.ID)
			}
		}
		if len(found) == 1 {
			return &found[0]
		}
	}
	return nil
}

// words that programs and people use, in some languages. Whatever is missing here can be chosen on the page.
var (
	categoryWords = []struct{ category, words string }{
		{"cancelled", "cancel won't wont abgebrochen verworfen abandon annul cancelad rejected abgelehnt duplicate"},
		{"done", "done complete closed finish resolved shipped released erledigt fertig abgeschlossen geschlossen gelöst terminé fini fait clos résolu hecho terminad completad cerrad fatto finito chiuso feito concluíd klaar gereed voltooid gotowe zrobione zakończ hotovo"},
		{"backlog", "backlog idea ideen idée someday later später icebox"},
		{"in_progress", "progress doing review test working started active arbeit laufend prüfung cours révision curso proceso revisión corso andamento bezig uitvoering toku trakcie průběhu"},
	}
	priorityWords = []struct {
		to    int16
		words string
	}{
		{4, "urgent highest critical blocker dringend kritisch höchste sofort critique bloquant crítica urgente p0"},
		{3, "high major hoch wichtig haute élevée alta importante hoog wysoki vysoká p1"},
		{2, "medium normal moderate mittel moyenne media média middel średni střední p2"},
		{1, "low lowest minor trivial niedrig gering basse faible baja bassa baixa laag niski nízká p3 p4"},
	}
)

func hasWord(text, words string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(strings.Fields(words), func(word string) bool { return strings.Contains(text, word) })
}

func categoryOf(name string) string {
	for _, c := range categoryWords {
		if hasWord(name, c.words) {
			return c.category
		}
	}
	return "todo"
}

func priorityOf(name string) int16 {
	for _, p := range priorityWords {
		if hasWord(name, p.words) {
			return p.to
		}
	}
	return 0
}

// intoStatus keeps what somebody has chosen, as long as it still fits the project.
func (m *Mapping) intoStatus(project IntoProject, names []string, there []gen.StatusesOfRow) {
	for _, name := range names {
		i := slices.IndexFunc(m.Statuses, func(s IntoStatus) bool { return s.Project == project.From && s.From == name })
		if i < 0 {
			m.Statuses = append(m.Statuses, IntoStatus{Project: project.From, From: name, Category: categoryOf(name)})
			i = len(m.Statuses) - 1
		}
		s := &m.Statuses[i]
		if s.Category == "" {
			s.Category = categoryOf(name)
		}
		if project.ID == nil {
			s.To = nil
			continue
		}
		if s.To != nil && slices.ContainsFunc(there, func(t gen.StatusesOfRow) bool { return t.ID == *s.To }) {
			continue
		}
		s.To = nil
		for _, fits := range []func(gen.StatusesOfRow) bool{
			func(t gen.StatusesOfRow) bool { return same(t.Name, name) },
			func(t gen.StatusesOfRow) bool { return t.Category == s.Category },
			func(gen.StatusesOfRow) bool { return true },
		} {
			if at := slices.IndexFunc(there, fits); at >= 0 {
				s.To = new(there[at].ID)
				break
			}
		}
	}
	m.Statuses = slices.DeleteFunc(m.Statuses, func(s IntoStatus) bool { return s.Project == project.From && !slices.Contains(names, s.From) })
}

type foundPerson struct{ from, name, email string }

func (m *Mapping) intoPeople(found []foundPerson, h here) {
	known := map[string]IntoPerson{}
	for _, p := range m.People {
		known[p.From] = p
	}
	m.People = nil
	for _, p := range found {
		into, ok := known[p.from]
		if !ok {
			into = IntoPerson{From: p.from, Name: p.name, User: h.person(p.email, p.from, p.name)}
		}
		if into.User != nil && !slices.ContainsFunc(h.people, func(there gen.PeopleForImportRow) bool { return there.ID == *into.User }) {
			into.User = nil
		}
		m.People = append(m.People, into)
	}
}

func (m *Mapping) intoPriorities(names []string) {
	known := map[string]int16{}
	for _, p := range m.Priorities {
		known[p.From] = p.To
	}
	m.Priorities = nil
	for _, name := range names {
		to, ok := known[name]
		if !ok {
			to = priorityOf(name)
		}
		m.Priorities = append(m.Priorities, IntoPriority{name, to})
	}
}
