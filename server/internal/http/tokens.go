package http

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

func (s *Server) tokenEndpoints() {
	account(s, "GET", "/api/v1/me/tokens", access.Self, s.tokens)
	account(s, "POST", "/api/v1/me/tokens", access.Self, s.addToken)
	account(s, "DELETE", "/api/v1/me/tokens/{id}", access.Self, func(ctx context.Context, in *givenID) (*struct{}, error) {
		client, session := s.from(ctx)
		return nil, s.Accounts.RevokeToken(ctx, client, session, in.ID, s.sentFrom(ctx))
	})
}

type tokenItem struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Scope      string    `json:"scope" enum:"read,write,manage"`
	Workspace  string    `json:"workspace" doc:"The name of the only workspace in which it works"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	LastUsedOn *string   `json:"last_used_on" format:"date" doc:"The day, in UTC. null: never"`
	Works      bool      `json:"works" doc:"False: its time is over, the person has left the workspace, or the workspace allows members no tokens"`
}

type tokenList struct {
	Body struct {
		Items []tokenItem `json:"items"`
	}
}

func (s *Server) tokens(ctx context.Context, _ *struct{}) (*tokenList, error) {
	_, session := s.from(ctx)
	list, err := s.Accounts.Tokens(ctx, session)
	var out tokenList
	for _, t := range list {
		item := tokenItem{t.ID, t.Name, t.Scope, t.Workspace, t.CreatedAt.UTC(), t.ExpiresAt.UTC(), nil, t.Works}
		if t.LastUsedAt != nil {
			item.LastUsedOn = new(t.LastUsedAt.UTC().Format(time.DateOnly))
		}
		out.Body.Items = append(out.Body.Items, item)
	}
	return &out, err
}

type newToken struct {
	Body struct {
		Token string `json:"token" doc:"What a script sends as Authorization: Bearer … It is never shown again"`
	}
}

func (s *Server) addToken(ctx context.Context, in *struct {
	Body struct {
		WorkspaceID uuid.UUID `json:"workspace_id"`
		Name        string    `json:"name" doc:"1 to 80 characters that say what it is for"`
		Scope       string    `json:"scope" enum:"read,write,manage" doc:"write also changes tasks, comments, files, labels and views. manage also does everything else that the person may do in the workspace, except changing owners and deleting it"`
		Days        int       `json:"days" minimum:"1" maximum:"365" doc:"How long it works"`
	}
}) (*newToken, error) {
	client, session := s.from(ctx)
	var out newToken
	var err error
	out.Body.Token, err = s.Accounts.AddToken(ctx, client, session, identity.NewToken{Workspace: in.Body.WorkspaceID, Name: in.Body.Name, Scope: in.Body.Scope, Days: in.Body.Days}, s.sentFrom(ctx))
	return &out, err
}
