package filter

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// key is a column by which a list is sorted.
type key struct {
	column string
	cast   string // date, timestamptz, int, numeric, text or uuid
	empty  bool   // can be empty, and then comes last in both directions
}

var sorts = map[string][]key{
	"rank":         {{"t.rank", "text", false}},
	"key":          {{`p.key collate "C"`, "text", false}, {"t.number", "int", false}},
	"priority":     {{"t.priority", "int", false}},
	"start_date":   {{"t.start_date", "date", true}},
	"due_date":     {{"t.due_date", "date", true}},
	"created_at":   {{"t.created_at", "timestamptz", false}},
	"updated_at":   {{"t.updated_at", "timestamptz", false}},
	"completed_at": {{"t.completed_at", "timestamptz", true}},
}

// place is a key with its direction.
type place struct {
	key
	desc bool
}

// order gives the keys and their name, which a cursor carries, because its values mean nothing in another order.
func order(sort []Sort, filter []Condition, reader Reader) (places []place, name string, err error) {
	one, _ := project(filter)
	if len(sort) == 0 {
		sort = []Sort{{"updated_at", "desc"}}
		if one != "" {
			sort = []Sort{{"rank", "asc"}}
		}
	}
	if len(sort) > MostSorts {
		return nil, "", Invalid{"sort", "too_many", fmt.Sprintf("Sort by %d fields at most", MostSorts)}
	}
	for i, s := range sort {
		at := fmt.Sprintf("sort[%d]", i)
		keys, ok := sorts[s.Field]
		if strings.HasPrefix(s.Field, customPrefix) {
			if one == "" {
				return nil, "", Invalid{at + ".field", "needs_project", "Choose exactly one project to sort by its extra fields"}
			}
			k, sortable := reader.fields[s.Field].sorted(s.Field)
			keys, ok = []key{k}, sortable
		}
		if !ok || slices.ContainsFunc(sort[:i], func(earlier Sort) bool { return earlier.Field == s.Field }) {
			return nil, "", Invalid{at + ".field", "unknown", "This field does not exist, or stands here twice"}
		}
		if s.Field == "rank" && one == "" {
			return nil, "", Invalid{at + ".field", "needs_project", "Choose exactly one project to see its manual order"}
		}
		if s.Direction != "asc" && s.Direction != "desc" {
			return nil, "", Invalid{at + ".direction", "unknown", "Use asc or desc"}
		}
		for _, k := range keys {
			places = append(places, place{k, s.Direction == "desc"})
		}
		name += s.Field + " " + s.Direction + ","
	}
	return append(places, place{key{"t.id", "uuid", false}, false}), name, nil
}

func (p place) orderBy() string {
	direction := " asc"
	if p.desc {
		direction = " desc"
	}
	if p.empty {
		direction += " nulls last"
	}
	return p.column + direction
}

// asText is the value for the cursor, exactly as the database compares it.
func (p place) asText() string {
	if p.cast == "timestamptz" {
		return "to_char(" + p.column + ` at time zone 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')`
	}
	return "(" + p.column + ")::text"
}

// cursor is the last row of a page.
type cursor struct {
	Order  string    `json:"o"`
	Values []*string `json:"v"`
}

func (c cursor) String() string {
	text, _ := json.Marshal(c) // of texts only, so it cannot fail
	return base64.RawURLEncoding.EncodeToString(text)
}

// after writes the condition for all rows behind a cursor.
func (q *query) after(text, name string, places []place) error {
	wrong := Invalid{"cursor", "invalid", "This is not a cursor from this list"}
	plain, err := base64.RawURLEncoding.DecodeString(text)
	var c cursor
	if err != nil || json.Unmarshal(plain, &c) != nil || c.Order != name || len(c.Values) != len(places) {
		return wrong
	}
	var ways, same []string
	for i, p := range places {
		if c.Values[i] == nil { // it is among the empty ones, behind which only the next keys decide
			if !p.empty {
				return wrong
			}
			same = append(same, p.column+" is null")
			continue
		}
		value, ok := p.value(*c.Values[i])
		if !ok {
			return wrong
		}
		n, sign := q.arg(value)+"::"+p.cast, ">"
		if p.desc {
			sign = "<"
		}
		behind := p.column + " " + sign + " " + n
		if p.empty {
			behind = "(" + behind + " or " + p.column + " is null)"
		} else if i == 0 {
			q.where = append(q.where, p.column+" "+sign+"= "+n) // says the same again, in a form for which an index helps
		}
		ways = append(ways, "("+strings.Join(append(slices.Clone(same), behind), " and ")+")")
		same = append(same, p.column+" = "+n)
	}
	q.where = append(q.where, "("+strings.Join(ways, " or ")+")")
	return nil
}

var decimal = regexp.MustCompile(`^-?[0-9]{1,20}(\.[0-9]{1,20})?$`)

func (p place) value(s string) (value any, ok bool) {
	var err error
	switch p.cast {
	case "int":
		var n int64
		n, err = strconv.ParseInt(s, 10, 32)
		value = int32(n)
	case "numeric":
		if !decimal.MatchString(s) {
			return nil, false
		}
		return s, true
	case "date":
		value, err = time.Parse(time.DateOnly, s)
	case "timestamptz":
		value, err = time.Parse(time.RFC3339Nano, s)
	case "uuid":
		value, err = uuid.Parse(s)
	default:
		return s, !strings.ContainsRune(s, 0)
	}
	return value, err == nil
}

