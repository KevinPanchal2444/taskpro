// Package filter turns the filter of a list, a board or a saved view into SQL. The names of fields, operators and
// directions are looked up in the fixed lists below, and extra fields among those of the project; what comes from outside
// only ever travels as a value.
package filter

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

const (
	MostConditions = 20
	MostValues     = 100
	MostSorts      = 3
	longestText    = 200
	MostWords      = 20 // in the whole filter. Each one is looked for in every text
)

// Condition is one line of the filter bar. All of them must hold; of several values one is enough.
type Condition struct {
	Field  string `json:"field" doc:"project, status, status_category, type, priority, assignee, created_by, label, parent, start_date, due_date, created_at, updated_at, completed_at or text. With exactly one project also custom: and the id of an extra field that it uses"`
	Op     string `json:"op" doc:"in, not_in, empty, not_empty, any_of, all_of, none_of, before, not_before, after, on, between or contains; not every field knows all. not_in and not_before also find what is empty. For a number, before and after mean less and more. A tick box knows empty and not_empty"`
	Values []any  `json:"values,omitempty" maxItems:"100" doc:"Ids, numbers, days like 2027-03-01, today, today+7, today-30, week_start or month_start; me for a person"`
}

// Sort is one of up to three. The id always comes last, so that every task has one place.
type Sort struct {
	Field     string `json:"field" doc:"rank, key, priority, start_date, due_date, created_at, updated_at or completed_at. With exactly one project also custom: and the id of an extra field that is a number, a date or a select. Tasks without a value come last"`
	Direction string `json:"direction" enum:"asc,desc"`
}

// Invalid says which part of a filter is wrong.
type Invalid struct{ At, Code, Message string }

func (i Invalid) Error() string { return i.At + ": " + i.Message }

// Reader is whoever looks at the list. "me" and "today" depend on them.
type Reader struct {
	ID  uuid.UUID
	Now time.Time // in their time zone

	fields map[string]customField // see customFields
}

type kind int

const (
	ids kind = iota
	people
	category
	number
	labels
	days
	moments
	text
	// Only extra fields have these.
	amount
	option
	options
	tick
	line
)

type field struct {
	kind   kind
	column string
	empty  bool // can be empty
}

var fields = map[string]field{
	"project":         {ids, "t.project_id", false},
	"status":          {ids, "t.status_id", false},
	"status_category": {category, "", false},
	"type":            {ids, "t.type_id", false},
	"priority":        {number, "t.priority", false},
	"assignee":        {people, "t.assignee_id", true},
	"created_by":      {people, "t.created_by", false},
	"label":           {labels, "", true},
	"parent":          {ids, "t.parent_id", true},
	"start_date":      {days, "t.start_date", true},
	"due_date":        {days, "t.due_date", true},
	"created_at":      {moments, "t.created_at", false},
	"updated_at":      {moments, "t.updated_at", false},
	"completed_at":    {moments, "t.completed_at", true},
	"text":            {text, "", false},
}

var categories = []string{"backlog", "todo", "in_progress", "done", "cancelled"}

// query collects the conditions. Every value becomes an argument.
type query struct {
	where []string
	args  []any
	words map[string]bool
}

func (q *query) arg(value any) string {
	q.args = append(q.args, value)
	return "$" + strconv.Itoa(len(q.args))
}

// project is the only project of the filter, if there is exactly one. Statuses and the manual order mean nothing without.
func project(filter []Condition) (id string, chosen bool) {
	for _, c := range filter {
		if c.Field != "project" || c.Op != "in" {
			continue
		}
		if chosen || len(c.Values) != 1 {
			return "", true
		}
		id, _ = c.Values[0].(string)
		chosen = true
	}
	return id, chosen
}

// compile checks the filter and writes its conditions. Tasks in the bin are never shown, and those of archived projects
// only if the filter names projects.
func compile(filter []Condition, reader Reader) (*query, error) {
	if len(filter) > MostConditions {
		return nil, Invalid{"filter", "too_many", fmt.Sprintf("Use %d conditions at most", MostConditions)}
	}
	// The workspace says nothing new, because the rules of the database let nothing else through. But the indexes for lists
	// across all projects begin with it, and without them such a list reads every task.
	q := &query{where: []string{"t.workspace_id = (select app.workspace_id())", "t.deleted_at is null"}}
	one, chosen := project(filter)
	if !chosen {
		q.where = append(q.where, "p.archived_at is null")
	}
	for i, c := range filter {
		at := fmt.Sprintf("filter[%d]", i)
		f, ok := fields[c.Field]
		if strings.HasPrefix(c.Field, customPrefix) {
			if one == "" {
				return nil, Invalid{at + ".field", "needs_project", "Choose exactly one project to filter by its extra fields"}
			}
			var custom customField
			custom, ok = reader.fields[c.Field]
			f = custom.column(c.Field)
		}
		if !ok {
			return nil, Invalid{at + ".field", "unknown", "This field does not exist"}
		}
		if c.Field == "status" && one == "" {
			return nil, Invalid{at + ".field", "needs_project", "Choose exactly one project to filter by its statuses"}
		}
		sql, err := q.condition(f, c, reader)
		if err != nil {
			err.At = at + err.At
			return nil, *err
		}
		q.where = append(q.where, sql)
	}
	return q, nil
}

