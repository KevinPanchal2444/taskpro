package exports

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

// The copy of one's own data is one JSON file. docs/admin/en/privacy.md says what is in it and what is not.

type copiedProfile struct {
	ID              uuid.UUID        `json:"id"`
	Name            string           `json:"name"`
	Email           string           `json:"email"`
	Language        string           `json:"language"`
	TimeZone        string           `json:"time_zone"`
	HasPicture      bool             `json:"has_picture"`
	IsInstanceAdmin bool             `json:"is_instance_admin"`
	Created         time.Time        `json:"created_at"`
	HasPassword     bool             `json:"has_password"`
	SecondStepSince *time.Time       `json:"second_step_since"`
	Providers       []copiedProvider `json:"providers"`
}

type copiedProvider struct {
	Name      string     `json:"name"`
	Subject   string     `json:"id_there"`
	Connected time.Time  `json:"connected_at"`
	LastUsed  *time.Time `json:"last_used_at"`
}

type copiedMembership struct {
	Workspace uuid.UUID  `json:"workspace_id"`
	Name      string     `json:"workspace,omitempty"` // only as long as the person is there
	Role      string     `json:"role"`
	OwnRole   string     `json:"custom_role,omitempty"`
	Joined    time.Time  `json:"joined_at"`
	Left      *time.Time `json:"left_at"`
}

type copiedSession struct {
	ID        uuid.UUID   `json:"id"`
	Kind      string      `json:"kind"`
	IP        *netip.Addr `json:"ip"`
	Browser   *string     `json:"user_agent"`
	Device    *string     `json:"device"`
	Created   time.Time   `json:"created_at"`
	LastSeen  time.Time   `json:"last_seen_at"`
	Confirmed time.Time   `json:"confirmed_at"`
	Expires   time.Time   `json:"expires_at"`
	Ended     *time.Time  `json:"ended_at"`
}

type copiedToken struct {
	ID        uuid.UUID  `json:"id"`
	Workspace uuid.UUID  `json:"workspace_id"`
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	Created   time.Time  `json:"created_at"`
	Expires   time.Time  `json:"expires_at"`
	LastUsed  *time.Time `json:"last_used_at"`
	Revoked   *time.Time `json:"revoked_at"`
}

type copiedEvent struct {
	ID      uuid.UUID   `json:"id"`
	At      time.Time   `json:"at"`
	Kind    string      `json:"kind"`
	IP      *netip.Addr `json:"ip"`
	Browser *string     `json:"user_agent"`
	ByOther bool        `json:"by_somebody_else"`
}

type copiedComment struct {
	Workspace uuid.UUID  `json:"workspace_id"`
	ID        uuid.UUID  `json:"id"`
	Task      string     `json:"task"`
	Body      string     `json:"body"`
	Created   time.Time  `json:"created_at"`
	Edited    *time.Time `json:"edited_at"`
}

type copiedTask struct {
	Workspace  uuid.UUID  `json:"workspace_id"`
	ID         uuid.UUID  `json:"id"`
	Key        string     `json:"key"`
	Title      string     `json:"title"`
	IsAuthor   bool       `json:"created_by_me"`
	IsAssignee bool       `json:"assigned_to_me"`
	Created    time.Time  `json:"created_at"`
	Completed  *time.Time `json:"completed_at"`
}

type copiedFile struct {
	Workspace uuid.UUID `json:"workspace_id"`
	ID        uuid.UUID `json:"id"`
	Task      string    `json:"task"`
	Name      string    `json:"name"`
	Type      string    `json:"content_type"`
	Bytes     int64     `json:"size_bytes"`
	Created   time.Time `json:"created_at"`
}

// CreateCopy queues a copy of everything that the server knows about the person themselves.
func CreateCopy(ctx context.Context, tx *db.Tx) error {
	if underway, err := tx.CopyUnderway(ctx); err != nil {
		return err
	} else if underway {
		return identity.Invalid{{Field: "kind", Code: "underway", Message: "A copy is being prepared already"}}
	}
	id, err := tx.AddCopy(ctx)
	if err != nil {
		return err
	}
	return tx.Queue(ctx, Run{Export: id})
}

