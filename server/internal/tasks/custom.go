package tasks

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

const (
	longestText = 1000
	longestURL  = 2000
	mostChosen  = 20
	mostDigits  = 15 // a number of JavaScript and of Go keeps these exactly
)

// customName is how an extra field is called in changes, in filters and in the answer to a conflict.
func customName(id string) string { return "custom:" + id }

// customize puts the extra fields of a request into the stored ones, and says which have changed. The database cannot
// check these values, so this is the only place where they come from.
func (c Change) customize(ctx context.Context, tx *db.Tx, project uuid.UUID, stored []byte, isNew bool) (becomes []byte, changed map[string][2]any, err error) {
	if len(c.Custom) == 0 && !isNew {
		return stored, nil, nil
	}
	used, err := tx.FieldsOf(ctx, project)
	if err != nil {
		return nil, nil, err
	}
	values := map[string]any{}
	if err := json.Unmarshal(stored, &values); err != nil {
		return nil, nil, err
	}
	changed = map[string][2]any{}
	var faults identity.Invalid
	known := 0
	for _, f := range used {
		id := f.ID.String()
		sent, is := c.Custom[id]
		if f.ArchivedAt != nil || !is && !(isNew && f.Required) {
			continue
		}
		if is {
			known++
		}
		old := values[id]
		value, code, message, err := fieldValue(ctx, tx, project, f, sent, old)
		if err != nil {
			return nil, nil, err
		}
		if message == "" && value == nil && f.Required && (isNew || old != nil) {
			code, message = "required", "This needs a value"
		}
		if message != "" {
			faults.Refuse(customName(id), code, message)
			continue
		}
		if reflect.DeepEqual(old, value) {
			continue
		}
		changed[customName(id)] = [2]any{old, value}
		if value == nil {
			delete(values, id)
		} else {
			values[id] = value
		}
	}
	if known < len(c.Custom) {
		for id := range c.Custom {
			if !slices.ContainsFunc(used, func(f gen.FieldsOfRow) bool { return f.ID.String() == id && f.ArchivedAt == nil }) {
				faults.Refuse(customName(id), "unknown", "This project does not use this field")
			}
		}
	}
	if faults != nil {
		return nil, nil, faults
	}
	becomes, err = json.Marshal(values)
	return becomes, changed, err
}

var number = regexp.MustCompile(`^-?([0-9]+)(?:\.([0-9]+))?$`)

// fieldValue gives a value as it is stored, nil for none, or says what is wrong with it. What the task has already stays
// allowed, even if its option was archived or its person has lost the project.
func fieldValue(ctx context.Context, tx *db.Tx, project uuid.UUID, f gen.FieldsOfRow, sent, old any) (value any, code, message string, err error) {
	if sent == nil {
		return nil, "", "", nil
	}
	wrong := func(message string) (any, string, string, error) { return nil, "invalid", message, nil }
	text, isText := sent.(string)
	text = strings.TrimSpace(text)
	switch f.Kind {
	case "number":
		n, ok := sent.(float64)
		parts := number.FindStringSubmatch(strconv.FormatFloat(n, 'f', -1, 64))
		if !ok || parts == nil || len(strings.TrimLeft(parts[1]+parts[2], "0")) > mostDigits || len(parts[2]) > mostDigits {
			return wrong("Use a number with 15 digits at most")
		}
		if n == 0 {
			n = math.Abs(n) // -0
		}
		return n, "", "", nil
	case "checkbox":
		ticked, ok := sent.(bool)
		if !ok {
			return wrong("Use true or false")
		}
		if !ticked {
			return nil, "", "", nil
		}
		return true, "", "", nil
	case "multi_select":
		return chosen(f, sent, old)
	}
	if !isText {
		return wrong("Use a text")
	}
	if text == "" {
		return nil, "", "", nil
	}
	switch f.Kind {
	case "text":
		var faults identity.Invalid
		if faults.CheckName("", text, longestText); faults != nil {
			return wrong(faults[0].Message)
		}
	case "date":
		if day, err := time.Parse(time.DateOnly, text); err != nil || day.Year() < 1 {
			return wrong("Write a day like 2027-03-01")
		}
	case "url":
		u, err := url.Parse(text)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || utf8.RuneCountInString(text) > longestURL || strings.ContainsFunc(text, unicode.IsSpace) {
			return wrong("Use an address that begins with https:// or http://, with 2,000 characters at most")
		}
	case "select":
		options, err := optionsOf(f)
		if err != nil {
			return nil, "", "", err
		}
		if text != old && !slices.ContainsFunc(options, func(o workspaces.Option) bool { return o.ID == text && !o.Archived }) {
			return nil, "unknown", "This option cannot be chosen", nil
		}
	case "person":
		person, err := uuid.Parse(text)
		if err != nil || len(text) != 36 {
			return wrong("This is not an id")
		}
		if text = person.String(); text == old {
			break
		}
		if sees, err := tx.SeesProject(ctx, gen.SeesProjectParams{Project: project, Person: person}); err != nil {
			return nil, "", "", err
		} else if !sees {
			return nil, "no_access", "This person cannot see the project. Add them to it first", nil
		}
	}
	return text, "", "", nil
}

// CheckValue is fieldValue for what an import brings. Whether a person sees the project is a question for the import.
func CheckValue(f gen.FieldsOfRow, sent any) (value any, ok bool) {
	if f.Kind == "person" {
		return sent, true
	}
	value, _, message, err := fieldValue(context.Background(), nil, uuid.Nil, f, sent, nil)
	return value, message == "" && err == nil
}

func optionsOf(f gen.FieldsOfRow) (options []workspaces.Option, err error) {
	err = json.Unmarshal(f.Options, &options)
	return options, err
}

// chosen gives the options of a task in the order of the field, so that the same choice is always the same value.
func chosen(f gen.FieldsOfRow, sent, old any) (value any, code, message string, err error) {
	list, ok := sent.([]any)
	if !ok || len(list) > mostChosen {
		return nil, "invalid", "Choose 20 options at most", nil
	}
	options, err := optionsOf(f)
	if err != nil {
		return nil, "", "", err
	}
	had, _ := old.([]any)
	var all []any
	for _, o := range options {
		if slices.Contains(list, any(o.ID)) && (!o.Archived || slices.Contains(had, any(o.ID))) {
			all = append(all, o.ID)
		}
	}
	for _, id := range list {
		if name, isText := id.(string); !isText || !slices.Contains(all, any(name)) {
			return nil, "unknown", "One of these options cannot be chosen", nil
		}
	}
	if all == nil {
		return nil, "", "", nil
	}
	return all, "", "", nil
}
