package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const (
	mostFields     = 200 // of a workspace, without the archived ones
	mostOptions    = 100 // of a field, without the archived ones
	mostOptionsAll = 300
)

// ErrFieldTaken means a name, whatever its capital letters.
var ErrFieldTaken = errors.New("another field has this name")

// Option is one of the choices of a field. Tasks hold its id, so that a new name shows everywhere. One that is archived
// can no longer be chosen, but still has its name in old tasks.
type Option struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	Archived bool   `json:"archived,omitempty"`
}

// HasOptions says whether somebody chooses from a list in a field of this kind.
func HasOptions(kind string) bool { return kind == "select" || kind == "multi_select" }

func fieldDone(rows int64, err error) error {
	if _, constraint := db.Refused(err); constraint == "custom_fields_name" {
		return ErrFieldTaken
	}
	return done(rows, err)
}

// arrange gives the options as they are stored: those of now with their ids, new ones with the next free id, and those
// that are missing among them archived at the end.
func arrange(was, now []Option, faults *identity.Invalid) []Option {
	last := 0
	for _, o := range was {
		if n, err := strconv.Atoi(strings.TrimPrefix(o.ID, "o")); err == nil {
			last = max(last, n)
		}
	}
	names, ids := map[string]bool{}, map[string]bool{}
	all, chosen := []Option{}, 0
	for i, o := range now {
		at := fmt.Sprintf("options[%d]", i)
		o.Name = strings.TrimSpace(o.Name)
		faults.CheckName(at+".name", o.Name, 60)
		if o.ID == "" {
			last++
			o.ID = "o" + strconv.Itoa(last)
		} else if !slices.ContainsFunc(was, func(old Option) bool { return old.ID == o.ID }) || ids[o.ID] {
			faults.Refuse(at+".id", "unknown", "This option does not exist, or stands here twice")
		}
		ids[o.ID] = true
		if !o.Archived {
			chosen++
			if name := strings.ToLower(o.Name); names[name] {
				faults.Refuse(at+".name", "taken", "Another option has this name")
			} else {
				names[name] = true
			}
		}
		all = append(all, o)
	}
	for _, o := range was {
		if !ids[o.ID] {
			o.Archived = true
			all = append(all, o)
		}
	}
	if chosen > mostOptions || len(all) > mostOptionsAll {
		faults.Refuse("options", "too_many", fmt.Sprintf("A field can have %d options", mostOptions))
	}
	return all
}

func checkField(name *string, kind string, was, now []Option) ([]byte, error) {
	var faults identity.Invalid
	*name = strings.TrimSpace(*name)
	faults.CheckName("name", *name, 60)
	if !HasOptions(kind) && len(now) > 0 {
		faults.Refuse("options", "invalid", "Only a field to choose from has options")
	}
	all := arrange(was, now, &faults)
	if faults != nil {
		return nil, faults
	}
	return json.Marshal(all)
}

// AddField defines a field for all projects of the workspace. None uses it yet.
func AddField(ctx context.Context, tx *db.Tx, by Actor, name, kind string, options []Option) (f gen.FieldsRow, err error) {
	f = gen.FieldsRow{Name: name, Kind: kind}
	if f.Options, err = checkField(&f.Name, kind, nil, options); err != nil {
		return f, err
	}
	if err := lock(ctx, tx, access.FieldsManage); err != nil {
		return f, err
	}
	all, err := tx.Fields(ctx)
	if err != nil {
		return f, err
	}
	used := 0
	for _, other := range all {
		if other.ArchivedAt == nil {
			used++
		}
	}
	if used >= mostFields {
		return f, identity.Invalid{{Field: "name", Code: "too_many", Message: fmt.Sprintf("A workspace can have %d fields. Archive one first", mostFields)}}
	}
	if f.ID, err = tx.AddField(ctx, gen.AddFieldParams{Name: f.Name, Kind: kind, Options: f.Options}); err != nil {
		return f, fieldDone(0, err)
	}
	return f, feed.Add(ctx, tx, by.Origin, feed.FieldChanged{Field: f.ID})
}

// FieldChange leaves unchanged what is nil. The kind of a field never changes, because its values would mean nothing.
type FieldChange struct {
	Name     *string
	Options  *[]Option
	Archived *bool
}

// ChangeField renames a field, changes its options, archives it or brings it back. No task is written.
func ChangeField(ctx context.Context, tx *db.Tx, by Actor, field uuid.UUID, c FieldChange) error {
	if err := lock(ctx, tx, access.FieldsManage); err != nil {
		return err
	}
	was, err := tx.FieldToChange(ctx, field)
	if err != nil {
		return db.Found(err)
	}
	var old []Option
	if err := json.Unmarshal(was.Options, &old); err != nil {
		return err
	}
	name, now, archived := was.Name, old, was.ArchivedAt != nil
	if c.Name != nil {
		name = *c.Name
	}
	if c.Options != nil {
		now = *c.Options
	}
	if c.Archived != nil {
		archived = *c.Archived
	}
	options, err := checkField(&name, was.Kind, old, now)
	if err != nil {
		return err
	}
	before, err := json.Marshal(old)
	if err != nil {
		return err
	}
	if name == was.Name && archived == (was.ArchivedAt != nil) && (string(options) == string(before) || len(old)+len(now) == 0) {
		return feed.ErrUnchanged
	}
	if err := fieldDone(tx.ChangeField(ctx, gen.ChangeFieldParams{ID: field, Name: name, Options: options, Archived: archived})); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, feed.FieldChanged{Field: field})
}
