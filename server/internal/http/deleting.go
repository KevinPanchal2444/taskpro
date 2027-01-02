package http

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
)

// Deleting one's account, and a copy of one's data.
func (s *Server) deletingEndpoints() {
	account(s, "GET", "/api/v1/me/delete", access.Self, s.beforeDeleting)
	account(s, "POST", "/api/v1/me/delete", access.Self, s.deleteMe)
	account(s, "GET", "/api/v1/me/exports", access.Self, s.copies)
	account(s, "POST", "/api/v1/me/exports", access.Self, s.createCopy)
	s.transfer("GET", "/api/v1/me/exports/{id}/content", access.Self, &huma.Operation{
		Responses: map[string]*huma.Response{"200": {Description: "A JSON file. docs/admin/en/privacy.md says what is in it", Content: binary()}}}, s.copyContent)
}

type beforeDeletingAnswer struct {
	Body struct {
		OnlyOwnerOf []ownedItem `json:"only_owner_of" doc:"Workspaces without another active owner. Those with alone are deleted with the account; the others need another owner first"`
		LastAdmin   bool        `json:"is_last_admin" doc:"Nobody else is instance administrator, so the account cannot be deleted"`
	}
}

func (s *Server) beforeDeleting(ctx context.Context, _ *struct{}) (*beforeDeletingAnswer, error) {
	_, session := s.from(ctx)
	owned, last, err := s.Accounts.BeforeDeleting(ctx, session.UserID)
	if err != nil {
		return nil, err
	}
	var out beforeDeletingAnswer
	out.Body.LastAdmin = last
	out.Body.OnlyOwnerOf = make([]ownedItem, len(owned))
	for i, w := range owned {
		out.Body.OnlyOwnerOf[i] = ownedItem{w.WorkspaceID, w.Name, w.Alone}
	}
	return &out, nil
}

func (s *Server) deleteMe(ctx context.Context, in *struct {
	Body struct {
		Workspaces []uuid.UUID `json:"workspaces" maxItems:"1000" doc:"The workspaces that go with the account, because nobody else is there: those of GET /me/delete with alone"`
	}
}) (*newCookie, error) {
	client, session := s.from(ctx)
	if err := s.Accounts.DeleteAccount(ctx, client, session, in.Body.Workspaces); err != nil {
		return nil, err
	}
	return &newCookie{sessionCookie("")}, nil
}

// CopyState is a copy of one's data in the list.
type CopyState struct {
	ID        uuid.UUID `json:"id"`
	State     string    `json:"state" enum:"waiting,running,finished,failed"`
	Problem   *string   `json:"problem" doc:"Why it failed, as a code"`
	SizeBytes *int64    `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at" doc:"Then it is deleted"`
}

type copiesAnswer struct {
	Body struct {
		Items []CopyState `json:"items" doc:"The newest first"`
	}
}

func (s *Server) copies(ctx context.Context, _ *struct{}) (*copiesAnswer, error) {
	_, session := s.from(ctx)
	out := copiesAnswer{}
	out.Body.Items = []CopyState{}
	err := s.DB.Read(ctx, db.Who{User: session.UserID}, func(tx *db.Tx) error {
		rows, err := tx.Copies(ctx)
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, CopyState{r.ID, r.State, r.Problem, r.SizeBytes, r.CreatedAt.UTC(), r.ExpiresAt.UTC()})
		}
		return err
	})
	return &out, err
}

func (s *Server) createCopy(ctx context.Context, _ *struct{}) (*struct{}, error) {
	_, session := s.from(ctx)
	if err := s.Accounts.Confirmed(session); err != nil {
		return nil, err
	}
	return nil, s.DB.Change(ctx, db.Who{User: session.UserID}, func(tx *db.Tx) error { return exports.CreateCopy(ctx, tx) })
}

func (s *Server) copyContent(w http.ResponseWriter, r *http.Request, who db.Who) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return Fault{Code: NotFound}
	}
	var key, name string
	if err := s.DB.Read(r.Context(), who, func(tx *db.Tx) error {
		e, err := tx.CopyToSend(r.Context(), id)
		key, name = e.StorageKey, "my-data-"+e.CreatedAt.UTC().Format(time.DateOnly)+".json"
		return db.Found(err)
	}); err != nil {
		return err
	}
	return s.serve(w, r, key, "application/octet-stream", name, key)
}