func (q *query) condition(f field, c Condition, reader Reader) (string, *Invalid) {
	unknown := &Invalid{".op", "unknown", "This field does not know this condition"}
	switch c.Op {
	case "empty", "not_empty":
		if !f.empty {
			return "", unknown
		}
		if len(c.Values) > 0 {
			return "", &Invalid{".values", "invalid", "This condition takes no values"}
		}
		not := ""
		if c.Op == "not_empty" {
			not = "not "
		}
		if f.kind == labels {
			return "(" + not + "not exists (select 1 from task_labels l where l.task_id = t.id))", nil
		}
		return "(" + f.column + " is " + not + "null)", nil
	case "in", "not_in", "any_of", "all_of", "none_of", "before", "not_before", "after", "on", "between", "contains":
	default:
		return "", unknown
	}
	if len(c.Values) == 0 || len(c.Values) > MostValues {
		return "", &Invalid{".values", "invalid", fmt.Sprintf("This condition needs 1 to %d values", MostValues)}
	}
	switch f.kind {
	case tick:
		return "", unknown
	case amount:
		return q.compare(f, c, unknown)
	case options:
		return q.has(f, c, unknown)
	case ids, people, category, number, option:
		if c.Op != "in" && c.Op != "not_in" {
			return "", unknown
		}
		return q.oneOf(f, c, reader)
	case labels:
		return q.labelled(c, unknown)
	case days, moments:
		return q.when(f, c, reader, unknown)
	}
	if c.Op != "contains" {
		return "", unknown
	}
	return q.contains(f, c)
}

func (q *query) oneOf(f field, c Condition, reader Reader) (string, *Invalid) {
	var sql string
	switch f.kind {
	case number:
		var numbers []int32
		for _, v := range c.Values {
			n, ok := v.(float64)
			if !ok || n != float64(int(n)) || n < 0 || n > 4 {
				return "", &Invalid{".values", "invalid", "A priority is a number from 0 to 4"}
			}
			numbers = append(numbers, int32(n))
		}
		sql = f.column + " = any(" + q.arg(numbers) + "::int[])"
	case category:
		var names []string
		for _, v := range c.Values {
			name, _ := v.(string)
			if !slices.Contains(categories, name) {
				return "", &Invalid{".values", "invalid", "This category does not exist"}
			}
			names = append(names, name)
		}
		sql = "t.status_id in (select s.id from statuses s where s.category = any(" + q.arg(names) + "::text[]))"
	case option:
		names, wrong := optionsOf(c.Values)
		if wrong != nil {
			return "", wrong
		}
		sql = f.column + " = any(" + q.arg(names) + "::text[])"
	default:
		list, wrong := uuids(c.Values, f.kind == people, reader)
		if wrong != nil {
			return "", wrong
		}
		if sql = f.column + " = any(" + q.arg(list) + "::uuid[])"; len(list) == 1 {
			q.args[len(q.args)-1] = list[0]
			sql = f.column + " = $" + strconv.Itoa(len(q.args)) + "::uuid" // an index can keep the order only with this
		}
	}
	if c.Op == "in" {
		return "(" + sql + ")", nil
	}
	return "(" + sql + ") is not true", nil // what is empty is none of them
}

func uuids(values []any, me bool, reader Reader) ([]uuid.UUID, *Invalid) {
	var list []uuid.UUID
	for _, v := range values {
		s, _ := v.(string)
		if me && s == "me" {
			list = append(list, reader.ID)
			continue
		}
		id, err := uuid.Parse(s)
		if err != nil || len(s) != 36 {
			return nil, &Invalid{".values", "invalid", "This is not an id"}
		}
		if !slices.Contains(list, id) {
			list = append(list, id)
		}
	}
	return list, nil
}

func (q *query) labelled(c Condition, unknown *Invalid) (string, *Invalid) {
	list, wrong := uuids(c.Values, false, Reader{})
	if wrong != nil {
		return "", wrong
	}
	const has = "exists (select 1 from task_labels l where l.task_id = t.id and l.label_id = any("
	switch c.Op {
	case "any_of":
		return "(" + has + q.arg(list) + "::uuid[])))", nil
	case "none_of":
		return "(not " + has + q.arg(list) + "::uuid[])))", nil
	case "all_of":
		return "((select count(*) from task_labels l where l.task_id = t.id and l.label_id = any(" + q.arg(list) + "::uuid[])) = " + q.arg(len(list)) + ")", nil
	}
	return "", unknown
}

