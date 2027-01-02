package imports

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

const (
	longestTitle       = 500
	longestDescription = 100_000
	longestComment     = 50_000
)

var categories = []string{"backlog", "todo", "in_progress", "done", "cancelled"}

var categoryColours = map[string]string{"backlog": "gray", "todo": "gray", "in_progress": "blue", "done": "green", "cancelled": "red"}

func isFinished(category string) bool { return category == "done" || category == "cancelled" }

// prepare makes what the tasks need: projects with their statuses, and extra fields. A trial run only looks whether it could.
func (r *run) prepare(ctx context.Context, numbers map[string]int32) error {
	r.know(r.here)
	r.people, r.places = map[string]*uuid.UUID{}, map[string]*place{}
	for _, p := range r.mapping.People {
		r.people[p.From] = p.User
	}
	if !r.trial {
		made := false
		if err := r.DB.Change(ctx, r.who, func(tx *db.Tx) error {
			// Before the import, as everybody does who takes both.
			if err := tx.LockWorkspace(ctx); err != nil {
				return err
			}
			// Another run may have made the projects since this one has read what to do.
			if is, err := tx.LockImport(ctx, r.id); err != nil || is.State != "running" || is.Run != r.turn {
				return errors.Join(err, ErrOver)
			}
			now, err := tx.ShowImport(ctx, r.id)
			if err != nil {
				return err
			}
			var m Mapping
			if err := json.Unmarshal(now.Mapping, &m); err != nil {
				return err
			}
			for n, p := range m.Projects {
				if p.ID != nil && (n >= len(r.mapping.Projects) || r.mapping.Projects[n].ID == nil) {
					return errAgain
				}
			}
			for n := range r.mapping.Projects {
				p := &r.mapping.Projects[n]
				made = made || p.ID == nil
				if err := r.make(ctx, tx, p); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		if made {
			return errAgain
		}
	}
	if err := r.DB.Work(ctx, func(tx *db.Tx) error {
		if err := tx.ActAs(ctx, gen.ActAsParams{UserID: r.who.User, WorkspaceID: r.who.Workspace}); err != nil {
			return err
		}
		for _, p := range r.mapping.Projects {
			if p.ID == nil {
				if taken, err := tx.KeyTaken(ctx, p.Key); err != nil {
					return err
				} else if taken {
					return projects.ErrKeyTaken
				}
			} else if next := numbers[p.From]; p.Made && next > 0 && !r.trial {
				if err := tx.RaiseTaskNumber(ctx, gen.RaiseTaskNumberParams{Project: *p.ID, Next: next + 1}); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return r.DB.Read(ctx, r.who, func(tx *db.Tx) error {
		for _, p := range r.mapping.Projects {
			there, err := r.find(ctx, tx, p)
			if err != nil {
				return err
			}
			r.places[p.From] = there
		}
		return nil
	})
}

// make makes a project that is not there, and the fields that are missing in it. If this is interrupted, nothing of it stays.
func (r *run) make(ctx context.Context, tx *db.Tx, p *IntoProject) error {
	wasMade := p.ID == nil
	if wasMade {
		like := exports.Project{Visibility: "workspace", DefaultRole: "contributor"}
		if e, ok := r.source.(*exported); ok { // a private one stays private
			like = e.project(p.From)
			if _, known := access.All().Project[like.DefaultRole]; !known {
				like.DefaultRole = "viewer"
			}
			if like.Visibility != "workspace" {
				like.Visibility = "private"
			}
		}
		id, err := projects.Create(ctx, tx, r.actor(), projects.New{Key: p.Key, Name: p.Name, Visibility: like.Visibility, DefaultRole: like.DefaultRole})
		if err != nil {
			if isInvalid(err) {
				return Failure("project_missing")
			}
			return err
		}
		p.ID, p.Made = &id, true
		if like.Description != "" {
			if err := projects.Update(ctx, tx, r.actor(), id, projects.Change{Description: &like.Description}); err != nil && !isInvalid(err) {
				return err
			}
		}
		if err := r.makeStatuses(ctx, tx, *p); err != nil {
			return err
		}
	}
	if err := tx.May(ctx, access.TasksCreate, *p.ID); err != nil {
		return err
	}
	if err := r.useFields(ctx, tx, *p.ID, p.From); err != nil {
		return err
	}
	if !wasMade {
		return nil
	}
	text, err := json.Marshal(r.mapping)
	if err != nil {
		return err
	}
	return tx.SaveMapping(ctx, gen.SaveMappingParams{ID: r.id, Mapping: text})
}

// makeStatuses gives a new project the statuses of the source instead of the usual three.
func (r *run) makeStatuses(ctx context.Context, tx *db.Tx, p IntoProject) error {
	usual, err := tx.StatusesOf(ctx, *p.ID)
	if err != nil {
		return err
	}
	var own []*IntoStatus
	for n := range r.mapping.Statuses {
		if r.mapping.Statuses[n].Project == p.From {
			own = append(own, &r.mapping.Statuses[n])
		}
	}
	if len(own) == 0 {
		return nil
	}
	colours := map[string]string{}
	if e, ok := r.source.(*exported); ok { // they have an order and colours
		for _, s := range e.project(p.From).Statuses {
			colours[s.Name] = s.Color
		}
	} else {
		slices.SortStableFunc(own, func(a, b *IntoStatus) int {
			return slices.Index(categories, a.Category) - slices.Index(categories, b.Category)
		})
	}
	all := slices.Clone(usual)
	kept := map[uuid.UUID]bool{}
	for _, s := range own {
		name := cut(strings.Join(strings.Fields(s.From), " "), 40)
		at := slices.IndexFunc(all, func(t gen.StatusesOfRow) bool { return same(t.Name, name) && t.Category == s.Category })
		if at < 0 && len(all) >= projects.MostStatuses { // the nearest one that there is
			at = max(0, slices.IndexFunc(all, func(t gen.StatusesOfRow) bool { return t.Category == s.Category }))
		}
		if at < 0 {
			if twin := slices.IndexFunc(all, func(t gen.StatusesOfRow) bool { return same(t.Name, name) }); twin >= 0 {
				if err := projects.ChangeStatus(ctx, tx, r.actor(), all[twin].ID, projects.StatusChange{Category: &s.Category}); err != nil {
					return err
				}
				all[twin].Category, at = s.Category, twin
			}
		}
		if at < 0 {
			made, err := projects.AddStatus(ctx, tx, r.actor(), *p.ID, name, s.Category, cmp.Or(colours[s.From], categoryColours[s.Category]))
			if err != nil {
				return err
			}
			all = append(all, made)
			at = len(all) - 1
		}
		if colour := colours[s.From]; colour != "" && colour != all[at].Color {
			if err := projects.ChangeStatus(ctx, tx, r.actor(), all[at].ID, projects.StatusChange{Color: &colour}); err != nil {
				return err
			}
			all[at].Color = colour
		}
		s.To = new(all[at].ID)
		kept[all[at].ID] = true
	}
	var order []uuid.UUID
	for _, s := range all {
		if !kept[s.ID] {
			if err := projects.DeleteStatus(ctx, tx, r.actor(), s.ID, nil); err != nil {
				return err
			}
		}
	}
	for _, s := range own {
		if !slices.Contains(order, *s.To) {
			order = append(order, *s.To)
		}
	}
	if err := projects.OrderStatuses(ctx, tx, r.actor(), *p.ID, order); err != nil && !errors.Is(err, feed.ErrUnchanged) {
		return err
	}
	return nil
}

// field finds an extra field of the workspace for one of the source. The name decides, also if it is of another kind: there
// is never a second one with the same name, and the values that do not fit are told.
func (h here) field(f Field) (gen.FieldsRow, bool) {
	for _, is := range h.fields {
		if is.ArchivedAt == nil && (is.ID.String() == f.ID || f.ID == "" && same(is.Name, cut(f.Name, 60))) {
			return is, true
		}
	}
	return gen.FieldsRow{}, false
}

func options(f Field, there gen.FieldsRow) (all []workspaces.Option, changed bool, err error) {
	if there.Kind != "" && !workspaces.HasOptions(there.Kind) {
		return nil, false, nil
	}
	if len(there.Options) > 0 {
		if err := json.Unmarshal(there.Options, &all); err != nil {
			return nil, false, err
		}
	}
	current := 0
	for _, o := range all {
		if !o.Archived {
			current++
		}
	}
	for _, name := range f.Options {
		if current >= workspaces.MostOptions || len(all) >= mostChoices {
			break // tasks with one of the others tell it
		}
		name = cut(strings.Join(strings.Fields(name), " "), 60)
		if name != "" && !slices.ContainsFunc(all, func(o workspaces.Option) bool { return same(o.Name, name) }) {
			all, changed = append(all, workspaces.Option{Name: name, Color: cmp.Or(f.Colours[name], colourOf(name))}), true
			current++
		}
	}
	return all, changed, nil
}

func (r *run) useFields(ctx context.Context, tx *db.Tx, project uuid.UUID, from string) error {
	used, err := tx.FieldsOf(ctx, project)
	if err != nil {
		return err
	}
	for _, f := range r.fields {
		if f.Projects != nil && !slices.Contains(f.Projects, from) {
			continue
		}
		is, ok := r.here.field(f)
		choices, more, err := options(f, is)
		if err != nil {
			return err
		}
		switch {
		case !ok && f.ID != "":
			continue // archived meanwhile
		case !ok:
			if is, err = workspaces.AddField(ctx, tx, r.actor(), cut(f.Name, 60), f.Kind, choices); isInvalid(err) {
				continue // there are too many
			} else if err != nil {
				return err
			}
			r.here.fields = append(r.here.fields, is)
		case more:
			if err := workspaces.ChangeField(ctx, tx, r.actor(), is.ID, workspaces.FieldChange{Options: &choices}); err != nil && !isInvalid(err) {
				return err
			}
		}
		if slices.ContainsFunc(used, func(u gen.FieldsOfRow) bool { return u.ID == is.ID }) {
			continue
		}
		if err := projects.UseField(ctx, tx, r.actor(), project, is.ID, int32(len(used)+1), false); err != nil && !isInvalid(err) { // #nosec G115 -- far fewer
			return err
		}
		used = append(used, gen.FieldsOfRow{ID: is.ID})
	}
	return nil
}

// find reads a project as it is now, or invents one for a trial run.
func (r *run) find(ctx context.Context, tx *db.Tx, p IntoProject) (*place, error) {
	there := &place{key: p.Key, made: p.Made, statuses: map[string]uuid.UUID{}, finished: map[uuid.UUID]bool{}, sees: map[uuid.UUID]bool{}, fields: map[string]gen.FieldsOfRow{}}
	var statuses []gen.StatusesOfRow
	var used []gen.FieldsOfRow
	if p.ID == nil {
		if err := tx.May(ctx, access.ProjectsCreate, uuid.Nil); err != nil {
			return nil, err
		}
		if err := (projects.New{Key: p.Key, Name: p.Name}).Check(); err != nil {
			return nil, Failure("project_missing")
		}
		there.made = true
		e, isExport := r.source.(*exported)
		isPrivate := isExport && e.project(p.From).Visibility != "workspace"
		for _, person := range r.here.people {
			there.sees[person.ID] = person.IsFull && !isPrivate || person.ID == r.who.User
		}
		for n := range r.mapping.Statuses {
			if s := &r.mapping.Statuses[n]; s.Project == p.From {
				statuses = append(statuses, gen.StatusesOfRow{ID: uuid.New(), Name: s.From, Category: s.Category})
				there.statuses[s.From] = statuses[len(statuses)-1].ID
			}
		}
		if len(statuses) == 0 {
			statuses = []gen.StatusesOfRow{{ID: uuid.New(), Category: "todo"}, {ID: uuid.New(), Category: "done"}}
		}
	} else {
		there.id = *p.ID
		if err := tx.May(ctx, access.TasksCreate, there.id); errors.Is(err, access.ErrHidden) {
			return nil, Failure("project_gone")
		} else if err != nil {
			return nil, err
		}
		project, err := tx.ShowProject(ctx, there.id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && project.DeletedAt != nil {
			return nil, Failure("project_gone")
		} else if err != nil {
			return nil, err
		}
		there.key = project.Key
		if statuses, err = tx.StatusesOf(ctx, there.id); err != nil {
			return nil, err
		}
		if used, err = tx.FieldsOf(ctx, there.id); err != nil {
			return nil, err
		}
		people, err := tx.WhoSeesProject(ctx, there.id)
		if err != nil {
			return nil, err
		}
		for _, person := range people {
			there.sees[person] = true
		}
		for _, s := range r.mapping.Statuses {
			if s.Project == p.From && s.To != nil && slices.ContainsFunc(statuses, func(t gen.StatusesOfRow) bool { return t.ID == *s.To }) {
				there.statuses[s.From] = *s.To
			}
		}
	}
	there.first = statuses[0].ID
	for _, s := range statuses {
		if isFinished(s.Category) {
			there.finished[s.ID] = true
			if there.done == uuid.Nil && s.Category == "done" {
				there.done = s.ID
			}
		}
	}
	for _, f := range r.fields {
		is, ok := r.here.field(f)
		if at := slices.IndexFunc(used, func(u gen.FieldsOfRow) bool { return ok && u.ID == is.ID }); at >= 0 {
			there.fields[f.Key] = used[at]
		} else if r.trial && (ok || f.ID == "") && (f.Projects == nil || slices.Contains(f.Projects, p.From)) { // the run would add it
			choices, _, err := options(f, is)
			if err != nil {
				return nil, err
			}
			for n := range choices {
				if choices[n].ID == "" {
					choices[n].ID = "new" + strconv.Itoa(n)
				}
			}
			text, err := json.Marshal(choices)
			if err != nil {
				return nil, err
			}
			there.fields[f.Key] = gen.FieldsOfRow{ID: is.ID, Name: f.Name, Kind: f.Kind, Options: text}
			if ok {
				there.fields[f.Key] = gen.FieldsOfRow{ID: is.ID, Name: is.Name, Kind: is.Kind, Options: text}
			}
		}
	}
	return there, nil
}

// row is a task as it is written.
type row struct {
	ID             uuid.UUID       `json:"id"`
	Project        uuid.UUID       `json:"project_id"`
	Number         int32           `json:"number"`
	Type           uuid.UUID       `json:"type_id"`
	Status         uuid.UUID       `json:"status_id"`
	Parent         *uuid.UUID      `json:"parent_id"`
	Title          string          `json:"title"`
	Description    string          `json:"description"`
	Priority       int16           `json:"priority"`
	Assignee       *uuid.UUID      `json:"assignee_id"`
	Start          *string         `json:"start_date"`
	Due            *string         `json:"due_date"`
	Rank           string          `json:"rank"`
	Custom         json.RawMessage `json:"custom"`
	ExternalAuthor *string         `json:"external_author"`
	Author         *uuid.UUID      `json:"author"`
	Created        *time.Time      `json:"created_at"`
	Updated        *time.Time      `json:"updated_at"`
	Completed      *time.Time      `json:"completed_at"`
	labels         []uuid.UUID
	start, due     *time.Time
}

func date(at *time.Time) (*time.Time, *string) {
	if at == nil {
		return nil, nil
	}
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
	return &day, new(day.Format(time.DateOnly))
}

// known leaves out a time that no task can have: PostgreSQL refuses the year 0, and JSON the year 10000.
func (i *Item) known(field string, at *time.Time) *time.Time {
	if at != nil && (at.UTC().Year() < 1900 || at.UTC().Year() > 9000) {
		i.tell(field, "no_date", at.UTC().Format(time.DateOnly))
		return nil
	}
	return at
}

// clean leaves out the signs that PostgreSQL cannot store.
func clean(text string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(text, "�"), "\x00", "")
}

// fit makes a task out of an item. What does not fit is cut or left out, and the item tells it.
func (r *run) fit(i *Item, p *place) (t row) {
	t = row{Project: p.id, Type: r.types[""], Status: p.first, Custom: json.RawMessage("{}"), Created: i.known("created", i.Created), Updated: i.known("updated", i.Updated)}
	i.Title = strings.Join(strings.Fields(clean(i.Title)), " ")
	if t.Title = cut(i.Title, longestTitle); t.Title != i.Title {
		i.tell("title", "cut", i.Title)
	}
	if t.Description = strings.TrimSpace(clean(i.Description)); len([]rune(t.Description)) > longestDescription {
		t.Description = cut(t.Description, longestDescription)
		i.tell("description", "cut", "")
	}
	if id, ok := r.types[strings.ToLower(i.Type)]; ok {
		t.Type = id
	} else {
		i.tell("type", "unknown", i.Type)
	}
	if id, ok := p.statuses[i.Status]; ok {
		t.Status = id
	} else if i.Status != "" {
		i.tell("status", "unknown", i.Status)
	}
	if i.IsDone && !p.finished[t.Status] && p.done != uuid.Nil {
		t.Status = p.done
	}
	if p.finished[t.Status] {
		t.Completed = i.known("completed", i.Completed)
	}
	for _, into := range r.mapping.Priorities {
		if into.From == i.Priority {
			t.Priority = into.To
		}
	}
	if person := r.people[i.Assignee]; person != nil && p.sees[*person] {
		t.Assignee = person
	} else if person != nil {
		i.tell("assignee", "no_access", r.called(i.Assignee))
	} else if i.Assignee != "" {
		_, name := r.externally(i.Assignee)
		i.tell("assignee", "no_account", *name)
	}
	t.Author, t.ExternalAuthor = r.externally(i.Author)
	t.start, t.Start = date(i.known("start", i.Start))
	t.due, t.Due = date(i.known("due", i.Due))
	if t.start != nil && t.due != nil && t.due.Before(*t.start) {
		i.tell("start", "after_due", *t.Start)
		t.start, t.Start = nil, nil
	}
	for _, label := range i.Labels {
		if id, ok := r.labels[strings.ToLower(label)]; ok {
			t.labels = append(t.labels, id)
		} else {
			i.tell("labels", "too_many_labels", label)
		}
	}
	slices.SortFunc(t.labels, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	t.labels = slices.Compact(t.labels)

	custom := map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(i.Custom)) {
		f, ok := p.fields[key]
		if !ok {
			at := slices.IndexFunc(r.fields, func(f Field) bool { return f.Key == key })
			if at >= 0 {
				i.tell(r.fields[at].Name, "no_field", said(i.Custom[key]))
			}
			continue
		}
		if value, ok := r.value(f, i.Custom[key], p); !ok {
			code, value := "wrong_value", said(i.Custom[key])
			if f.Kind == "person" && r.someone(value) != nil {
				code = "no_access"
			}
			i.tell(f.Name, code, r.called(value))
		} else if value != nil {
			custom[f.ID.String()] = value
		}
	}
	if text, err := json.Marshal(custom); err == nil {
		t.Custom = text
	}
	return t
}

func said(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []string:
		return strings.Join(v, ", ")
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func (r *run) someone(from string) *uuid.UUID {
	if from = strings.TrimSpace(from); r.people[from] != nil {
		return r.people[from]
	}
	return r.here.person(from)
}

// value turns the text of a source into what a field of this kind holds.
func (r *run) value(f gen.FieldsOfRow, from any, p *place) (any, bool) {
	text := strings.TrimSpace(clean(said(from)))
	if text == "" {
		return nil, true
	}
	var sent any = text
	switch f.Kind {
	case "text":
		sent = strings.Join(strings.Fields(text), " ")
	case "number":
		n, ok := from.(float64)
		if !ok {
			n, ok = readNumber(text)
		}
		if !ok {
			return nil, false
		}
		sent = n
	case "date":
		at, ok := readDate(text, r.options.Dates)
		if !ok {
			return nil, false
		}
		sent = at.Format(time.DateOnly)
	case "checkbox":
		sent = !slices.Contains([]string{"false", "no", "0", "nein", "non", "falsch", "faux", "falso", "nee", "nie", "ne"}, strings.ToLower(text))
	case "person":
		person := r.someone(text)
		if person == nil || !p.sees[*person] {
			return nil, false
		}
		sent = person.String()
	case "select", "multi_select":
		var choices []workspaces.Option
		if err := json.Unmarshal(f.Options, &choices); err != nil {
			return nil, false
		}
		names, isList := from.([]string)
		if !isList {
			if names = []string{text}; f.Kind == "multi_select" {
				names = split(text)
			}
		}
		var chosen []any
		for _, name := range names {
			name = cut(strings.Join(strings.Fields(name), " "), 60)
			at := slices.IndexFunc(choices, func(o workspaces.Option) bool { return !o.Archived && (same(o.Name, name) || o.ID == name) })
			if at < 0 {
				return nil, false
			}
			chosen = append(chosen, choices[at].ID)
		}
		if sent = any(chosen); f.Kind == "select" {
			sent = chosen[0]
		}
	}
	return tasks.CheckValue(f, sent)
}

var oldKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]*-[0-9]{1,9}$`)

func (t row) differs(old gen.TasksForImportRow) bool {
	var was, is any
	if json.Unmarshal(old.Custom, &was) != nil || json.Unmarshal(t.Custom, &is) != nil || !reflect.DeepEqual(was, is) {
		return true
	}
	equal := func(a, b *uuid.UUID) bool { return a == b || a != nil && b != nil && *a == *b }
	sameDay := func(a, b *time.Time) bool { return a == b || a != nil && b != nil && a.Equal(*b) }
	return t.Type != old.TypeID || t.Status != old.StatusID || t.Title != old.Title || t.Description != old.Description || t.Priority != old.Priority ||
		!equal(t.Parent, old.ParentID) || !equal(t.Assignee, old.AssigneeID) || !sameDay(t.start, old.StartDate) || !sameDay(t.due, old.DueDate) || !slices.Equal(t.labels, old.Labels)
}

// write creates and changes these tasks with their comments, all or none, and answers which task each of them is.
func (r *run) write(ctx context.Context, items []Item, counts func(string) bool) (map[string]uuid.UUID, error) {
	written := map[string]uuid.UUID{}
	if len(items) == 0 {
		return written, nil
	}
	rows := make([]row, len(items))
	ids := make([]string, 0, 2*len(items))
	var places []*place
	for n := range items {
		p := r.places[items[n].Project]
		if p == nil {
			return nil, errors.New("a task of a project that was not chosen")
		}
		if !slices.Contains(places, p) {
			places = append(places, p)
		}
		if rows[n] = r.fit(&items[n], p); rows[n].Title == "" && !items[n].isLeftOut() {
			items[n].leaveOut("title", "no_title")
		}
		ids = append(ids, items[n].ID)
		if items[n].Parent != "" {
			ids = append(ids, items[n].Parent)
		}
	}
	slices.SortFunc(places, func(a, b *place) int { return bytes.Compare(a.id[:], b.id[:]) }) // whoever locks two takes them in this order
	result := r.result
	err := r.DB.Work(ctx, func(tx *db.Tx) error {
		if err := r.begin(ctx, tx); err != nil {
			return err
		}
		if !r.trial {
			for _, p := range places {
				for _, needed := range []access.Permission{access.TasksCreate, access.TasksEdit} {
					if err := tx.May(ctx, needed, p.id); err != nil {
						return err
					}
				}
				if err := tx.LockProject(ctx, p.id); err != nil {
					return err
				}
			}
		}
		known, err := r.items(ctx, tx, "task", ids)
		if err != nil {
			return err
		}
		var targets []uuid.UUID
		for _, k := range known {
			if k.TargetID != nil {
				targets = append(targets, *k.TargetID)
			}
		}
		slices.SortFunc(targets, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
		there := map[uuid.UUID]gen.TasksForImportRow{}
		found, err := tx.TasksForImport(ctx, targets)
		if err != nil {
			return err
		}
		for _, t := range found {
			there[t.ID] = t
		}
		var created []int
		var notes []note
		var labelTasks, labelIDs, watched, watchers, relabelled []uuid.UUID
		changes := map[uuid.UUID]int{} // by project, for the event
		fresh := map[string]uuid.UUID{}
		label := func(t row) {
			for _, l := range t.labels {
				labelTasks, labelIDs = append(labelTasks, t.ID), append(labelIDs, l)
			}
		}
		watch := func(t row, people ...*uuid.UUID) {
			for _, person := range people {
				if person != nil {
					watched, watchers = append(watched, t.ID), append(watchers, *person)
				}
			}
		}
		for n := range items {
			i, t := &items[n], &rows[n]
			count := func(what *int) {
				if counts(i.ID) {
					*what++
				}
			}
			if i.isLeftOut() {
				count(&result.LeftOut)
				continue
			}
			p := r.places[i.Project]
			if i.Parent != "" && !r.trial {
				id, isNew := fresh[i.Parent]
				if !isNew {
					if k := known[i.Parent]; k.TargetID != nil {
						if above, ok := there[*k.TargetID]; ok && above.ProjectID == p.id && above.DeletedAt == nil {
							id = above.ID
						}
					}
				}
				if id == uuid.Nil {
					i.tell("parent", "no_parent", i.Parent)
				} else {
					t.Parent = &id
				}
			}
			k := known[i.ID]
			if k.TargetID == nil {
				created = append(created, n)
				if t.ID, err = uuid.NewV7(); err != nil {
					return err
				}
				fresh[i.ID] = t.ID
				written[i.ID] = t.ID
				count(&result.Created)
				continue
			}
			old, ok := there[*k.TargetID]
			if !ok || old.DeletedAt != nil {
				i.leaveOut("", "deleted_here")
				count(&result.LeftOut)
				continue
			}
			if old.ProjectID != p.id { // somebody has moved it, and nothing may follow it there
				i.tell("", "moved_here", "")
				count(&result.Unchanged)
				continue
			}
			t.ID = old.ID
			written[i.ID] = old.ID
			if r.trial { // where it will be is not known
				t.Parent = old.ParentID
			}
			switch differs := t.differs(old); {
			case !differs && k.Stamp == nil && k.Version != nil && *k.Version == old.Version && !r.trial:
				count(&result.Created) // by a run that was stopped before it could finish the task
			case !differs:
				count(&result.Unchanged)
			case k.Version != nil && *k.Version != old.Version:
				i.tell("", "changed_here", "")
				count(&result.Unchanged)
			default:
				count(&result.Changed)
				if r.trial {
					continue
				}
				version, err := tx.ChangeImportedTask(ctx, gen.ChangeImportedTaskParams{ID: t.ID, Type: t.Type, Status: t.Status, Parent: t.Parent, Title: t.Title,
					Description: t.Description, Priority: t.Priority, Assignee: t.Assignee, StartDate: t.start, DueDate: t.due, Custom: t.Custom, CompletedAt: t.Completed})
				if err != nil {
					return err
				}
				relabelled = append(relabelled, t.ID)
				label(*t)
				watch(*t, t.Assignee)
				changes[p.id]++
				notes = append(notes, note{Kind: "task", Source: i.ID, Target: &t.ID, Version: &version})
			}
		}
		if r.trial {
			return nil
		}
		for _, p := range places {
			if err := r.number(ctx, tx, p, items, rows, created); err != nil {
				return err
			}
		}
		var add []row
		for _, n := range created {
			t := rows[n]
			add = append(add, t)
			label(t)
			watch(t, t.Assignee, t.Author)
			changes[t.Project]++
			notes = append(notes, note{Kind: "task", Source: items[n].ID, Target: &rows[n].ID, Version: new(int32(1))})
		}
		if len(add) > 0 {
			text, err := json.Marshal(add)
			if err != nil {
				return err
			}
			if err := tx.AddImportedTasks(ctx, text); err != nil {
				return err
			}
			if err := r.keepKeys(ctx, tx, items, rows, created); err != nil {
				return err
			}
		}
		if len(relabelled) > 0 {
			if err := tx.DropLabelsOfImported(ctx, relabelled); err != nil {
				return err
			}
		}
		if err := tx.LabelImported(ctx, gen.LabelImportedParams{Tasks: labelTasks, Labels: labelIDs}); err != nil {
			return err
		}
		if err := tx.WatchImported(ctx, gen.WatchImportedParams{Tasks: watched, People: watchers}); err != nil {
			return err
		}
		said, err := r.comment(ctx, tx, items, written, counts, &result)
		if err != nil {
			return err
		}
		notes = append(notes, said...)
		if err := r.noteAll(ctx, tx, notes); err != nil {
			return err
		}
		var events []feed.Kind
		for _, p := range places {
			if changes[p.id] > 0 || len(said) > 0 {
				events = append(events, feed.TasksImported{Project: p.id, Tasks: changes[p.id]})
			}
		}
		if len(events) == 0 {
			return nil
		}
		return feed.Add(ctx, tx, r.origin(), events...)
	})
	if err != nil {
		return nil, err
	}
	r.result = result
	return written, nil
}

// number gives the new tasks of a project their place and their number: the one of the source, if it is free.
func (r *run) number(ctx context.Context, tx *db.Tx, p *place, items []Item, rows []row, created []int) error {
	var here []int
	var wished []int32
	for _, n := range created {
		if rows[n].Project == p.id {
			here = append(here, n)
			wished = append(wished, items[n].Number)
		}
	}
	if len(here) == 0 {
		return nil
	}
	taken := map[int32]bool{0: true}
	if p.made {
		numbers, err := tx.NumbersTaken(ctx, gen.NumbersTakenParams{Project: p.id, Numbers: wished})
		if err != nil {
			return err
		}
		for _, n := range numbers {
			taken[n] = true
		}
	}
	var others []int
	highest := int32(0)
	for _, n := range here {
		if number := items[n].Number; p.made && number > 0 && !taken[number] {
			rows[n].Number, taken[number] = number, true
			highest = max(highest, number)
		} else {
			others = append(others, n)
		}
	}
	if highest > 0 {
		if err := tx.RaiseTaskNumber(ctx, gen.RaiseTaskNumberParams{Project: p.id, Next: highest + 1}); err != nil {
			return err
		}
	}
	if len(others) > 0 {
		first, err := tx.TakeTaskNumbers(ctx, gen.TakeTaskNumbersParams{Project: p.id, HowMany: int32(len(others))}) // #nosec G115 -- at most batchSize
		if err != nil {
			return err
		}
		for at, n := range others {
			rows[n].Number = first + int32(at) // #nosec G115 -- as above
		}
	}
	last, err := tx.LastRank(ctx, gen.LastRankParams{Project: p.id})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	for _, n := range here {
		if p.made && tasks.IsRank(items[n].Rank) {
			rows[n].Rank = items[n].Rank
			last = max(last, items[n].Rank)
			continue
		}
		last = tasks.After(last)
		rows[n].Rank = last
	}
	return nil
}

// keepKeys lets a task be found under the key that it had in the source, unless the key belongs to a project that was here
// before. Its task may be moved one day, and must be found under it then.
func (r *run) keepKeys(ctx context.Context, tx *db.Tx, items []Item, rows []row, created []int) error {
	named := map[string]bool{}
	keysOf := func(n int) (keys []string) {
		for _, key := range append([]string{items[n].Key}, items[n].OldKeys...) {
			if key = strings.ToUpper(key); oldKey.MatchString(key) {
				keys = append(keys, key)
			}
		}
		return keys
	}
	for _, n := range created {
		for _, key := range keysOf(n) {
			named[projectOf(key)] = true
		}
	}
	here, err := tx.KeysThere(ctx, slices.Sorted(maps.Keys(named)))
	if err != nil {
		return err
	}
	foreign := map[string]bool{}
	for _, key := range here {
		p := r.places[key]
		foreign[key] = p == nil || !p.made || p.key != key
	}
	seen := map[string]bool{}
	for _, p := range r.places {
		var keys []string
		var ids []uuid.UUID
		for _, n := range created {
			if rows[n].Project != p.id {
				continue
			}
			for _, key := range keysOf(n) {
				if key != p.key+"-"+strconv.Itoa(int(rows[n].Number)) && !foreign[projectOf(key)] && !seen[key] {
					keys, ids, seen[key] = append(keys, key), append(ids, rows[n].ID), true
				}
			}
		}
		if len(keys) > 0 {
			if err := tx.KeepOldKeys(ctx, gen.KeepOldKeysParams{Keys: keys, Project: p.id, Ids: ids}); err != nil {
				return err
			}
		}
	}
	return nil
}

// projectOf takes the number away from the key of a task.
func projectOf(key string) string { return key[:strings.LastIndexByte(key, '-')] }

type commentRow struct {
	ID             uuid.UUID  `json:"id"`
	Task           uuid.UUID  `json:"task_id"`
	Author         *uuid.UUID `json:"author"`
	ExternalAuthor *string    `json:"external_author"`
	Body           string     `json:"body"`
	Created        *time.Time `json:"created_at"`
	Edited         *time.Time `json:"edited_at"`
}

// comment adds the comments that are new. One that was changed in the source later stays as it came.
func (r *run) comment(ctx context.Context, tx *db.Tx, items []Item, written map[string]uuid.UUID, counts func(string) bool, result *Result) ([]note, error) {
	var ids []string
	for _, i := range items {
		for _, c := range i.Comments {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	known, err := r.items(ctx, tx, "comment", ids)
	if err != nil {
		return nil, err
	}
	var add []commentRow
	var notes []note
	seen := map[string]bool{}
	for n := range items {
		i := &items[n]
		task, ok := written[i.ID]
		if !ok {
			continue
		}
		for _, c := range i.Comments {
			body := strings.TrimSpace(clean(c.Body))
			if known[c.ID].TargetID != nil || seen[c.ID] || body == "" {
				continue
			}
			seen[c.ID] = true
			id, err := uuid.NewV7()
			if err != nil {
				return nil, err
			}
			if len([]rune(body)) > longestComment {
				body = cut(body, longestComment)
				i.tell("comments", "cut", "")
			}
			t := commentRow{ID: id, Task: task, Body: body, Created: i.known("comments", c.Created), Edited: i.known("comments", c.Edited)}
			t.Author, t.ExternalAuthor = r.externally(c.Author)
			add = append(add, t)
			notes = append(notes, note{Kind: "comment", Source: c.ID, Target: &id, Stamp: new("")})
			if counts(i.ID) {
				result.Comments++
			}
		}
	}
	if len(add) == 0 {
		return nil, nil
	}
	text, err := json.Marshal(add)
	if err != nil {
		return nil, err
	}
	return notes, tx.AddImportedComments(ctx, text)
}
