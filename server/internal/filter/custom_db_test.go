package filter

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// Every condition of every kind of extra field, and every order, gives the same as the reference below, page after page.
func TestExtraFields(t *testing.T) {
	s, reader := load(t)
	const many = 90
	var tasks []task
	for i := range many {
		project := []string{"shop", "shop", "yard"}[i%3]
		tasks = append(tasks, task{ID: fmt.Sprint("t", i), Project: project, Status: project + "todo", Category: "todo", Type: "task", Author: "me", Title: "T", Created: s.Now, Updated: s.Now})
	}
	d, conn, who := space(t, "filter_extra", tasks)
	id := dbtest.ID
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(sql, err)
		}
	}
	r := rand.New(rand.NewPCG(7, 7))
	order := []string{"o2", "o10", "o1"}
	values := map[string][]any{
		"text": {"Pump room", "pump", "door 100%", "It's"}, "url": {"https://a.example/x", "http://b.example/pump"}, "number": {-2.5, 0.0, 0.1, 3.0, 10.0, 123456789012345.0},
		"date": {"2027-03-01", "2027-03-07", "2027-03-10", "2027-03-11"}, "select": {"o1", "o2", "o10"}, "multi_select": {[]any{"o1"}, []any{"o1", "o2"}, []any{"o10", "o2"}},
		"checkbox": {true}, "person": {id("me"), id("ann"), id("bob")},
	}
	kinds := []string{"text", "url", "number", "date", "select", "multi_select", "checkbox", "person"}
	for i, kind := range append(slices.Clone(kinds), "archived", "elsewhere") {
		real := kind
		if i >= len(kinds) {
			real = "text"
		}
		exec(`insert into custom_fields (id, workspace_id, name, kind, options, archived_at) values ($1, $2, $3, $4, $5, case when $3 = 'archived' then now() end)`,
			id(kind), id("one"), kind, real, `[{"id":"o2","name":"B"},{"id":"o10","name":"C","archived":true},{"id":"o1","name":"A"}]`)
		project := "shop"
		if kind == "elsewhere" {
			project = "yard"
		}
		exec(`insert into project_fields (workspace_id, project_id, field_id, position) values ($1, $2, $3, $4)`, id("one"), id(project), id(kind), i)
	}
	custom := make([]map[string]any, many)
	for i := range tasks {
		custom[i] = map[string]any{}
		stored := map[string]any{}
		for _, kind := range kinds {
			if r.IntN(3) > 0 {
				custom[i][kind] = values[kind][r.IntN(len(values[kind]))]
				stored[id(kind)] = custom[i][kind]
			}
		}
		text, err := json.Marshal(stored)
		if err != nil {
			t.Fatal(err)
		}
		exec("update tasks set custom = $1 where id = $2", text, id(tasks[i].ID))
	}

	// What a condition means, for one value of a task.
	simple := func(kind, op string, value any, wanted []any) bool {
		if op == "empty" || op == "not_empty" {
			return (value == nil) == (op == "empty")
		}
		less := func(a, b any) int {
			if n, ok := a.(float64); ok {
				return cmp.Compare(n, b.(float64))
			}
			return strings.Compare(a.(string), b.(string))
		}
		switch op {
		case "in":
			return slices.Contains(wanted, value)
		case "not_in":
			return !slices.Contains(wanted, value)
		case "not_before":
			return value == nil || less(value, wanted[0]) >= 0
		case "none_of", "any_of", "all_of":
			list, _ := value.([]any)
			has := 0
			for _, w := range wanted {
				if slices.Contains(list, w) {
					has++
				}
			}
			return map[string]bool{"none_of": has == 0, "any_of": has > 0, "all_of": has == len(wanted)}[op]
		}
		if value == nil {
			return false
		}
		switch op {
		case "before":
			return less(value, wanted[0]) < 0
		case "after":
			return less(value, wanted[0]) > 0
		case "on":
			return less(value, wanted[0]) == 0
		case "between":
			return less(value, wanted[0]) >= 0 && less(value, wanted[1]) <= 0
		}
		return !slices.ContainsFunc(strings.Fields(strings.ToLower(wanted[0].(string))), func(w string) bool { return !strings.Contains(strings.ToLower(value.(string)), w) })
	}
	days := map[string][][]any{"empty": {nil}, "not_empty": {nil}, "before": {{"2027-03-07"}}, "not_before": {{"2027-03-07"}}, "after": {{"2027-03-07"}}, "on": {{"2027-03-10"}}, "between": {{"2027-03-07", "2027-03-10"}}}
	text := map[string][][]any{"empty": {nil}, "not_empty": {nil}, "contains": {{"PUMP"}, {"100%"}, {"room pump"}, {"'"}, {"_"}}}
	known := map[string]map[string][][]any{
		"text": text, "url": text, "date": days,
		"number":       {"empty": {nil}, "not_empty": {nil}, "before": {{0.1}, {0.0}}, "not_before": {{0.1}}, "after": {{0.1}, {123456789012344.0}}, "on": {{0.1}, {0.0}, {123456789012345.0}}, "between": {{-2.5, 3.0}}},
		"select":       {"empty": {nil}, "not_empty": {nil}, "in": {{"o1"}, {"o1", "o10"}, {"o99"}}, "not_in": {{"o1"}}},
		"multi_select": {"empty": {nil}, "not_empty": {nil}, "any_of": {{"o1"}, {"o10", "o1"}}, "all_of": {{"o1", "o2"}}, "none_of": {{"o1"}, {"o99"}}},
		"checkbox":     {"empty": {nil}, "not_empty": {nil}},
		"person":       {"empty": {nil}, "not_empty": {nil}, "in": {{id("ann")}, {id("ann"), id("me")}}, "not_in": {{id("ann")}}},
	}
	shop := Condition{"project", "in", []any{id("shop")}}
	name := func(kind string) string { return "custom:" + id(kind) }
	numbers := map[uuid.UUID]int{}
	for i, x := range tasks {
		numbers[uuid.MustParse(id(x.ID))] = i
	}
	ops := []string{"in", "not_in", "empty", "not_empty", "any_of", "all_of", "none_of", "before", "not_before", "after", "on", "between", "contains"}
	err := d.Read(t.Context(), who, func(tx *db.Tx) error {
		all := func(filter []Condition, sort []Sort, limit int) (found []int, err error) {
			for after := ""; ; {
				page, err := List(t.Context(), tx, filter, sort, reader, limit, after)
				if err != nil {
					return nil, err
				}
				for _, one := range page.IDs {
					found = append(found, numbers[one])
				}
				if after = page.Next; after == "" {
					return found, nil
				}
			}
		}
		for _, kind := range kinds {
			for _, op := range ops {
				for _, wanted := range known[kind][op] {
					filter := []Condition{shop, {name(kind), op, wanted}}
					var want []int
					for i, x := range tasks {
						if x.Project == "shop" && simple(kind, op, custom[i][kind], wanted) {
							want = append(want, i)
						}
					}
					got, err := all(filter, []Sort{{"key", "asc"}}, 200)
					if err != nil {
						t.Errorf("%s %s %v: %v", kind, op, wanted, err)
						return err
					}
					if !slices.Equal(got, want) {
						t.Errorf("%s %s %v: %v, want %v", kind, op, wanted, got, want)
					}
					if n, err := Count(t.Context(), tx, filter, reader); err != nil || n != len(want) {
						t.Errorf("%s %s %v: counted %d, want %d %v", kind, op, wanted, n, len(want), err)
					}
					if _, err := Board(t.Context(), tx, uuid.MustParse(id("shop")), filter[1:], reader, 5); err != nil {
						t.Errorf("%s %s %v on a board: %v", kind, op, wanted, err)
					}
				}
				if known[kind][op] == nil {
					var wrong Invalid
					if _, err := all([]Condition{shop, {name(kind), op, []any{"o1"}}}, nil, 5); !errors.As(err, &wrong) || !strings.HasPrefix(wrong.At, "filter[1]") {
						t.Errorf("%s does not know %s: %v", kind, op, err)
					}
				}
			}
			// What is empty comes last in both directions, and equal ones come in the order of their numbers.
			for _, direction := range []string{"asc", "desc"} {
				got, err := all([]Condition{shop}, []Sort{{name(kind), direction}, {"key", "asc"}}, 7)
				if !slices.Contains([]string{"number", "date", "select"}, kind) {
					if wrong, ok := errors.AsType[Invalid](err); !ok || wrong.At != "sort[0].field" {
						t.Errorf("sorted by %s: %v", kind, err)
					}
					continue
				}
				if err != nil {
					t.Errorf("sorted by %s %s: %v", kind, direction, err)
					return err
				}
				var want []int
				for i, x := range tasks {
					if x.Project == "shop" {
						want = append(want, i)
					}
				}
				slices.SortStableFunc(want, func(a, b int) int {
					x, y := custom[a][kind], custom[b][kind]
					if x == nil || y == nil {
						return cmp.Compare(b2i(x == nil), b2i(y == nil))
					}
					var c int
					switch kind {
					case "number":
						c = cmp.Compare(x.(float64), y.(float64))
					case "select":
						c = cmp.Compare(slices.Index(order, x.(string)), slices.Index(order, y.(string)))
					default:
						c = strings.Compare(x.(string), y.(string))
					}
					if direction == "desc" {
						return -c
					}
					return c
				})
				if !slices.Equal(got, want) {
					t.Errorf("sorted by %s %s: %v, want %v", kind, direction, got, want)
				}
			}
		}
		me, err := all([]Condition{shop, {name("person"), "in", []any{"me"}}}, nil, 200)
		same, err2 := all([]Condition{shop, {name("person"), "in", []any{id("me")}}}, nil, 200)
		if err != nil || err2 != nil || len(me) == 0 || !slices.Equal(me, same) {
			t.Errorf("me: %v %v %v %v", me, same, err, err2)
		}
		for what, c := range map[string]struct {
			filter []Condition
			sort   []Sort
			at     string
		}{
			"no project":      {[]Condition{{name("text"), "empty", nil}}, nil, "filter[0].field"},
			"two projects":    {[]Condition{{name("text"), "empty", nil}, {"project", "in", []any{id("shop"), id("yard")}}}, nil, "filter[0].field"},
			"sort without":    {nil, []Sort{{name("number"), "asc"}}, "sort[0].field"},
			"archived":        {[]Condition{shop, {name("archived"), "empty", nil}}, nil, "filter[1].field"},
			"of another one":  {[]Condition{shop, {name("elsewhere"), "empty", nil}}, nil, "filter[1].field"},
			"not a field":     {[]Condition{shop, {"custom:' or true --", "empty", nil}}, nil, "filter[1].field"},
			"in capitals":     {[]Condition{shop, {"custom:" + strings.ToUpper(id("text")), "empty", nil}}, nil, "filter[1].field"},
			"a wrong option":  {[]Condition{shop, {name("select"), "in", []any{"'"}}}, nil, "filter[1].values"},
			"a wrong number":  {[]Condition{shop, {name("number"), "on", []any{"3"}}}, nil, "filter[1].values"},
			"numbers missing": {[]Condition{shop, {name("number"), "between", []any{3.0}}}, nil, "filter[1].values"},
		} {
			if _, err := all(c.filter, c.sort, 5); true {
				if wrong, ok := errors.AsType[Invalid](err); !ok || wrong.At != c.at {
					t.Errorf("%s: %v, want a fault at %s", what, err, c.at)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
