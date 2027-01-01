// Package feed gives every change of a workspace a number and tells clients about it. Whoever has seen number 100
// has seen everything before it: numbers become visible in their order, because each change holds the counter of its
// workspace until it is committed.
package feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// MaxEvents is the most that one answer contains.
const MaxEvents = 500

const maxNumbers = 1000 // that the database gives at once

// ErrUnchanged is for a change that finds everything as it should become. It is taken back, needs no event, and is a success.
var ErrUnchanged = errors.New("nothing to change")

// Event is one change, as clients get it.
type Event struct {
	Seq       int64           `json:"seq"`
	Kind      string          `json:"kind"`
	At        time.Time       `json:"at"`
	ActorID   *uuid.UUID      `json:"actor_id" nullable:"true"`
	Via       string          `json:"via"`
	ProjectID *uuid.UUID      `json:"project_id" nullable:"true"`
	TaskID    *uuid.UUID      `json:"task_id" nullable:"true"`
	PersonID  *uuid.UUID      `json:"person_id" nullable:"true"`
	SubjectID *uuid.UUID      `json:"subject_id" nullable:"true"`
	Version   *int32          `json:"version"`
	Data      json.RawMessage `json:"data"`
}

// Origin says for which workspace an event is written, and where the change came from.
type Origin struct {
	Workspace uuid.UUID
	Via       string     // web, app, token, import or system
	IP        netip.Addr // kept only in the audit log; empty for jobs
	Many      bool       // one request changed many tasks: nobody hears of each of them
}

// row is an event as the database takes it. Only the types in events.go make one.
type row struct {
	Kind      string      `json:"kind"`
	Audience  string      `json:"audience"`
	ProjectID *uuid.UUID  `json:"project_id"`
	TaskID    *uuid.UUID  `json:"task_id"`
	PersonID  *uuid.UUID  `json:"person_id"`  // whom it concerns; the only reader if Audience is "person"
	SubjectID *uuid.UUID  `json:"subject_id"` // what it is about, if it is neither a task nor a project
	Version   *int32      `json:"subject_version"`
	Audit     bool        `json:"is_audit"`
	Via       string      `json:"via"`
	IP        *netip.Addr `json:"ip"`
	Data      any         `json:"data"` // may be nil
	Tells     bool        `json:"-"`    // somebody may have to be told, so the job fan_out looks at it
	Mentioned []uuid.UUID `json:"-"`
}

// Changes is what a client gets when it asks for everything after a number. Seq is where it goes on. It can be higher
// than the last event, because events that a person may not see are left out.
type Changes struct {
	Seq    int64   `json:"seq" doc:"Ask for what comes after this number next. It can be higher than that of the last event"`
	More   bool    `json:"more" doc:"There are more events than fit into one answer"`
	Events []Event `json:"events"`
	Newest int64   `json:"-"` // of the workspace, also if there are more
}

// FanOut is the job that finds out who has to be told of some events, and tells them.
type FanOut struct {
	Workspace uuid.UUID   `json:"workspace"`
	First     int64       `json:"first"` // numbers of the events
	Last      int64       `json:"last"`
	Mentioned []uuid.UUID `json:"mentioned,omitempty"` // in the text that one of them is about
	Many      bool        `json:"many,omitempty"`
}

func (FanOut) Kind() string  { return "fan_out" }
func (FanOut) Queue() string { return "default" }
func (FanOut) Priority() int { return 1 }

// Add numbers events and writes them, in the name of app.user_id(). It belongs at the end of a transaction,
// because from here to the commit every other change of the workspace waits.
func Add(ctx context.Context, tx *db.Tx, from Origin, events ...Kind) error {
	rows := make([]row, len(events))
	job := FanOut{Workspace: from.Workspace, Many: from.Many}
	tells := false
	for i, event := range events {
		rows[i] = event.row()
		rows[i].Via = from.Via
		if from.IP.IsValid() {
			rows[i].IP = &from.IP
		}
		tells = tells || rows[i].Tells
		job.Mentioned = append(job.Mentioned, rows[i].Mentioned...)
	}
	for some := range slices.Chunk(rows, maxNumbers) {
		seq, hasWebhooks, err := insert(ctx, tx, from.Workspace, some...)
		if err != nil {
			return err
		}
		tx.NewestEvent = seq
		if hasWebhooks || some[0].Kind == (WebhookTested{}).row().Kind { // one can be tried before it is switched on
			if err := tx.NoteDeliveries(ctx, gen.NoteDeliveriesParams{WorkspaceID: from.Workspace, First: seq - int64(len(some)) + 1, Last: seq}); err != nil {
				return err
			}
		}
	}
	if !tells {
		return nil
	}
	job.First, job.Last = tx.NewestEvent-int64(len(rows))+1, tx.NewestEvent
	return tx.Queue(ctx, job)
}

