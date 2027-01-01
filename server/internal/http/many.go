package http

import (
	"context"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

// changeTasks changes all of the tasks or none. tasks asks for the permission in each of their projects.
func (s *Server) changeTasks(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Tasks []struct {
			ID      uuid.UUID `json:"id"`
			Version int32     `json:"version,omitempty" minimum:"1" doc:"With it the task is left out if it is gone or has another version by now. Without it nothing is changed if one is gone"`
		} `json:"tasks" minItems:"1" maxItems:"200"`
		Changes *struct {
			SharedFields
			LabelsRemove []uuid.UUID `json:"labels_remove,omitempty" maxItems:"50" doc:"Ids of labels that are taken away"`
		} `json:"changes,omitempty" doc:"The same for all of them. Send one of changes, transfer and in_bin"`
		Transfer *transferTo `json:"transfer,omitempty" doc:"Moves them to another project"`
		InBin    *bool       `json:"in_bin,omitempty" doc:"true puts them into the bin with everything below them, false takes them out again"`
	}
}) (*taskList, error) {
	sent := 0
	for _, is := range []bool{in.Body.Changes != nil, in.Body.Transfer != nil, in.Body.InBin != nil} {
		if is {
			sent++
		}
	}
	if sent != 1 {
		return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"changes", "required", "Send one of changes, transfer and in_bin"}}}
	}
	many := make([]tasks.One, len(in.Body.Tasks))
	for i, one := range in.Body.Tasks {
		many[i] = tasks.One(one)
	}
	var ids []uuid.UUID
	var events []feed.Kind
	var err error
	switch {
	case in.Body.Changes != nil:
		var c tasks.Change
		if c, err = (TaskFields{SharedFields: in.Body.Changes.SharedFields}).change(); err != nil {
			return nil, err
		}
		c.RemoveLabels = in.Body.Changes.LabelsRemove
		ids, events, err = tasks.ChangeMany(ctx, tx, many, c)
	case in.Body.Transfer != nil:
		ids, events, err = tasks.Transfer(ctx, tx, many, in.Body.Transfer.destination())
	case *in.Body.InBin:
		ids, events, err = tasks.DeleteMany(ctx, tx, many)
	default:
		ids, events, err = tasks.RestoreMany(ctx, tx, many)
	}
	if err != nil {
		return nil, err
	}
	var out taskList
	if out.Body.Items, err = taskItems(ctx, tx, ids); err != nil {
		return nil, err
	}
	if len(events) == 0 {
		if out.Body.Seq, err = tx.NewestNumber(ctx); err != nil {
			return nil, err
		}
		return &out, feed.ErrUnchanged
	}
	from := s.sentFrom(ctx)
	from.Many = len(many) > 1
	err = feed.Add(ctx, tx, from, events...) // after everything has been read, as in showChanged
	out.Body.Seq = tx.NewestEvent
	return &out, err
}
