package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// tripCookie lives while somebody is at a provider.
const tripCookie = "__Host-taskpro-sign-on"

func (s *Server) providerEndpoints() {
	account(s, "POST", "/api/v1/auth/oidc/{provider_id}/start", access.Public, s.signOn)
	// The answer of a provider can have any number of further parameters, which huma would refuse.
	op := &huma.Operation{Method: "GET", Path: identity.ReturnPath, OperationID: "return-from-provider", Responses: map[string]*huma.Response{
		"303": {Description: "Back to the page on which the sign-in was begun. If it did not work, to /sign-in or /account/security with the reason in ?problem="}},
		Description: "A provider sends the browser here. Nobody else calls it"}
	s.api.OpenAPI().AddOperation(op)
	s.handle("GET "+identity.ReturnPath, s.signedOn, access.Public)
	account(s, "GET", "/api/v1/me/identities", access.Self, s.identities)
	account(s, "DELETE", "/api/v1/me/identities/{provider_id}", access.Self, func(ctx context.Context, in *providerID) (*struct{}, error) {
		client, session := s.from(ctx)
		return nil, s.Accounts.Disconnect(ctx, client, session, in.ID)
	})
	account(s, "GET", "/api/v1/admin/providers", access.Instance, s.providers)
	account(s, "POST", "/api/v1/admin/providers", access.Instance, s.addProvider)
	account(s, "PATCH", "/api/v1/admin/providers/{id}", access.Instance, s.changeProvider)
	account(s, "DELETE", "/api/v1/admin/providers/{id}", access.Instance, func(ctx context.Context, in *givenID) (*struct{}, error) {
		client, session := s.from(ctx)
		return nil, s.Accounts.RemoveProvider(ctx, client, session, in.ID)
	})
	account(s, "POST", "/api/v1/admin/providers/{id}/test", access.Instance, s.tryProvider)
}

type providerID struct {
	ID uuid.UUID `path:"provider_id"`
}

type givenID struct {
	ID uuid.UUID `path:"id"`
}

type signOnRequest struct {
	ID   uuid.UUID `path:"provider_id"`
	Body struct {
		Purpose string `json:"purpose" enum:"sign_in,connect,confirm" doc:"connect: the account there with the one that is signed in here. confirm: that it is really this person, in place of the password"`
		To      string `json:"to" doc:"The page of the web app on which it ends, such as /w/example"`
	}
}

type signOnBegun struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		Address string `json:"address" doc:"At the provider. The browser goes there next"`
	}
}

func (s *Server) signOn(ctx context.Context, in *signOnRequest) (*signOnBegun, error) {
	session, err := s.visitor(ctx)
	if err != nil {
		return nil, err
	}
	var out signOnBegun
	address, sealed, err := s.Accounts.SignOn(ctx, in.ID, in.Body.Purpose, session, in.Body.To)
	out.Body.Address, out.SetCookie = address, signOnCookie(sealed)
	return &out, err
}

func signOnCookie(sealed string) http.Cookie {
	c := sessionCookie(sealed) // #nosec G124 -- all three are set there
	c.Name, c.MaxAge = tripCookie, min(c.MaxAge, int(identity.TripLength/time.Second))
	return c
}

// signedOn ends a sign-in through a provider. A person sees what it answers, so it always leads to a page.
func (s *Server) signedOn(w http.ResponseWriter, r *http.Request) {
	to, problem := "/sign-in", "busy"
	err := s.admit(w, r, access.Public, func() {
		ctx, cancel := context.WithTimeout(r.Context(), workTime)
		defer cancel()
		client, _ := s.from(ctx)
		var sealed string
		if cookie, err := r.Cookie(tripCookie); err == nil {
			sealed = cookie.Value
		}
		forget := signOnCookie("")
		http.SetCookie(w, &forget) // #nosec G124 -- all three are set
		done, err := s.Accounts.Return(ctx, client, sealed, r.URL.Query(), func(tx *db.Tx, workspace, user uuid.UUID) error {
			return workspaces.JoinNew(ctx, tx, workspaces.Actor{User: user, Origin: feed.Origin{Workspace: workspace, Via: "web", IP: client.IP}})
		})
		if done.Purpose == identity.ToConnect || done.Purpose == identity.ToConfirm {
			to = "/account/security"
		}
		if err == nil {
			if done.Token != "" {
				cookie := sessionCookie(done.Token)
				http.SetCookie(w, &cookie) // #nosec G124 -- all three are set
			}
			to, problem = done.To, ""
			return
		}
		if fault, ok := errors.AsType[identity.SignOnFault](err); ok {
			problem = fault.Code
			s.Log.Warn("a sign-in through a provider did not work", "request_id", answerOf(r.Context()).id, "code", fault.Code, "reason", fault.Why)
		} else if answerOf(r.Context()).problem(err, "signedOn").Code == Internal { // it writes the log
			problem = "internal"
		}
	})
	if err != nil {
		to, problem = "/sign-in", "busy"
	}
	if problem != "" {
		to += "?" + url.Values{"problem": {problem}}.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther) // #nosec G710 -- localPath has checked it
}

