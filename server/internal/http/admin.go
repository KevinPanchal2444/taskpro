package http

import (
	"bytes"
	"context"
	"encoding/base64"
	bits "encoding/binary"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/jobs"
)

// What an instance administrator sees and changes. Nothing here shows what is inside a workspace.
func (s *Server) adminEndpoints() {
	const admin = "/api/v1/admin"
	account(s, "GET", admin+"/settings", access.Instance, s.instanceSettings)
	account(s, "PATCH", admin+"/settings", access.Instance, s.changeInstanceSettings)
	account(s, "GET", admin+"/people", access.Instance, s.accountsOfAll)
	account(s, "PATCH", admin+"/people/{id}", access.Instance, s.changeAccount)
	account(s, "DELETE", admin+"/people/{id}", access.Instance, s.deleteAccountOf)
	account(s, "POST", admin+"/people/{id}/end-sessions", access.Instance, func(ctx context.Context, in *givenID) (*struct{}, error) {
		client, session := s.from(ctx)
		return nil, s.Accounts.EndSessionsOf(ctx, client, session, in.ID)
	})
	account(s, "POST", admin+"/people/{id}/reset-totp", access.Instance, func(ctx context.Context, in *givenID) (*struct{}, error) {
		client, session := s.from(ctx)
		return nil, s.Accounts.ResetSecondStepOf(ctx, client, session, in.ID)
	})
	account(s, "GET", admin+"/security-events", access.Instance, s.securityLog)
	account(s, "GET", admin+"/workspaces", access.Instance, s.workspacesOfAll)
	account(s, "POST", admin+"/workspaces/{id}/restore", access.Instance, func(ctx context.Context, in *givenID) (*struct{}, error) {
		client, session := s.from(ctx)
		return nil, s.Accounts.RestoreWorkspace(ctx, client, session, in.ID)
	})
	account(s, "PUT", admin+"/workspaces/{id}/owners/{user_id}", access.Instance, func(ctx context.Context, in *struct {
		ID   uuid.UUID `path:"id"`
		User uuid.UUID `path:"user_id"`
	}) (*struct{}, error) {
		client, session := s.from(ctx)
		return nil, s.Accounts.NameOwner(ctx, client, session, in.ID, in.User)
	})
	account(s, "GET", admin+"/jobs", access.Instance, s.jobs)
	account(s, "POST", admin+"/jobs/{id}/retry", access.Instance, func(ctx context.Context, in *struct {
		ID int64 `path:"id"`
	}) (*struct{}, error) {
		return nil, s.DB.Work(ctx, func(tx *db.Tx) error { return tx.RetryJob(ctx, in.ID) })
	})
	account(s, "GET", admin+"/status", access.Instance, s.status)
	account(s, "POST", admin+"/test-mail", access.Instance, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		if !s.Mails {
			return nil, Fault{Code: Conflict, Detail: "There is no mail server. Set TASKPRO_SMTP_URL and TASKPRO_MAIL_FROM first"}
		}
		_, session := s.from(ctx)
		return nil, s.Accounts.TestMail(ctx, session.UserID)
	})
}

type instanceSettings struct {
	Body struct {
		Name                 string `json:"name" doc:"What people see at the sign-in"`
		WhoCreatesWorkspaces string `json:"who_creates_workspaces" enum:"admins,everyone"`
		SecurityLogDays      int32  `json:"security_log_days" doc:"How long sign-ins and the addresses in audit logs are kept"`
		MinPasswordLength    int32  `json:"min_password_length" doc:"Holds for new passwords"`
		PasswordSignIn       bool   `json:"password_sign_in" doc:"False: a password lets in only instance administrators"`
		TotpRequired         bool   `json:"totp_required" doc:"Whoever signs in with a password needs a second step too, and sets one up the next time"`
		WithoutProvider      int64  `json:"people_without_provider" doc:"How many people could not sign in any more without passwords"`
		WithoutSecondStep    int64  `json:"people_without_second_step" doc:"How many people with a password have none yet"`
	}
}