// personal writes the lists one after the other, so that it needs little memory however much somebody has written.
func (r *run) personal(ctx context.Context, out io.Writer) error {
	me := r.who.User
	var is gen.CopiedPersonRow
	var providers []gen.CopiedProvidersRow
	var places []gen.CopiedMembershipsRow
	var sessions []gen.CopiedSessionsRow
	var tokens []gen.CopiedTokensRow
	err := r.DB.Auth(ctx, func(tx *db.Tx) (err error) {
		if is, err = tx.CopiedPerson(ctx, me); err != nil {
			return err
		}
		if providers, err = tx.CopiedProviders(ctx, me); err != nil {
			return err
		}
		if places, err = tx.CopiedMemberships(ctx, me); err != nil {
			return err
		}
		if sessions, err = tx.CopiedSessions(ctx, me); err != nil {
			return err
		}
		tokens, err = tx.CopiedTokens(ctx, me)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) { // the account has been deactivated or deleted
		return failure("no_permission")
	}
	if err != nil {
		return err
	}
	profile := copiedProfile{is.ID, is.Name, is.Email, is.Locale, is.Timezone, is.HasPicture, is.IsInstanceAdmin, is.CreatedAt.UTC(), is.HasPassword, utc(is.SecondStepSince), []copiedProvider{}}
	for _, p := range providers {
		profile.Providers = append(profile.Providers, copiedProvider{p.Name, p.Subject, p.CreatedAt.UTC(), utc(p.LastUsedAt)})
	}
	head, err := json.Marshal(struct {
		Format     string        `json:"format"`
		Version    int           `json:"version"`
		ExportedAt time.Time     `json:"exported_at"`
		Profile    copiedProfile `json:"profile"`
	}{"taskpro-person", 1, time.Now().UTC(), profile})
	if err != nil {
		return err
	}
	if _, err := out.Write(head[:len(head)-1]); err != nil { // the lists come before the last bracket
		return err
	}
	if err := list(out, "workspaces", func(add func(any) error) error {
		for _, m := range places {
			if err := add(copiedMembership{m.ID, m.Name, m.Role, m.RoleName, m.JoinedAt.UTC(), utc(m.RemovedAt)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := list(out, "sessions", func(add func(any) error) error {
		for _, s := range sessions {
			if err := add(copiedSession{s.ID, s.Kind, s.Ip, s.UserAgent, s.DeviceName, s.CreatedAt.UTC(), s.LastSeenAt.UTC(), s.ConfirmedAt.UTC(), s.ExpiresAt.UTC(), utc(s.EndedAt)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := list(out, "api_tokens", func(add func(any) error) error {
		for _, t := range tokens {
			if err := add(copiedToken{t.ID, t.WorkspaceID, t.Name, t.Scopes, t.CreatedAt.UTC(), t.ExpiresAt.UTC(), utc(t.LastUsedAt), utc(t.RevokedAt)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := list(out, "security_events", func(add func(any) error) error {
		return pages(ctx, r.Pause, uuid.Max, func(before uuid.UUID) (some []gen.SecurityEventsOfRow, err error) {
			err = r.DB.AuthQuery(ctx, func(q *gen.Queries) (err error) {
				some, err = q.SecurityEventsOf(ctx, gen.SecurityEventsOfParams{UserID: me, Before: before, Most: atOnce})
				return err
			})
			return some, err
		}, func(e gen.SecurityEventsOfRow) (uuid.UUID, error) {
			return e.ID, add(copiedEvent{e.ID, e.CreatedAt.UTC(), e.Kind, e.Ip, e.UserAgent, e.ByOther})
		})
	}); err != nil {
		return err
	}
	if err := list(out, "comments", func(add func(any) error) error {
		return eachOwn(ctx, r, places, func(tx *db.Tx, after uuid.UUID) ([]gen.OwnCommentsRow, error) {
			return tx.OwnComments(ctx, gen.OwnCommentsParams{After: after, Most: atOnce})
		}, func(w uuid.UUID, c gen.OwnCommentsRow) (uuid.UUID, error) {
			return c.ID, add(copiedComment{w, c.ID, c.Task, c.Body, c.CreatedAt.UTC(), utc(c.EditedAt)})
		})
	}); err != nil {
		return err
	}
	if err := list(out, "tasks", func(add func(any) error) error {
		return eachOwn(ctx, r, places, func(tx *db.Tx, after uuid.UUID) ([]gen.OwnTasksRow, error) {
			return tx.OwnTasks(ctx, gen.OwnTasksParams{After: after, Most: atOnce})
		}, func(w uuid.UUID, t gen.OwnTasksRow) (uuid.UUID, error) {
			return t.ID, add(copiedTask{w, t.ID, t.Key, t.Title, t.IsAuthor, t.IsAssignee, t.CreatedAt.UTC(), utc(t.CompletedAt)})
		})
	}); err != nil {
		return err
	}
	if err := list(out, "files", func(add func(any) error) error {
		return eachOwn(ctx, r, places, func(tx *db.Tx, after uuid.UUID) ([]gen.OwnFilesRow, error) {
			return tx.OwnFiles(ctx, gen.OwnFilesParams{After: after, Most: atOnce})
		}, func(w uuid.UUID, f gen.OwnFilesRow) (uuid.UUID, error) {
			return f.ID, add(copiedFile{w, f.ID, f.Task, f.Name, f.ContentType, f.SizeBytes, f.CreatedAt.UTC()})
		})
	}); err != nil {
		return err
	}
	_, err = io.WriteString(out, "\n}\n")
	return err
}

func utc(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	return new(at.UTC())
}

// list writes one more member of the JSON object, with one line for each entry.
func list(out io.Writer, name string, all func(add func(any) error) error) error {
	if _, err := io.WriteString(out, ",\n\""+name+"\": ["); err != nil {
		return err
	}
	between := "\n"
	if err := all(func(one any) error {
		if _, err := io.WriteString(out, between); err != nil {
			return err
		}
		between = ","
		return encoder(out).Encode(one)
	}); err != nil {
		return err
	}
	_, err := io.WriteString(out, "]")
	return err
}

// pages asks for one part after the other. do answers the id after which the next one begins.
func pages[T any](ctx context.Context, pause time.Duration, from uuid.UUID, ask func(uuid.UUID) ([]T, error), do func(T) (uuid.UUID, error)) error {
	for {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(pause):
		}
		some, err := ask(from)
		if err != nil {
			return err
		}
		for _, one := range some {
			if from, err = do(one); err != nil {
				return err
			}
		}
		if len(some) < atOnce {
			return nil
		}
	}
}

// eachOwn goes through the workspaces of the person, with their rights at that moment.
func eachOwn[T any](ctx context.Context, r *run, places []gen.CopiedMembershipsRow, ask func(*db.Tx, uuid.UUID) ([]T, error), do func(uuid.UUID, T) (uuid.UUID, error)) error {
	for _, w := range places {
		if !w.IsThere {
			continue
		}
		err := pages(ctx, r.Pause, uuid.Nil, func(after uuid.UUID) (some []T, err error) {
			err = r.DB.Read(ctx, db.Who{User: r.who.User, Workspace: w.ID}, func(tx *db.Tx) (err error) {
				if err = tx.May(ctx, access.WorkspaceRead, uuid.Nil); err != nil {
					return err
				}
				some, err = ask(tx, after)
				return err
			})
			return some, err
		}, func(one T) (uuid.UUID, error) { return do(w.ID, one) })
		if errors.Is(err, access.ErrForbidden) || errors.Is(err, access.ErrHidden) {
			continue // the person has just left it
		}
		if err != nil {
			return err
		}
	}
	return nil
}
