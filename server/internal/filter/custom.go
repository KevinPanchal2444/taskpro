package filter

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// customPrefix stands before the id of an extra field.
const customPrefix = "custom:"

// customField is an extra field that the one project of the filter uses.
type customField struct {
	kind    string
	options []string // ids, in their order
}

var optionID = regexp.MustCompile(`^[a-z0-9]{1,20}$`)

// customFields reads the extra fields, if the filter or the sort names one. They are added to the reader.
func customFields(ctx context.Context, tx gen.DBTX, filter []Condition, sort []Sort, reader *Reader) error {
	named := false
	for _, c := range filter {
		named = named || strings.HasPrefix(c.Field, customPrefix)
	}
	for _, s := range sort {
		named = named || strings.HasPrefix(s.Field, customPrefix)
	}
	one, _ := project(filter)
	id, err := uuid.Parse(one)
	if !named || err != nil {
		return nil // what is wrong with the project is said where it is used
	}
	rows, err := gen.New(tx).FieldsOf(ctx, id)
	if err != nil {
		return err
	}
	reader.fields = map[string]customField{}
	for _, r := range rows {
		if r.ArchivedAt != nil {
			continue
		}
		var options []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(r.Options, &options); err != nil {
			return err
		}
		f := customField{kind: r.Kind}
		for _, o := range options {
			if !optionID.MatchString(o.ID) {
				return fmt.Errorf("the option %q of the field %s cannot be sorted", o.ID, r.ID)
			}
			f.options = append(f.options, o.ID)
		}
		reader.fields[customPrefix+r.ID.String()] = f
	}
	return nil
}

// at is the value as text. The name is one of those that customFields has read, so only its id comes into the SQL.
func at(name string) string {
	return "(t.custom ->> '" + strings.TrimPrefix(name, customPrefix) + "')"
}

// column says how a condition reads an extra field. The server has checked every value, so that no cast can fail.
func (f customField) column(name string) field {
	switch f.kind {
	case "number":
		return field{amount, "(" + at(name) + "::numeric)", true}
	case "date":
		return field{days, "(" + at(name) + "::date)", true}
	case "person":
		return field{people, "(" + at(name) + "::uuid)", true}
	case "select":
		return field{option, at(name), true}
	case "multi_select":
		return field{options, "(t.custom -> '" + strings.TrimPrefix(name, customPrefix) + "')", true}
	case "checkbox":
		return field{tick, at(name), true}
	}
	return field{line, at(name), true}
}

// sorted gives the key by which a list is sorted, if it can be sorted by this kind. Options come in their own order.
func (f customField) sorted(name string) (key, bool) {
	switch f.kind {
	case "number":
		return key{"(" + at(name) + "::numeric)", "numeric", true}, true
	case "date":
		return key{"(" + at(name) + "::date)", "date", true}, true
	case "select":
		return key{"array_position('{" + strings.Join(f.options, ",") + "}'::text[], " + at(name) + ")", "int", true}, true
	}
	return key{}, false
}

// optionsOf reads ids of options. One that does not exist matches nothing.
func optionsOf(values []any) ([]string, *Invalid) {
	var ids []string
	for _, v := range values {
		id, _ := v.(string)
		if !optionID.MatchString(id) {
			return nil, &Invalid{".values", "invalid", "This is not the id of an option"}
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (q *query) has(f field, c Condition, unknown *Invalid) (string, *Invalid) {
	list, wrong := optionsOf(c.Values)
	if wrong != nil {
		return "", wrong
	}
	switch c.Op {
	case "any_of":
		return "(" + f.column + " ?| " + q.arg(list) + "::text[]) is true", nil
	case "none_of":
		return "(" + f.column + " ?| " + q.arg(list) + "::text[]) is not true", nil
	case "all_of":
		return "(" + f.column + " ?& " + q.arg(list) + "::text[]) is true", nil
	}
	return "", unknown
}

// compare is for numbers. before and after mean less and more.
func (q *query) compare(f field, c Condition, unknown *Invalid) (string, *Invalid) {
	signs := map[string]string{"before": "<", "not_before": "<", "after": ">", "on": "=", "between": ">="}
	sign, ok := signs[c.Op]
	if !ok {
		return "", unknown
	}
	most := 1
	if c.Op == "between" {
		most = 2
	}
	if len(c.Values) != most {
		return "", &Invalid{".values", "invalid", fmt.Sprintf("This condition needs %d values", most)}
	}
	var at [2]float64
	for i, v := range c.Values {
		if at[i], ok = v.(float64); !ok {
			return "", &Invalid{".values", "invalid", "This is not a number"}
		}
	}
	sql := f.column + " " + sign + " " + q.arg(at[0]) + "::numeric"
	switch c.Op {
	case "not_before":
		return "(" + sql + ") is not true", nil // what is empty is not less than anything
	case "between":
		sql += " and " + f.column + " <= " + q.arg(at[1]) + "::numeric"
	}
	return "(" + sql + ")", nil
}
