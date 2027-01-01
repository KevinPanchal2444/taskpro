package http

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

func (s *Server) auditEndpoint() { read(s, "/audit", access.AuditRead, auditLog) }

type auditList struct {
	Body List[auditEntry]
}

type auditEntry struct {
	Seq     int64           `json:"seq" doc:"Every later entry has a higher number. A copy in another system goes on after the highest one that it has"`
	At      time.Time       `json:"at"`
	Kind    string          `json:"kind"`
	Via     string          `json:"via" enum:"web,app,token,import,system"`
	Address string          `json:"address" doc:"From which address of the internet it came. Empty: from the server itself, or it is so old that the address was deleted"`
	Actor   *auditPerson    `json:"actor" doc:"Who did it; null: the server itself"`
	Person  *auditPerson    `json:"person" doc:"Whom it concerns"`
	Project *auditProject   `json:"project"`
	Task    *uuid.UUID      `json:"task_id" nullable:"true"`
	Subject *uuid.UUID      `json:"subject_id" nullable:"true" doc:"The invitation, role, webhook, token, import or export"`
	Data    json.RawMessage `json:"data" doc:"As in the event of this kind"`
}

func (*auditEntry) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return orNull(s, "actor", "person", "project")
}

type auditPerson struct {
	ID   uuid.UUID `json:"id"`
	Name *string   `json:"name" doc:"null: this person never belonged to the workspace"`
}

type auditProject struct {
	ID   uuid.UUID `json:"id"`
	Key  *string   `json:"key" doc:"null: the person who asks cannot see this project, or it is gone"`
	Name *string   `json:"name"`
}

func auditLog(ctx context.Context, tx *db.Tx, in *struct {
	Page
	Person string    `query:"person" format:"uuid" doc:"Only what this person did, and what concerns them"`
	Kind   string    `query:"kind" maxLength:"50" doc:"One kind, such as member.removed, or all that begin with a word, such as member"`
	Since  time.Time `query:"since" doc:"Not before this moment"`
	Until  time.Time `query:"until" doc:"Before this moment"`
}) (*auditList, error) {
	ask := gen.AuditLogParams{Before: math.MaxInt64, Kind: in.Kind, Most: in.Limit}
	if in.Cursor != "" {
		var err error
		if ask.Before, err = strconv.ParseInt(in.Cursor, 10, 64); err != nil {
			return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"cursor", "invalid", "This is not a cursor from this list"}}}
		}
	}
	if in.Person != "" {
		person, err := uuid.Parse(in.Person)
		if err != nil {
			return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"person", "invalid", "This is not an id"}}}
		}
		ask.Person = &person
	}
	if !in.Since.IsZero() {
		ask.Since = &in.Since
	}
	if !in.Until.IsZero() {
		ask.Until = &in.Until
	}
	rows, err := tx.AuditLog(ctx, ask)
	if err != nil {
		return nil, err
	}
	person := func(id *uuid.UUID, name *string) *auditPerson {
		if id == nil {
			return nil
		}
		return &auditPerson{*id, name}
	}
	var out auditList
	for _, r := range rows {
		e := auditEntry{r.Seq, r.CreatedAt.UTC(), r.Kind, r.Via, r.Address, person(r.ActorID, r.Actor), person(r.PersonID, r.Person), nil, r.TaskID, r.SubjectID, r.Data}
		if r.ProjectID != nil {
			e.Project = &auditProject{*r.ProjectID, r.ProjectKey, r.Project}
		}
		out.Body.Items = append(out.Body.Items, e)
	}
	if len(rows) == int(in.Limit) {
		out.Body.NextCursor = new(strconv.FormatInt(rows[len(rows)-1].Seq, 10)) // perhaps the next page is empty
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}
