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

func (s *Server) exportEndpoints() {
	kinds := []access.Permission{access.ProjectExport, access.WorkspaceExport, access.AuditRead}
	endpointAsking(s, "POST", "/exports", "", kinds, s.changing(), place(s.createExport), s.createExport)
	read(s, "/exports", access.WorkspaceRead, exportList)
	s.transfer("GET", inWorkspace+"/exports/{id}/content", access.WorkspaceRead, &huma.Operation{
		Responses: map[string]*huma.Response{"200": {Description: "A ZIP file. docs/admin/en/export.md says what is in it", Content: binary()}}}, s.exportContent)
}

func (s *Server) createExport(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Kind      string     `json:"kind" enum:"project,workspace,audit" doc:"audit: the audit log. The others hold tasks, comments and files, as far as the person can see them"`
		ProjectID *uuid.UUID `json:"project_id,omitempty" nullable:"true" doc:"Only for the kind project"`
	}
}) (*struct{}, error) {
	return nil, exports.Create(ctx, tx, s.sentFrom(ctx), in.Body.Kind, in.Body.ProjectID)
}

// ExportState is an export in the list.
type ExportState struct {
	ID        uuid.UUID  `json:"id"`
	Kind      string     `json:"kind" enum:"project,workspace,audit"`
	ProjectID *uuid.UUID `json:"project_id" nullable:"true"`
	State     string     `json:"state" enum:"waiting,running,finished,failed"`
	Problem   *string    `json:"problem" doc:"Why it failed, as a code"`
	SizeBytes *int64     `json:"size_bytes"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at" doc:"Then it is deleted"`
}

type exportsAnswer struct {
	Body struct {
		Items []ExportState `json:"items" doc:"One's own, the newest 50"`
		Seq   int64         `json:"seq" doc:"Number of the newest event"`
	}
}

func exportList(ctx context.Context, tx *db.Tx, _ *struct{}) (*exportsAnswer, error) {
	rows, err := tx.Exports(ctx)
	if err != nil {
		return nil, err
	}
	out := exportsAnswer{}
	out.Body.Items = make([]ExportState, len(rows))
	for i, r := range rows {
		out.Body.Items[i] = ExportState{r.ID, r.Kind, r.ProjectID, r.State, r.Problem, r.SizeBytes, r.CreatedAt.UTC(), r.ExpiresAt.UTC()}
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

func (s *Server) exportContent(w http.ResponseWriter, r *http.Request, who db.Who) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return Fault{Code: NotFound}
	}
	var key, name string
	if err := s.DB.Read(r.Context(), who, func(tx *db.Tx) error {
		if err := tx.May(r.Context(), access.WorkspaceRead, uuid.Nil); err != nil {
			return err
		}
		e, err := tx.ExportToSend(r.Context(), id)
		if err != nil {
			return db.Found(err)
		}
		workspace, err := tx.ExportedWorkspace(r.Context())
		key, name = e.StorageKey, workspace.Slug+"-"+e.Kind+"-"+e.CreatedAt.UTC().Format(time.DateOnly)+".zip"
		return err
	}); err != nil {
		return err
	}
	return s.serve(w, r, key, "application/octet-stream", name, key)
}
