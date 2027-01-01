package http

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

func (s *Server) accountEndpoints() {
	account(s, "POST", "/api/v1/auth/sign-in", access.Public, s.signIn)
	account(s, "POST", "/api/v1/auth/sign-out", access.Self, s.signOut)
	account(s, "POST", "/api/v1/auth/password/forgot", access.Public, s.forgotPassword)
	account(s, "POST", "/api/v1/auth/password/reset", access.Public, s.resetPassword)
	account(s, "POST", "/api/v1/auth/email/confirm", access.Public, s.confirmAddress)
	account(s, "POST", "/api/v1/auth/email/stop", access.Public, s.stopAddressChange)
	account(s, "GET", "/api/v1/me", access.Self, s.me)
	account(s, "PATCH", "/api/v1/me", access.Self, s.changeMe)
	account(s, "POST", "/api/v1/me/confirm", access.Self, s.confirm)
	account(s, "POST", "/api/v1/me/password", access.Self, s.changePassword)
	account(s, "POST", "/api/v1/me/email", access.Self, s.changeAddress)
	account(s, "DELETE", "/api/v1/me/avatar", access.Self, s.removeAvatar)
	account(s, "GET", "/api/v1/me/sessions", access.Self, s.sessions)
	account(s, "DELETE", "/api/v1/me/sessions", access.Self, s.endOtherSessions)
	account(s, "DELETE", "/api/v1/me/sessions/{id}", access.Self, s.endSession)
	account(s, "GET", "/api/v1/me/security-events", access.Self, s.securityEvents)
}

// from is who sends this request, and from where.
func (s *Server) from(ctx context.Context) (identity.Client, Session) {
	a := answerOf(ctx)
	client := identity.Client{IP: s.client(a.r), UserAgent: a.r.UserAgent()}
	if cookie, err := a.r.Cookie(cookieName); err == nil {
		client.Token = cookie.Value
	}
	return client, a.session
}

// sessionCookie holds the token of a session. Without a token it makes the browser forget the one it has.
func sessionCookie(token string) http.Cookie {
	c := http.Cookie{Name: cookieName, Value: token, Path: "/", MaxAge: int(identity.SessionLength / time.Second), Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode} // #nosec G124 -- all three are set
	if token == "" {
		c.MaxAge = -1
	}
	return c
}

// wrongPassword marks the field. Only the endpoints that ask for the present password use it.
func wrongPassword(err error, field, message string) error {
	if errors.Is(err, identity.ErrWrongPassword) {
		return Fault{Code: ValidationFailed, Fields: []FieldFault{{field, "wrong", message}}}
	}
	return err
}

type signInRequest struct {
	Body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
}

type signedIn struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		Needs string `json:"needs" enum:"nothing,code,set_up" doc:"nothing: the person is signed in. code: of the authenticator app, or a recovery code, for POST /auth/totp. set_up: the installation demands a second step and the person has none yet, so POST /auth/totp/set-up comes first"`
	}
}

func (s *Server) signIn(ctx context.Context, in *signInRequest) (*signedIn, error) {
	client, _ := s.from(ctx)
	started, err := s.Accounts.SignIn(ctx, client, in.Body.Email, in.Body.Password)
	if err != nil {
		return nil, wrongPassword(err, "password", "The address or the password is wrong")
	}
	out := signedIn{SetCookie: sessionCookie(started.Token)}
	out.Body.Needs = needs(started)
	return &out, nil
}

func needs(s identity.Started) string { return cmp.Or(s.Needs, "nothing") }

// newCookie is the answer of what only changes the cookie.
type newCookie struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
}

func (s *Server) signOut(ctx context.Context, _ *struct{}) (*newCookie, error) {
	_, session := s.from(ctx)
	if err := s.Accounts.SignOut(ctx, session); err != nil {
		return nil, err
	}
	return &newCookie{sessionCookie("")}, nil
}

type passwordRequest struct {
	Body struct {
		Password string `json:"password"`
	}
}

const notYours = "This is not your password"

func (s *Server) confirm(ctx context.Context, in *passwordRequest) (*newCookie, error) {
	client, session := s.from(ctx)
	token, err := s.Accounts.Confirm(ctx, client, session, in.Body.Password)
	if err != nil {
		return nil, wrongPassword(err, "password", notYours)
	}
	return &newCookie{sessionCookie(token)}, nil
}

func (s *Server) changePassword(ctx context.Context, in *struct {
	Body struct {
		Present  string `json:"present_password" doc:"Always needed, also right after a confirmation"`
		Password string `json:"password" doc:"The new one"`
	}
}) (*newCookie, error) {
	client, session := s.from(ctx)
	token, err := s.Accounts.ChangePassword(ctx, client, session, in.Body.Present, in.Body.Password)
	if err != nil {
		return nil, wrongPassword(err, "present_password", notYours)
	}
	return &newCookie{sessionCookie(token)}, nil
}