func (s *Server) instanceSettings(ctx context.Context, _ *struct{}) (*instanceSettings, error) {
	is, without, err := s.Accounts.InstanceSettings(ctx)
	var out instanceSettings
	b := &out.Body
	b.Name, b.WhoCreatesWorkspaces, b.SecurityLogDays, b.MinPasswordLength = is.Name, is.WhoCreatesWorkspaces, is.SecurityLogDays, is.MinPasswordLength
	b.PasswordSignIn, b.TotpRequired, b.WithoutProvider, b.WithoutSecondStep = is.PasswordSignIn, is.TotpRequired, without.Provider, without.SecondStep
	return &out, err
}

func (s *Server) changeInstanceSettings(ctx context.Context, in *struct {
	Body struct {
		Name                 sent[string] `json:"name,omitzero"`
		WhoCreatesWorkspaces sent[string] `json:"who_creates_workspaces,omitzero"`
		SecurityLogDays      sent[int32]  `json:"security_log_days,omitzero"`
		MinPasswordLength    sent[int32]  `json:"min_password_length,omitzero"`
		PasswordSignIn       sent[bool]   `json:"password_sign_in,omitzero"`
		TotpRequired         sent[bool]   `json:"totp_required,omitzero"`
	}
}) (*struct{}, error) {
	b := in.Body
	if err := notEmpty(map[string]bool{"name": b.Name.null(), "who_creates_workspaces": b.WhoCreatesWorkspaces.null(), "security_log_days": b.SecurityLogDays.null(),
		"min_password_length": b.MinPasswordLength.null(), "password_sign_in": b.PasswordSignIn.null(), "totp_required": b.TotpRequired.null()}); err != nil {
		return nil, err
	}
	client, session := s.from(ctx)
	return nil, s.Accounts.ChangeInstanceSettings(ctx, client, session, func(is *identity.InstanceSettings) {
		set(&is.Name, b.Name)
		set(&is.WhoCreatesWorkspaces, b.WhoCreatesWorkspaces)
		set(&is.SecurityLogDays, b.SecurityLogDays)
		set(&is.MinPasswordLength, b.MinPasswordLength)
		set(&is.PasswordSignIn, b.PasswordSignIn)
		set(&is.TotpRequired, b.TotpRequired)
	})
}

// SearchedPage is a page of a list by name.
type SearchedPage struct {
	Page
	Words string `query:"q" maxLength:"100" doc:"A part of the name; for people also of the address"`
}

// The cursor of a list by name is the last id and the name that stood there. Somebody may have another name when the next
// page is asked for, or be gone.
func (p SearchedPage) last() (after identity.After, err error) {
	if p.Cursor == "" {
		return after, nil
	}
	id, name, _ := strings.Cut(p.Cursor, ".")
	read, err := base64.RawURLEncoding.DecodeString(name)
	parsed, wrong := uuid.Parse(id)
	if err != nil || wrong != nil || len(read) == 0 || !utf8.Valid(read) || bytes.IndexByte(read, 0) >= 0 {
		return after, Fault{Code: ValidationFailed, Fields: []FieldFault{{"cursor", "invalid", "This is not a cursor from this list"}}}
	}
	return identity.After{ID: &parsed, Name: string(read)}, nil
}

func (p SearchedPage) nextAfter(rows int, id uuid.UUID, name string) *string {
	if rows < int(p.Limit) {
		return nil
	}
	return new(id.String() + "." + base64.RawURLEncoding.EncodeToString([]byte(name))) // perhaps the next page is empty
}

type accountList struct {
	Body List[accountItem]
}

type accountItem struct {
	ID              uuid.UUID   `json:"id"`
	Name            string      `json:"name"`
	Email           string      `json:"email"`
	IsInstanceAdmin bool        `json:"is_instance_admin"`
	CreatedAt       time.Time   `json:"created_at"`
	DeactivatedAt   *time.Time  `json:"deactivated_at" doc:"null: active"`
	LastUsedAt      *time.Time  `json:"last_used_at" doc:"null: not in the last 30 days"`
	HasPassword     bool        `json:"has_password"`
	HasSecondStep   bool        `json:"has_second_step"`
	OnlyOwnerOf     []ownedItem `json:"only_owner_of" doc:"Workspaces that would have no active owner without this person"`
}