func (q *query) when(f field, c Condition, reader Reader, unknown *Invalid) (string, *Invalid) {
	most := 1
	switch c.Op {
	case "between":
		most = 2
	case "before", "not_before", "after":
	case "on":
		if f.kind == moments {
			return "", unknown
		}
	default:
		return "", unknown
	}
	if len(c.Values) != most {
		return "", &Invalid{".values", "invalid", fmt.Sprintf("This condition needs %d values", most)}
	}
	var at [2]time.Time
	for i, v := range c.Values {
		s, _ := v.(string)
		day, ok := dayOf(s, reader.Now)
		if !ok {
			return "", &Invalid{".values", "invalid", "Use a day like 2027-03-01, today, today+7, today-30, week_start or month_start"}
		}
		at[i] = day
	}
	if f.kind == days {
		compare := func(op string, day time.Time) string { return f.column + " " + op + " " + q.arg(day) + "::date" }
		switch c.Op {
		case "before":
			return "(" + compare("<", at[0]) + ")", nil
		case "not_before":
			return "(" + compare("<", at[0]) + ") is not true", nil // what is empty is not before anything
		case "after":
			return "(" + compare(">", at[0]) + ")", nil
		case "on":
			return "(" + compare("=", at[0]) + ")", nil
		}
		return "(" + compare(">=", at[0]) + " and " + compare("<=", at[1]) + ")", nil
	}
	// A moment belongs to the day that the reader has at that time.
	compare := func(op string, day time.Time, later int) string {
		start := time.Date(day.Year(), day.Month(), day.Day()+later, 0, 0, 0, 0, reader.Now.Location())
		return f.column + " " + op + " " + q.arg(start) + "::timestamptz"
	}
	switch c.Op {
	case "before":
		return "(" + compare("<", at[0], 0) + ")", nil
	case "not_before":
		return "(" + compare("<", at[0], 0) + ") is not true", nil
	case "after":
		return "(" + compare(">=", at[0], 1) + ")", nil
	}
	return "(" + compare(">=", at[0], 0) + " and " + compare("<", at[1], 1) + ")", nil
}

var relative = regexp.MustCompile(`^today(?:([+-])([0-9]{1,4}))?$`)

// dayOf understands a date and the relative days. A week begins on Monday.
func dayOf(s string, now time.Time) (time.Time, bool) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	switch s {
	case "week_start":
		return today.AddDate(0, 0, -(int(today.Weekday())+6)%7), true
	case "month_start":
		return today.AddDate(0, 0, 1-today.Day()), true
	}
	if m := relative.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[2])
		if m[1] == "-" {
			n = -n
		}
		return today.AddDate(0, 0, n), true
	}
	day, err := time.Parse(time.DateOnly, s)
	return day, err == nil && day.Year() > 0
}

func (q *query) contains(f field, c Condition) (string, *Invalid) {
	s, _ := c.Values[0].(string)
	words := strings.Fields(s)
	if len(c.Values) != 1 || len(words) == 0 || len([]rune(s)) > longestText || strings.ContainsRune(s, 0) {
		return "", &Invalid{".values", "invalid", fmt.Sprintf("Use one text with 1 to %d characters", longestText)}
	}
	all := []string{"true"}
	for _, word := range words {
		if word = strings.ToLower(word); q.words[f.column+word] {
			continue // all conditions must hold, so this one does already
		}
		if q.words == nil {
			q.words = map[string]bool{}
		}
		if q.words[f.column+word] = true; len(q.words) > MostWords {
			return "", &Invalid{".values", "too_many", fmt.Sprintf("Look for %d words at most", MostWords)}
		}
		n := q.arg(word)
		if f.kind == line {
			all = append(all, "strpos(lower("+f.column+"), lower("+n+"::text)) > 0")
			continue
		}
		all = append(all, "(strpos(lower(t.title), lower("+n+"::text)) > 0 or strpos(lower(t.description), lower("+n+"::text)) > 0)")
	}
	return "(" + strings.Join(all, " and ") + ")", nil
}

// Check says what is wrong with a filter and a sort that are only stored. of is the one project that it must name, if any.
func Check(ctx context.Context, tx gen.DBTX, filter []Condition, sort []Sort, of *uuid.UUID) error {
	reader := Reader{Now: time.Now()}
	if err := customFields(ctx, tx, filter, sort, &reader); err != nil {
		return err
	}
	if _, err := compile(filter, reader); err != nil {
		return err
	}
	if one, _ := project(filter); of != nil && one != of.String() {
		return Invalid{"filter", "needs_project", "The filter must name the project of the view, and only this one"}
	}
	_, _, err := order(sort, filter, reader)
	return err
}