type identityList struct {
	Body List[identityItem]
}

type identityItem struct {
	ID          uuid.UUID  `json:"id" doc:"Of the provider"`
	Name        string     `json:"name"`
	Enabled     bool       `json:"enabled" doc:"False: nobody can sign in with it at the moment"`
	ConnectedAt *time.Time `json:"connected_at" doc:"null: this account is not connected"`
	LastUsedAt  *time.Time `json:"last_used_at"`
}

func (s *Server) identities(ctx context.Context, _ *struct{}) (*identityList, error) {
	_, session := s.from(ctx)
	rows, err := s.Accounts.Identities(ctx, session.UserID)
	if err != nil {
		return nil, err
	}
	var out identityList
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, identityItem(r))
	}
	return &out, nil
}

type providerItem struct {
	ID               uuid.UUID  `json:"id"`
	Name             string     `json:"name"`
	Issuer           string     `json:"issuer"`
	ClientID         string     `json:"client_id"`
	EmailDomains     []string   `json:"email_domains"`
	Vouches          bool       `json:"vouches_for_addresses" doc:"The administrator says: only we give out addresses in this directory"`
	CreatesAccounts  bool       `json:"creates_accounts"`
	DefaultWorkspace *uuid.UUID `json:"default_workspace_id" doc:"New accounts become members there; null: of none"`
	Enabled          bool       `json:"enabled"`
	People           int64      `json:"people" doc:"How many accounts are connected with it"`
}

type providerList struct {
	Body struct {
		Items         []providerItem `json:"items"`
		ReturnAddress string         `json:"return_address" doc:"To enter at the provider, as the address to which it sends people back"`
	}
}

func (s *Server) providers(ctx context.Context, _ *struct{}) (*providerList, error) {
	rows, err := s.Accounts.Providers(ctx)
	if err != nil {
		return nil, err
	}
	var out providerList
	out.Body.ReturnAddress = s.URL + identity.ReturnPath
	for _, r := range rows {
		p := r.AuthIdentityProvider
		out.Body.Items = append(out.Body.Items, providerItem{p.ID, p.Name, p.Issuer, p.ClientID, p.EmailDomains, p.VouchesForAddresses, p.CreatesAccounts, p.DefaultWorkspaceID, p.Enabled, r.People})
	}
	return &out, nil
}

type newProvider struct {
	Body struct {
		Name             string     `json:"name" doc:"Stands on the button at the sign-in"`
		Issuer           string     `json:"issuer" doc:"Address of the provider, exactly as it calls itself"`
		ClientID         string     `json:"client_id"`
		ClientSecret     string     `json:"client_secret"`
		EmailDomains     []string   `json:"email_domains,omitempty" maxItems:"100"`
		Vouches          bool       `json:"vouches_for_addresses,omitempty"`
		CreatesAccounts  bool       `json:"creates_accounts,omitempty"`
		DefaultWorkspace *uuid.UUID `json:"default_workspace_id,omitempty" nullable:"true"`
		Enabled          bool       `json:"enabled,omitempty"`
	}
}

func (s *Server) addProvider(ctx context.Context, in *newProvider) (*made, error) {
	client, session := s.from(ctx)
	b := in.Body
	if err := s.mayFill(ctx, b.DefaultWorkspace); err != nil {
		return nil, err
	}
	id, err := s.Accounts.AddProvider(ctx, client, session, identity.Provider{Name: b.Name, Issuer: b.Issuer, ClientID: b.ClientID, ClientSecret: b.ClientSecret, Domains: b.EmailDomains,
		Vouches: b.Vouches, CreatesAccounts: b.CreatesAccounts, DefaultWorkspace: b.DefaultWorkspace, Enabled: b.Enabled})
	var out made
	out.Body.ID = id
	return &out, err
}