// ownedItem is a workspace that has no other active owner.
type ownedItem struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Alone bool      `json:"alone" doc:"Nobody else is there, so the workspace is deleted with the account"`
}

func (s *Server) accountsOfAll(ctx context.Context, in *struct{ SearchedPage }) (*accountList, error) {
	after, err := in.last()
	if err != nil {
		return nil, err
	}
	rows, err := s.Accounts.People(ctx, in.Words, after, in.Limit)
	if err != nil {
		return nil, err
	}
	var out accountList
	for _, r := range rows {
		item := accountItem{ID: r.ID, Name: r.Name, Email: r.Email, IsInstanceAdmin: r.IsInstanceAdmin, CreatedAt: r.CreatedAt.UTC(), DeactivatedAt: inUTC(r.DeactivatedAt),
			HasPassword: r.HasPassword, HasSecondStep: r.HasSecondStep}
		if r.LastUsedAt.Valid {
			item.LastUsedAt = inUTC(&r.LastUsedAt.Time)
		}
		if err := json.Unmarshal(r.OnlyOwnerOf, &item.OnlyOwnerOf); err != nil {
			return nil, err
		}
		out.Body.Items = append(out.Body.Items, item)
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.nextAfter(len(rows), rows[len(rows)-1].ID, rows[len(rows)-1].Name)
	}
	return &out, nil
}

func (s *Server) changeAccount(ctx context.Context, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Active       sent[bool]  `json:"active,omitzero" doc:"False ends all sessions, API tokens and mailed links, and takes the right of an instance administrator"`
		Admin        sent[bool]  `json:"is_instance_admin,omitzero"`
		WithoutOwner []uuid.UUID `json:"without_owner,omitempty" maxItems:"1000" doc:"Workspaces that may have no active owner from now on, as in only_owner_of"`
	}
}) (*struct{}, error) {
	b := in.Body
	if err := notEmpty(map[string]bool{"active": b.Active.null(), "is_instance_admin": b.Admin.null()}); err != nil {
		return nil, err
	}
	client, session := s.from(ctx)
	return nil, s.Accounts.ChangePerson(ctx, client, session, in.ID, identity.PersonChange{Active: b.Active.Value, Admin: b.Admin.Value, WithoutOwner: b.WithoutOwner})
}

func (s *Server) deleteAccountOf(ctx context.Context, in *struct {
	ID         uuid.UUID `path:"id"`
	Workspaces []string  `query:"workspaces" doc:"Ids of the workspaces that go with the account, because nobody else is there: those of only_owner_of with alone"`
}) (*struct{}, error) {
	known := make([]uuid.UUID, len(in.Workspaces))
	for i, text := range in.Workspaces {
		id, err := uuid.Parse(text)
		if err != nil {
			return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"workspaces", "invalid", "This is not an id"}}}
		}
		known[i] = id
	}
	client, session := s.from(ctx)
	return nil, s.Accounts.DeletePerson(ctx, client, session, in.ID, known)
}

type securityLog struct {
	Body List[securityEntry]
}

type securityEntry struct {
	ID      uuid.UUID       `json:"id"`
	At      time.Time       `json:"at"`
	Kind    string          `json:"kind" doc:"Such as sign_in, sign_in_failed, settings_changed. New kinds can be added"`
	Person  *securityPerson `json:"person" doc:"Whose account it is; null: nobody has the address that was entered, or the account is gone"`
	Actor   *securityPerson `json:"actor" doc:"Only if it was somebody else, such as an administrator"`
	Device  string          `json:"device"`
	IP      string          `json:"ip"`
	Changes json.RawMessage `json:"changes" doc:"Only for settings_changed: each setting with its old and new value"`
}

func (*securityEntry) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return orNull(s, "person", "actor")
}