// insert answers the number of the last event, and whether a webhook of the workspace may have to be told.
func insert(ctx context.Context, tx gen.DBTX, workspace uuid.UUID, events ...row) (seq int64, hasWebhooks bool, err error) {
	err = tx.QueryRow(ctx, `-- name: AddEvents
		with counter as materialized (
			select app.next_event_number($1, $2) as last_seq
		), added as (
			insert into events (workspace_id, seq, actor_id, kind, audience, project_id, task_id, person_id, subject_id, subject_version, is_audit, via, ip, data)
			select $1, c.last_seq - $2::int + e.place, app.user_id(), kind, audience, project_id, task_id, person_id, subject_id, subject_version, is_audit, via, case when is_audit then ip end, coalesce(data, '{}')
			from counter c, rows from (jsonb_to_recordset($3) as (kind text, audience text, project_id uuid, task_id uuid, person_id uuid, subject_id uuid,
				subject_version int, is_audit boolean, via text, ip inet, data jsonb)) with ordinality
				as e (kind, audience, project_id, task_id, person_id, subject_id, subject_version, is_audit, via, ip, data, place)
		)
		select last_seq, app.has_webhooks($1) from counter`, workspace, len(events), events).Scan(&seq, &hasWebhooks)
	return seq, hasWebhooks, err
}

// Since answers the events after a number, as far as the person of the transaction may see them. If the workspace does
// not exist or the person is not in it, the error is pgx.ErrNoRows. If more than maxBehind events are missing, none is read
// and the answer has only the newest number: whoever calls must notice that and say that everything must be loaded again.
func Since(ctx context.Context, tx gen.DBTX, workspace uuid.UUID, since, maxBehind int64) (Changes, error) {
	// One statement, so that the newest number and the events describe the same moment. With two, a change between
	// them would be skipped for ever.
	rows, err := tx.Query(ctx, `-- name: EventsSince
		select c.last_seq, e.seq, e.kind, e.created_at, e.actor_id, e.via, e.project_id, e.task_id, e.person_id, e.subject_id, e.subject_version, e.data
		from workspace_counters c left join lateral (
			select seq, kind, created_at, actor_id, via, project_id, task_id, person_id, subject_id, subject_version, app.data_to_show(project_id, data) as data from events where workspace_id = c.workspace_id and seq > $2 and c.last_seq - $2 <= $4 order by seq limit $3
		) e on true
		where c.workspace_id = $1 order by e.seq`, workspace, since, MaxEvents, maxBehind)
	if err != nil {
		return Changes{}, err
	}
	defer rows.Close()
	changes := Changes{Seq: -1, Events: []Event{}}
	for rows.Next() {
		var newest int64
		var seq *int64
		var kind, via *string
		var at *time.Time
		var e Event
		if err := rows.Scan(&newest, &seq, &kind, &at, &e.ActorID, &via, &e.ProjectID, &e.TaskID, &e.PersonID, &e.SubjectID, &e.Version, &e.Data); err != nil {
			return Changes{}, err
		}
		changes.Seq = newest
		if seq != nil {
			e.Seq, e.Kind, e.At, e.Via = *seq, *kind, at.UTC(), *via
			changes.Events = append(changes.Events, e)
		}
	}
	if err := rows.Err(); err != nil {
		return Changes{}, err
	}
	if changes.Seq < 0 { // not even the counter was visible
		return Changes{}, pgx.ErrNoRows
	}
	changes.Newest = changes.Seq
	if len(changes.Events) == MaxEvents {
		changes.Seq, changes.More = changes.Events[MaxEvents-1].Seq, true
	}
	return changes, nil
}
