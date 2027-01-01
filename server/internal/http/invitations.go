package http

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

func (s *Server) invitationEndpoints() {
	account(s, "POST", "/api/v1/invitations/show", access.Public, s.showInvitation)
	account(s, "POST", "/api/v1/invitations/accept", access.Public, s.acceptInvitation)
	read(s, "/invitations", access.InvitationsManage, invitations)
	change(s, "POST", "/invitations", access.InvitationsManage, s.invite)
	const resend = "/invitations/{id}/resend"
	s.withoutEvent["POST "+inWorkspace+resend] = "only its end date moves, and the list is fetched when it is opened"
	workspaceEndpoint(s, "POST", resend, access.InvitationsManage, s.mailAgain, s.resendInvitation)
	change(s, "DELETE", "/invitations/{id}", access.InvitationsManage, func(ctx context.Context, tx *db.Tx, in *invitationID) (*struct{}, error) {
		return nil, workspaces.CancelInvitation(ctx, tx, s.actor(ctx), in.ID)
	})
}

// visitor is the session of somebody at a public endpoint, or nil if they are not signed in, or not as the person whom
// the page shows, see sessionOf.
func (s *Server) visitor(ctx context.Context) (*Session, error) {
	cookie, err := answerOf(ctx).r.Cookie(cookieName)
	if err != nil {
		return nil, nil
	}
	session, err := s.Session(ctx, cookie.Value)
	if errors.Is(err, identity.ErrRefused) {
		return nil, nil
	}
	if page := answerOf(ctx).r.Header.Get(personHeader); err == nil && page != "" && page != session.UserID.String() {
		return nil, nil
	}
	return &session, err
}

type shownInvitation struct {
	Body struct {
		Workspace     string  `json:"workspace"`
		InvitedBy     string  `json:"invited_by"`
		Email         string  `json:"email" doc:"The address that the invitation is for"`
		Role          string  `json:"role" enum:"admin,member,guest"`
		Project       *string `json:"project" doc:"Name of the project that the invitation leads to; null: only into the workspace"`
		AccountExists bool    `json:"account_exists" doc:"True: the address has an account"`
		SignedInAs    *string `json:"signed_in_as" doc:"The address of the account that is signed in here; null: none. If it is not the one of the invitation, ask which one is meant"`
		Confirm       bool    `json:"confirm" doc:"True: the link was copied and not mailed, and this server can send mail. Without an account that has the address, accepting only sends a mail there, and its link goes on"`
	}
}

func (s *Server) showInvitation(ctx context.Context, in *linkRequest) (*shownInvitation, error) {
	client, _ := s.from(ctx)
	i, err := s.Accounts.Invitation(ctx, client, in.Body.Token)
	if err != nil {
		return nil, err
	}
	session, err := s.visitor(ctx)
	if err != nil {
		return nil, err
	}
	var out shownInvitation
	b := &out.Body
	b.Workspace, b.InvitedBy, b.Email, b.Role, b.AccountExists, b.Confirm = i.Workspace, i.Person, i.Email, i.Role, i.HasAccount, !i.Mailed && s.Mails
	if i.ProjectID != nil {
		b.Project = &i.Project
	}
	if session != nil {
		b.SignedInAs = &session.Email
	}
	return &out, nil
}

type acceptRequest struct {
	Body struct {
		Token      string `json:"token" doc:"What stands after # in the link"`
		Account    string `json:"account" enum:"new,password,signed_in" doc:"new: makes one with name and password. password: the one that has the address of the invitation. signed_in: the one that is signed in here"`
		Name       string `json:"name,omitempty"`
		Password   string `json:"password,omitempty"`
		SignedInAs string `json:"signed_in_as,omitempty" doc:"Only with account signed_in: the address that the person was shown. If somebody else is signed in by now, nobody joins"`
	}
}

type accepted struct {
	SetCookie string `header:"Set-Cookie"`
	Body      struct {
		Joined bool   `json:"joined" doc:"False, and needs is code: after the code, accept again as the one who is signed in. False otherwise: the address must be confirmed first. A mail is on its way there, and its link goes on"`
		Needs  string `json:"needs" enum:"nothing,code,set_up" doc:"As after POST /auth/sign-in"`
		Slug   string `json:"slug" doc:"Of the workspace"`
	}
}

func (s *Server) acceptInvitation(ctx context.Context, in *acceptRequest) (*accepted, error) {
	client, _ := s.from(ctx)
	b := in.Body
	p := identity.Acceptance{Token: b.Token, Account: b.Account, Name: b.Name, Password: b.Password, SignedInAs: b.SignedInAs, Mails: s.Mails}
	if b.Account == "signed_in" {
		var err error
		if p.Session, err = s.visitor(ctx); err != nil {
			return nil, err
		}
	}
	i, started, joined, err := s.Accounts.Accept(ctx, client, p, func(tx *db.Tx, i identity.Invitation, user uuid.UUID) error {
		return workspaces.Join(ctx, tx, workspaces.Actor{User: user, Origin: feed.Origin{Workspace: i.WorkspaceID, Via: "web", IP: client.IP}}, i)
	})
	if err != nil {
		return nil, wrongPassword(err, "password", "This is not the password of the account with this address")
	}
	var out accepted
	out.Body.Joined, out.Body.Slug, out.Body.Needs = joined, i.Slug, needs(started)
	if started.Token != "" {
		cookie := sessionCookie(started.Token)
		out.SetCookie = cookie.String()
	}
	return &out, nil
}

type invitationID struct {
	ID uuid.UUID `path:"id"`
}