type addressRequest struct {
	Body struct {
		Email string `json:"email"`
	}
}

func (s *Server) forgotPassword(ctx context.Context, in *addressRequest) (*struct{}, error) {
	client, _ := s.from(ctx)
	return nil, s.Accounts.ForgotPassword(ctx, client, in.Body.Email, s.Mails)
}

func (s *Server) changeAddress(ctx context.Context, in *addressRequest) (*struct{}, error) {
	client, session := s.from(ctx)
	return nil, s.Accounts.ChangeAddress(ctx, client, session, in.Body.Email)
}

func (s *Server) resetPassword(ctx context.Context, in *struct {
	Body struct {
		Token    string `json:"token" doc:"What stands after # in the mailed link"`
		Password string `json:"password"`
	}
}) (*struct{}, error) {
	client, _ := s.from(ctx)
	return nil, s.Accounts.ResetPassword(ctx, client, in.Body.Token, in.Body.Password)
}

type linkRequest struct {
	Body struct {
		Token string `json:"token" doc:"What stands after # in the mailed link"`
	}
}

func (s *Server) confirmAddress(ctx context.Context, in *linkRequest) (*struct{}, error) {
	client, _ := s.from(ctx)
	return nil, s.Accounts.ConfirmAddress(ctx, client, in.Body.Token)
}

func (s *Server) stopAddressChange(ctx context.Context, in *linkRequest) (*struct{}, error) {
	client, _ := s.from(ctx)
	return nil, s.Accounts.StopAddressChange(ctx, client, in.Body.Token)
}

type profile struct {
	Body struct {
		ID            uuid.UUID          `json:"id"`
		Email         string             `json:"email"`
		Name          string             `json:"name"`
		Locale        string             `json:"locale"`
		TimeZone      string             `json:"timezone"`
		Avatar        *string            `json:"avatar" doc:"null: no picture. Another value whenever it changes, for ?v= in its address"`
		InstanceAdmin bool               `json:"is_instance_admin"`
		HasPassword   bool               `json:"has_password" doc:"False: this account signs in only through a provider, and confirms with it too"`
		CanCreate     bool               `json:"can_create_workspaces"`
		Workspaces    []profileWorkspace `json:"workspaces"`
	}
}

type profileWorkspace struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Slug string    `json:"slug"`
	Role string    `json:"role" enum:"owner,admin,member,guest"`
	// CustomRole counts instead of Role.
	CustomRole *customRole `json:"custom_role" doc:"A role of the workspace's own, which counts instead of role"`
}

func (*profileWorkspace) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return orNull(s, "custom_role")
}

func (s *Server) me(ctx context.Context, _ *struct{}) (*profile, error) {
	_, session := s.from(ctx)
	p, err := s.Accounts.Profile(ctx, session.UserID)
	if err != nil {
		return nil, err
	}
	var out profile
	b := &out.Body
	b.Avatar = p.AvatarKey
	b.ID, b.Email, b.Name, b.Locale, b.TimeZone, b.InstanceAdmin, b.HasPassword = p.ID, p.Email, p.Name, p.Locale, p.Timezone, p.IsInstanceAdmin, p.HasPassword
	for _, w := range p.Workspaces {
		b.Workspaces = append(b.Workspaces, profileWorkspace{w.ID, w.Name, w.Slug, w.Role, customOf(w.RoleID, w.RoleName)})
	}
	return &out, s.DB.Read(ctx, db.Who{User: session.UserID}, func(tx *db.Tx) (err error) {
		b.CanCreate, err = tx.MayCreateWorkspace(ctx)
		return err
	})
}

type profileChange struct {
	Body struct {
		Name     sent[string] `json:"name,omitzero"`
		Locale   sent[string] `json:"locale,omitzero"`
		TimeZone sent[string] `json:"timezone,omitzero"`
	}
}

func (s *Server) changeMe(ctx context.Context, in *profileChange) (*profile, error) {
	b := in.Body
	if err := notEmpty(map[string]bool{"name": b.Name.null(), "locale": b.Locale.null(), "timezone": b.TimeZone.null()}); err != nil {
		return nil, err
	}
	_, session := s.from(ctx)
	if err := s.Accounts.ChangeProfile(ctx, session.UserID, identity.ProfileChange{Name: b.Name.Value, Language: b.Locale.Value, TimeZone: b.TimeZone.Value}); err != nil {
		return nil, err
	}
	return s.me(ctx, nil)
}

type sessionList struct {
	Body List[sessionItem]
}

