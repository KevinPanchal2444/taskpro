// Package feed gives every change of a workspace a number and tells clients about it. Whoever has seen number 100
// has seen everything before it: numbers become visible in their order, because each change holds the counter of its
// workspace until it is committed.
package feed

import (
	"context"
	"encoding/json"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MaxEvents is the most that one answer contains.
const MaxEvents = 500

// Event is one change, as clients get it.
type Event struct {
	Seq       int64           `json:"seq"`
	Kind      string          `json:"kind"`
	At        time.Time       `json:"at"`
	ActorID   *uuid.UUID      `json:"actor_id"`
	Via       string          `json:"via"`
	ProjectID *uuid.UUID      `json:"project_id,omitempty"`
	TaskID    *uuid.UUID      `json:"task_id,omitempty"`
	PersonID  *uuid.UUID      `json:"person_id,omitempty"`
	SubjectID *uuid.UUID      `json:"subject_id,omitempty"`
	Version   *int32          `json:"version,omitempty"`
	Data      json.RawMessage `json:"data"`
}

// NewEvent is a change that has no number yet.
type NewEvent struct {
	Kind      string      `json:"kind"`
	Audience  string      `json:"audience"`
	ProjectID *uuid.UUID  `json:"project_id"`
	TaskID    *uuid.UUID  `json:"task_id"`
	PersonID  *uuid.UUID  `json:"person_id"`  // whom it concerns; the only reader if Audience is "person"
	SubjectID *uuid.UUID  `json:"subject_id"` // what it is about, if it is neither a task nor a project
	Version   *int32      `json:"subject_version"`
	Audit     bool        `json:"is_audit"`
	Via       string      `json:"via"`
	IP        *netip.Addr `json:"ip"`   // kept only in the audit log
	Data      any         `json:"data"` // may be nil
}

// Changes is what a client gets when it asks for everything after a number. Seq is where it goes on. It can be higher
// than the last event, because events that a person may not see are left out.
type Changes struct {
	Seq    int64   `json:"seq"`
	More   bool    `json:"more"`
	Events []Event `json:"events"`
}

// Add numbers events and writes them, in the name of app.user_id(). It belongs at the end of a transaction,
// because from here to the commit every other change of the workspace waits. It answers the number of the last event.
// A request can add at most 1,000 at a time.
func Add(ctx context.Context, tx pgx.Tx, workspace uuid.UUID, events ...NewEvent) (int64, error) {
	var seq int64
	err := tx.QueryRow(ctx, `
		with counter as materialized (
			select app.next_event_number($1, $2) as last_seq
		), added as (
			insert into events (workspace_id, seq, actor_id, kind, audience, project_id, task_id, person_id, subject_id, subject_version, is_audit, via, ip, data)
			select $1, c.last_seq - $2::int + e.place, app.user_id(), kind, audience, project_id, task_id, person_id, subject_id, subject_version, is_audit, via, case when is_audit then ip end, coalesce(data, '{}')
			from counter c, rows from (jsonb_to_recordset($3) as (kind text, audience text, project_id uuid, task_id uuid, person_id uuid, subject_id uuid,
				subject_version int, is_audit boolean, via text, ip inet, data jsonb)) with ordinality
				as e (kind, audience, project_id, task_id, person_id, subject_id, subject_version, is_audit, via, ip, data, place)
		)
		select last_seq from counter`, workspace, len(events), events).Scan(&seq)
	return seq, err
}

// Since answers the events after a number, as far as the person of the transaction may see them. If the workspace does
// not exist or the person is not in it, the error is pgx.ErrNoRows.
func Since(ctx context.Context, tx pgx.Tx, workspace uuid.UUID, since int64) (Changes, error) {
	// One statement, so that the newest number and the events describe the same moment. With two, a change between
	// them would be skipped for ever.
	rows, err := tx.Query(ctx, `
		select c.last_seq, e.seq, e.kind, e.created_at, e.actor_id, e.via, e.project_id, e.task_id, e.person_id, e.subject_id, e.subject_version, e.data
		from workspace_counters c left join lateral (
			select seq, kind, created_at, actor_id, via, project_id, task_id, person_id, subject_id, subject_version, data from events where workspace_id = c.workspace_id and seq > $2 order by seq limit $3
		) e on true
		where c.workspace_id = $1 order by e.seq`, workspace, since, MaxEvents)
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
			e.Seq, e.Kind, e.At, e.Via = *seq, *kind, *at, *via
			changes.Events = append(changes.Events, e)
		}
	}
	if err := rows.Err(); err != nil {
		return Changes{}, err
	}
	if changes.Seq < 0 { // not even the counter was visible
		return Changes{}, pgx.ErrNoRows
	}
	if len(changes.Events) == MaxEvents {
		changes.Seq, changes.More = changes.Events[MaxEvents-1].Seq, true
	}
	return changes, nil
}