type invitationList struct {
	Body List[invitationItem]
}

type invitationItem struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	Role        string     `json:"role" enum:"admin,member,guest"`
	ProjectID   *uuid.UUID `json:"project_id" nullable:"true" doc:"null: only into the workspace. The person who asks may not be able to see this project"`
	ProjectRole *string    `json:"project_role" enum:"manager,contributor,commenter,viewer"`
	InvitedBy   uuid.UUID  `json:"invited_by"`
	LastSentAt  *time.Time `json:"last_sent_at" doc:"null: never sent by mail"`
	ExpiresAt   time.Time  `json:"expires_at" doc:"Can be over; then only sending it again helps"`
}

func invitations(ctx context.Context, tx *db.Tx, in *struct{ Page }) (*invitationList, error) {
	after, err := in.after(uuid.Nil)
	if err != nil {
		return nil, err
	}
	rows, err := tx.InvitationsAfter(ctx, gen.InvitationsAfterParams{After: after, Most: in.Limit})
	if err != nil {
		return nil, err
	}
	var out invitationList
	for _, r := range rows {
		if r.LastSentAt != nil {
			*r.LastSentAt = r.LastSentAt.UTC()
		}
		out.Body.Items = append(out.Body.Items, invitationItem{r.ID, r.Email, r.Role, r.ProjectID, r.ProjectRole, r.InvitedBy, r.LastSentAt, r.ExpiresAt.UTC()})
	}
	if len(rows) > 0 {
		out.Body.NextCursor = in.next(len(rows), rows[len(rows)-1].ID)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

// sentInvitation is the part that sending for the first time and again have in common.
type sentInvitation struct {
	ID        uuid.UUID `json:"id"`
	ExpiresAt time.Time `json:"expires_at"`
	Link      *string   `json:"link" doc:"To hand over, because this server sends no mail; null: it was mailed"`
}

func (s *Server) sent(id uuid.UUID, expiresAt time.Time) (*sentInvitation, error) {
	out := &sentInvitation{ID: id, ExpiresAt: expiresAt.UTC()}
	if s.Mails {
		return out, nil
	}
	installation, err := url.Parse(s.URL)
	if err != nil {
		return nil, err
	}
	token, err := s.Accounts.CopyInvitation(id)
	link := mail.Link(installation, mail.Invitation, token)
	out.Link = &link
	return out, err
}

type invitedList struct {
	Body struct {
		Items []invitedItem `json:"items" doc:"One for each address, in the same order"`
	}
}

type invitedItem struct {
	Email      string          `json:"email" doc:"As it was typed"`
	Result     string          `json:"result" enum:"sent,invalid,member,invited" doc:"invalid: not an address. member: belongs to the workspace already. invited: has an open invitation already"`
	Invitation *sentInvitation `json:"invitation" doc:"null if nothing was sent"`
}

func (*invitedItem) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return orNull(s, "invitation")
}

// orNull says that fields can be null, which huma cannot say of an object.
func orNull(s *huma.Schema, fields ...string) *huma.Schema {
	for _, name := range fields {
		f := s.Properties[name]
		s.Properties[name] = &huma.Schema{AnyOf: []*huma.Schema{{Ref: f.Ref}, {Type: "null"}}, Description: f.Description}
	}
	return s
}

func (s *Server) invite(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Emails      []string   `json:"emails" minItems:"1" maxItems:"50"`
		Role        string     `json:"role" enum:"admin,member,guest" doc:"A guest needs a project"`
		ProjectID   *uuid.UUID `json:"project_id,omitempty" doc:"Adds them to this project too. Needs project.members there"`
		ProjectRole *string    `json:"project_role,omitempty" enum:"manager,contributor,commenter,viewer" doc:"Together with project_id"`
	}
}) (*invitedList, error) {
	all, changed := workspaces.Invite(ctx, tx, s.actor(ctx), in.Body.Emails, in.Body.Role, workspaces.Into{Project: in.Body.ProjectID, Role: in.Body.ProjectRole}, s.Mails)
	if changed != nil && !errors.Is(changed, feed.ErrUnchanged) {
		return nil, changed
	}
	var out invitedList
	for _, one := range all {
		item := invitedItem{Email: one.Address, Result: one.Result}
		if one.Result == "sent" {
			var err error
			if item.Invitation, err = s.sent(one.ID, one.ExpiresAt); err != nil {
				return nil, err
			}
		}
		out.Body.Items = append(out.Body.Items, item)
	}
	return &out, changed
}

// mailAgain is the transaction of resendInvitation. The mail is counted before it begins and taken back after it has
// ended, because nobody may wait for a connection for accounts while they hold the lock of the workspace.
func (s *Server) mailAgain(ctx context.Context, who db.Who, run func(*db.Tx) error) error {
	change := func() error { return s.DB.Change(ctx, who, run) }
	if !s.Mails {
		return change()
	}
	id, err := uuid.Parse(answerOf(ctx).r.PathValue("id"))
	if err != nil {
		return Fault{Code: NotFound}
	}
	return s.Accounts.MailAgain(ctx, id, change)
}

func (s *Server) resendInvitation(ctx context.Context, tx *db.Tx, in *invitationID) (*struct{ Body sentInvitation }, error) {
	expiresAt, err := workspaces.Resend(ctx, tx, in.ID, s.Mails)
	if err != nil {
		return nil, err
	}
	sent, err := s.sent(in.ID, expiresAt)
	if err != nil {
		return nil, err
	}
	return &struct{ Body sentInvitation }{*sent}, nil
}