// With this every list is planned for its own values, which takes about a millisecond. Otherwise the database makes one plan
// for all values after the fifth time, and a list with three conditions took 85 ms instead of 31 from then on.
const forItsValues = pgx.QueryExecModeCacheDescribe

const from = " from tasks t join projects p on p.id = t.project_id where "

// Page is a part of a list: the ids of its tasks, and where the next page begins, "" for nowhere.
type Page struct {
	IDs  []uuid.UUID
	Next string
}

// List gives the tasks that match, as far as the reader may see them. That is decided by the rules of the database.
func List(ctx context.Context, tx gen.DBTX, filter []Condition, sort []Sort, reader Reader, limit int, after string) (page Page, err error) {
	if err := customFields(ctx, tx, filter, sort, &reader); err != nil {
		return page, err
	}
	q, err := compile(filter, reader)
	if err != nil {
		return page, err
	}
	places, name, err := order(sort, filter, reader)
	if err != nil {
		return page, err
	}
	if after != "" {
		if err := q.after(after, name, places); err != nil {
			return page, err
		}
	}
	var columns, by []string
	for _, p := range places {
		columns, by = append(columns, p.asText()), append(by, p.orderBy())
	}
	rows, err := tx.Query(ctx, "-- name: ListTasks\nselect t.id, array["+strings.Join(columns, ", ")+"]"+from+strings.Join(q.where, " and ")+
		" order by "+strings.Join(by, ", ")+" limit "+q.arg(limit+1), append([]any{forItsValues}, q.args...)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	last := cursor{Order: name}
	for rows.Next() {
		var id uuid.UUID
		var values []*string
		if err := rows.Scan(&id, &values); err != nil {
			return page, err
		}
		if len(page.IDs) == limit { // the one too many says that there is more
			page.Next = last.String()
			break
		}
		page.IDs, last.Values = append(page.IDs, id), values
	}
	rows.Close()
	return page, rows.Err()
}

// MostCounted is where counting ends, because nobody needs to know more, and it takes long.
const MostCounted = 1000

// Count gives the number of tasks that match, or one more than MostCounted.
func Count(ctx context.Context, tx gen.DBTX, filter []Condition, reader Reader) (n int, err error) {
	if err := customFields(ctx, tx, filter, nil, &reader); err != nil {
		return 0, err
	}
	q, err := compile(filter, reader)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, "-- name: CountTasks\nselect count(*) from (select 1"+from+strings.Join(q.where, " and ")+" limit "+q.arg(MostCounted+1)+") found", append([]any{forItsValues}, q.args...)...).Scan(&n)
	return n, err
}

// Column is a status with its first tasks in the manual order, and how many it has.
type Column struct {
	Page
	Total int64
}

// Board gives the first tasks of every status of a project in one query. The next ones come from List, with the status as
// another condition and in the manual order.
func Board(ctx context.Context, tx gen.DBTX, project uuid.UUID, filter []Condition, reader Reader, limit int) (map[uuid.UUID]*Column, error) {
	for i, c := range filter {
		if c.Field == "project" {
			return nil, Invalid{fmt.Sprintf("filter[%d].field", i), "unknown", "A board shows one project"}
		}
	}
	filter = append([]Condition{{"project", "in", []any{project.String()}}}, filter...)
	if err := customFields(ctx, tx, filter, nil, &reader); err != nil {
		return nil, err
	}
	q, err := compile(filter, reader)
	if wrong, ok := err.(Invalid); ok && strings.HasPrefix(wrong.At, "filter[") { // the reader does not know of the one in front
		var i int
		if n, _ := fmt.Sscanf(wrong.At, "filter[%d]", &i); n == 1 {
			wrong.At = fmt.Sprintf("filter[%d]", i-1) + strings.TrimPrefix(wrong.At, fmt.Sprintf("filter[%d]", i))
		}
		return nil, wrong
	} else if err != nil {
		return nil, err
	}
	_, name, err := order(nil, filter, reader)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `-- name: BoardTasks
		select id, status_id, rank, total from (
			select t.id, t.status_id, t.rank, row_number() over (partition by t.status_id order by t.rank, t.id) as n, count(*) over (partition by t.status_id) as total`+
		from+strings.Join(q.where, " and ")+`) cards
		where n <= `+q.arg(limit)+` order by status_id, n`, q.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := map[uuid.UUID]*Column{}
	for rows.Next() {
		var id, status uuid.UUID
		var rank string
		var total int64
		if err := rows.Scan(&id, &status, &rank, &total); err != nil {
			return nil, err
		}
		c := columns[status]
		if c == nil {
			c = &Column{Total: total}
			columns[status] = c
		}
		if c.IDs = append(c.IDs, id); len(c.IDs) == limit && total > int64(limit) {
			text := id.String()
			c.Next = cursor{name, []*string{&rank, &text}}.String()
		}
	}
	return columns, rows.Err()
}