type securityPerson struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func (s *Server) securityLog(ctx context.Context, in *struct {
	Page
	Person string    `query:"person" format:"uuid" doc:"Only the account of this person"`
	Since  time.Time `query:"since" doc:"Not before this moment"`
	Until  time.Time `query:"until" doc:"Before this moment"`
}) (*securityLog, error) {
	before, err := in.after(uuid.Max)
	if err != nil {
		return nil, err
	}
	ask := gen.SecurityLogParams{Before: before, Most: in.Limit}
	if in.Person != "" {
		person, err := uuid.Parse(in.Person)
		if err != nil {
			return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"person", "invalid", "This is not an id"}}}
		}
		ask.Person = &person
	}
	if !in.Since.IsZero() {
		ask.Since = pgtype.Timestamptz{Time: in.Since, Valid: true}
		ask.NotBefore = firstID(in.Since.Add(-24 * time.Hour)) // otherwise the whole log would be read for few entries
	}
	if !in.Until.IsZero() {
		ask.Until = pgtype.Timestamptz{Time: in.Until, Valid: true}
		if in.Cursor == "" { // the same for later ones. The clock of the database may differ
			ask.Before = firstID(in.Until.Add(24 * time.Hour))
		}
	}
	rows, err := s.Accounts.SecurityLog(ctx, ask)
	if err != nil {
		return nil, err
	}
	person := func(id *uuid.UUID, name *string) *securityPerson {
		if id == nil || name == nil {
			return nil
		}
		return &securityPerson{*id, *name}
	}
	var out securityLog
	for _, r := range rows {
		e := securityEntry{ID: r.ID, At: r.CreatedAt.UTC(), Kind: r.Kind, Person: person(r.UserID, r.Person), Changes: r.Changes}
		if !same(r.ActorID, r.UserID) {
			e.Actor = person(r.ActorID, r.Actor)
		}
		if r.UserAgent != nil {
			e.Device = identity.Device(*r.UserAgent)
		}
		if r.Ip != nil {
			e.IP = r.Ip.String()
		}
		out.Body.Items = append(out.Body.Items, e)
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.next(len(rows), rows[len(rows)-1].ID)
	}
	return &out, nil
}

// firstID is lower than every id that the database makes from a moment on, because those of version 7 begin with the time.
func firstID(at time.Time) (id uuid.UUID) {
	bits.BigEndian.PutUint64(id[:], uint64(max(at.UnixMilli(), 0))<<16) // #nosec G115 -- not negative
	return id
}

type workspaceList struct {
	Body List[workspaceSummary]
}

type workspaceSummary struct {
	ID              uuid.UUID        `json:"id"`
	Name            string           `json:"name"`
	Slug            string           `json:"slug"`
	CreatedAt       time.Time        `json:"created_at"`
	DeletedAt       *time.Time       `json:"deleted_at" doc:"null: in use"`
	RestorableUntil *time.Time       `json:"restorable_until" doc:"Only if it is deleted and somebody is still in it"`
	People          int64            `json:"people"`
	Tasks           int64            `json:"tasks"`
	FileBytes       int64            `json:"file_bytes"`
	Owners          []workspaceOwner `json:"owners"`
	Candidates      []ownerCandidate `json:"candidates" doc:"Whom you can make the owner. Empty as long as there is an active owner; at most 100, admins first"`
}

type workspaceOwner struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Email  string    `json:"email"`
	Active bool      `json:"active"`
}

type ownerCandidate struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
	Role  string    `json:"role"`
}

func (s *Server) workspacesOfAll(ctx context.Context, in *struct{ SearchedPage }) (*workspaceList, error) {
	after, err := in.last()
	if err != nil {
		return nil, err
	}
	_, session := s.from(ctx)
	rows, sizes, err := s.Accounts.Workspaces(ctx, session, in.Words, after, in.Limit)
	if err != nil {
		return nil, err
	}
	var out workspaceList
	for _, r := range rows {
		size := sizes[r.ID]
		item := workspaceSummary{ID: r.ID, Name: r.Name, Slug: r.Slug, CreatedAt: r.CreatedAt.UTC(), DeletedAt: inUTC(r.DeletedAt), People: size.People, Tasks: size.Tasks, FileBytes: size.FileBytes}
		if r.DeletedAt != nil && size.People > 0 {
			item.RestorableUntil = new(r.DeletedAt.UTC().AddDate(0, 0, 30))
		}
		if err := json.Unmarshal(r.Owners, &item.Owners); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(r.Candidates, &item.Candidates); err != nil {
			return nil, err
		}
		out.Body.Items = append(out.Body.Items, item)
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.nextAfter(len(rows), rows[len(rows)-1].ID, rows[len(rows)-1].Name)
	}
	return &out, nil
}