type sessionItem struct {
	ID         uuid.UUID `json:"id"`
	Kind       string    `json:"kind" enum:"web,app"`
	Device     string    `json:"device" doc:"Such as Firefox on Windows. Empty if it is not known"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at" doc:"Exact to five minutes"`
	Current    bool      `json:"current" doc:"The session that asks"`
}

func (s *Server) sessions(ctx context.Context, _ *struct{}) (*sessionList, error) {
	_, session := s.from(ctx)
	rows, err := s.Accounts.Sessions(ctx, session)
	if err != nil {
		return nil, err
	}
	var out sessionList
	for _, r := range rows {
		item := sessionItem{ID: r.ID, Kind: r.Kind, CreatedAt: r.CreatedAt.UTC(), LastSeenAt: r.LastSeenAt.UTC(), Current: r.Current}
		if r.DeviceName != nil {
			item.Device = *r.DeviceName
		}
		if r.Ip != nil {
			item.IP = r.Ip.String()
		}
		out.Body.Items = append(out.Body.Items, item)
	}
	return &out, nil
}

func (s *Server) endSession(ctx context.Context, in *struct {
	ID uuid.UUID `path:"id"`
}) (*struct{}, error) {
	client, session := s.from(ctx)
	return nil, s.Accounts.EndSession(ctx, client, session, in.ID)
}

func (s *Server) endOtherSessions(ctx context.Context, _ *struct{}) (*struct{}, error) {
	client, session := s.from(ctx)
	return nil, s.Accounts.EndOtherSessions(ctx, client, session)
}

type eventList struct {
	Body List[eventItem]
}

type eventItem struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Kind      string    `json:"kind" doc:"Such as sign_in, sign_in_failed, password_changed. New kinds can be added"`
	Device    string    `json:"device"`
	IP        string    `json:"ip"`
}

func (s *Server) securityEvents(ctx context.Context, in *struct{ Page }) (*eventList, error) {
	before, err := in.after(uuid.Max)
	if err != nil {
		return nil, err
	}
	_, session := s.from(ctx)
	rows, err := s.Accounts.SecurityEvents(ctx, session.UserID, before, in.Limit)
	if err != nil {
		return nil, err
	}
	var out eventList
	for _, r := range rows {
		item := eventItem{ID: r.ID, CreatedAt: r.CreatedAt.UTC(), Kind: r.Kind}
		if r.UserAgent != nil {
			item.Device = identity.Device(*r.UserAgent)
		}
		if r.Ip != nil {
			item.IP = r.Ip.String()
		}
		out.Body.Items = append(out.Body.Items, item)
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.next(len(rows), rows[len(rows)-1].ID)
	}
	return &out, nil
}

// Page is what every list with several pages takes. The lists are sorted by id, so the last one is the cursor. The name
// has a capital letter because huma skips other fields.
type Page struct {
	Limit  int32  `query:"limit" minimum:"1" maximum:"200" default:"50"`
	Cursor string `query:"cursor" doc:"next_cursor of the page before"`
}

// after is the id where the page before ended, or start for the first page.
func (p Page) after(start uuid.UUID) (uuid.UUID, error) {
	if p.Cursor == "" {
		return start, nil
	}
	id, err := uuid.Parse(p.Cursor)
	if err != nil {
		return id, Fault{Code: ValidationFailed, Fields: []FieldFault{{"cursor", "invalid", "This is not a cursor from this list"}}}
	}
	return id, nil
}

func (p Page) next(rows int, last uuid.UUID) *string {
	if rows < int(p.Limit) {
		return nil
	}
	next := last.String() // perhaps the next page is empty
	return &next
}

// List is the answer of every endpoint that lists something.
type List[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor" doc:"For the next page; null: this is the last one"`
	Seq        int64   `json:"seq,omitzero" doc:"Only in a workspace: number of the newest event that this answer contains"`
}

// sent is a field of a change. Not sent means unchanged, and null means empty. A pointer could not tell them apart.
type sent[T any] struct {
	Is    bool
	Value *T // nil: null, or not sent
}

func (f *sent[T]) UnmarshalJSON(b []byte) error {
	f.Is = true
	return json.Unmarshal(b, &f.Value)
}

func (sent[T]) Schema(r huma.Registry) *huma.Schema { return r.Schema(reflect.TypeFor[T](), true, "") }

func (f sent[T]) null() bool { return f.Is && f.Value == nil }

// notEmpty refuses null for the fields that always need a value.
func notEmpty(isNull map[string]bool) error {
	fault := Fault{Code: ValidationFailed}
	for field, null := range isNull {
		if null {
			fault.Fields = append(fault.Fields, FieldFault{field, "required", "This needs a value"})
		}
	}
	if fault.Fields == nil {
		return nil
	}
	return fault
}