// mayFill asks whether somebody could invite people into a workspace. Otherwise an administrator of the installation could
// let themselves into one that is closed to them, with an account from the provider.
func (s *Server) mayFill(ctx context.Context, workspace *uuid.UUID) error {
	if workspace == nil {
		return nil
	}
	_, session := s.from(ctx)
	err := s.DB.Read(ctx, db.Who{User: session.UserID, Workspace: *workspace}, func(tx *db.Tx) error { return tx.May(ctx, access.InvitationsManage, uuid.Nil) })
	if errors.Is(err, access.ErrHidden) || errors.Is(err, access.ErrForbidden) {
		return identity.Invalid{{Field: "default_workspace_id", Code: "not_allowed", Message: "Choose a workspace into which you may invite people yourself"}}
	}
	return err
}

type providerChange struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name             sent[string]    `json:"name,omitzero"`
		ClientSecret     sent[string]    `json:"client_secret,omitzero"`
		EmailDomains     sent[[]string]  `json:"email_domains,omitzero"`
		Vouches          sent[bool]      `json:"vouches_for_addresses,omitzero"`
		CreatesAccounts  sent[bool]      `json:"creates_accounts,omitzero"`
		DefaultWorkspace sent[uuid.UUID] `json:"default_workspace_id,omitzero" nullable:"true"`
		Enabled          sent[bool]      `json:"enabled,omitzero"`
	}
}

func (s *Server) changeProvider(ctx context.Context, in *providerChange) (*struct{}, error) {
	b := in.Body
	if err := notEmpty(map[string]bool{"name": b.Name.null(), "client_secret": b.ClientSecret.null(), "email_domains": b.EmailDomains.null(), "vouches_for_addresses": b.Vouches.null(),
		"creates_accounts": b.CreatesAccounts.null(), "enabled": b.Enabled.null()}); err != nil {
		return nil, err
	}
	workspace := b.DefaultWorkspace.Value
	if !b.DefaultWorkspace.Is {
		var err error
		if workspace, err = s.Accounts.WorkspaceOfProvider(ctx, in.ID); err != nil {
			return nil, err
		}
	}
	// Also if it stays as it is: whoever decides who comes in decides who joins it. Letting fewer in is always allowed.
	yes := func(f sent[bool]) bool { return f.Value != nil && *f.Value }
	if b.DefaultWorkspace.Is || b.EmailDomains.Is || yes(b.Vouches) || yes(b.CreatesAccounts) || yes(b.Enabled) {
		if err := s.mayFill(ctx, workspace); err != nil {
			return nil, err
		}
	}
	client, session := s.from(ctx)
	return nil, s.Accounts.ChangeProvider(ctx, client, session, in.ID, func(p *identity.Provider) error {
		set(&p.Name, b.Name)
		set(&p.ClientSecret, b.ClientSecret)
		set(&p.Domains, b.EmailDomains)
		set(&p.Vouches, b.Vouches)
		set(&p.CreatesAccounts, b.CreatesAccounts)
		set(&p.Enabled, b.Enabled)
		if b.DefaultWorkspace.Is {
			p.DefaultWorkspace = workspace
		} else if !same(p.DefaultWorkspace, workspace) {
			return db.ErrBusy // somebody has just chosen another one, which was not looked at above
		}
		return nil
	})
}

func same(a, b *uuid.UUID) bool { return a == b || a != nil && b != nil && *a == *b }

func set[T any](to *T, f sent[T]) {
	if f.Value != nil {
		*to = *f.Value
	}
}

type triedProvider struct {
	Body struct {
		Checks []triedItem `json:"checks" doc:"In the order in which they were made. If the address does not work, it is the only one"`
	}
}

type triedItem struct {
	What    string `json:"what" enum:"address,keys,times,secret"`
	Problem string `json:"problem" enum:",blocked,other_name,certificate,slow,sealed,no_answer,no_description,no_keys,apart,wrong_secret,strange,unknown,expired" doc:"Empty: in order"`
	Detail  string `json:"detail" doc:"For other_name what the provider calls itself, for apart how far the clocks are apart"`
}

func (s *Server) tryProvider(ctx context.Context, in *givenID) (*triedProvider, error) {
	tried, err := s.Accounts.TryProvider(ctx, in.ID)
	var out triedProvider
	for _, t := range tried {
		out.Body.Checks = append(out.Body.Checks, triedItem(t))
	}
	return &out, err
}