type jobList struct {
	Body List[jobItem]
}

type jobItem struct {
	ID         int64      `json:"id"`
	Kind       string     `json:"kind" doc:"Such as send_mail, run_import. New kinds can be added"`
	Mail       string     `json:"mail" doc:"Only for send_mail: which one, such as reset_password"`
	State      string     `json:"state" enum:"available,pending,retryable,running,scheduled,cancelled,discarded" doc:"cancelled and discarded: it has failed for good"`
	Attempts   int32      `json:"attempts"`
	CreatedAt  time.Time  `json:"created_at"`
	NextAt     time.Time  `json:"next_at" doc:"When it runs next, if it waits"`
	FinishedAt *time.Time `json:"finished_at" doc:"null: it has not ended"`
	Fault      string     `json:"fault" doc:"Why the last attempt did not succeed. Empty: there was none"`
}

func (s *Server) jobs(ctx context.Context, in *struct {
	Page
	State string `query:"state" enum:"waiting,failed" default:"failed" doc:"Failed ones are kept for 7 days"`
	Kind  string `query:"kind" maxLength:"50"`
}) (*jobList, error) {
	ask := gen.JobsOfInstanceParams{Before: math.MaxInt64, Kind: in.Kind, Failed: in.State == "failed", Most: in.Limit}
	if in.Cursor != "" {
		var err error
		if ask.Before, err = strconv.ParseInt(in.Cursor, 10, 64); err != nil {
			return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"cursor", "invalid", "This is not a cursor from this list"}}}
		}
	}
	rows, err := s.Accounts.Jobs(ctx, ask)
	if err != nil {
		return nil, err
	}
	var out jobList
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, jobItem{r.ID, r.Kind, r.Mail, r.State, r.Attempt, r.CreatedAt.UTC(), r.ScheduledAt.UTC(), inUTC(r.FinalizedAt), strings.TrimPrefix(r.Fault, jobs.Cancelled)})
	}
	if len(rows) == int(in.Limit) {
		out.Body.NextCursor = new(strconv.FormatInt(rows[len(rows)-1].ID, 10)) // perhaps the next page is empty
	}
	return &out, nil
}

type statusAnswer struct {
	Body struct {
		Version string      `json:"version" doc:"Of the server"`
		Items   []PartState `json:"items"`
	}
}

// PartState is how one part of the installation is.
type PartState struct {
	What    string     `json:"what" enum:"database,mail,storage,jobs,backup,certificate"`
	State   string     `json:"state" enum:"ok,warn,wrong"`
	Problem string     `json:"problem" enum:",unreadable,none,failing,full,low,late,failed,not_yet,future,old,untried,missing,ended,other_name,soon" doc:"Empty: in order"`
	Detail  string     `json:"detail" doc:"For unreadable and failing the technical reason; for the database its version"`
	At      *time.Time `json:"at" doc:"The last mail or its fault, the last backup, the end of the certificate"`
	Bytes   int64      `json:"bytes" doc:"Free space, or the size of the backup"`
	Of      int64      `json:"of" doc:"Size of the disk"`
	Count   int64      `json:"count" doc:"Mails or jobs that wait, jobs that have failed, or files that the backup is without"`
}

func (s *Server) status(ctx context.Context, _ *struct{}) (*statusAnswer, error) {
	var out statusAnswer
	out.Body.Version = s.Version
	if s.Status != nil {
		out.Body.Items = s.Status(ctx)
	}
	return &out, nil
}
