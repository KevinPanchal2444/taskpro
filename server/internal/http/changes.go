package http

import (
	"cmp"
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

// maxBehind is how many events a client can miss before loading everything again is less work.
const maxBehind = 2000

type changesRequest struct {
	Since int64  `query:"since" required:"true" minimum:"0" doc:"The seq of the last answer"`
	Epoch string `query:"epoch" format:"uuid" doc:"The epoch of the last answer. Only a client that has none yet leaves it out"`
}

type changesAnswer struct {
	Body struct {
		Epoch uuid.UUID `json:"epoch" doc:"Another one means that the server was restored from a backup, and that its numbers begin again from an older state"`
		feed.Changes
	}
}

// changes answers what has happened after a number, as far as the person may see it.
func (s *Server) changes(ctx context.Context, tx *db.Tx, in *changesRequest) (*changesAnswer, error) {
	var out changesAnswer
	// The role of requests cannot read the settings.
	err := s.DB.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		out.Body.Epoch, err = q.FeedEpoch(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	workspace := uuid.MustParse(answerOf(ctx).r.PathValue("workspace_id")) // workspaceEndpoint has checked it
	if out.Body.Changes, err = feed.Since(ctx, tx, workspace, in.Since, maxBehind); err != nil {
		return nil, err
	}
	behind := out.Body.Newest - in.Since
	if epoch, _ := uuid.Parse(in.Epoch); in.Epoch != "" && epoch != out.Body.Epoch || behind < 0 || behind > maxBehind {
		return nil, Fault{Code: FeedExpired}
	}
	return &out, nil
}

func (s *Server) streamEndpoint() {
	pattern := "GET " + inWorkspace + "/stream"
	s.api.OpenAPI().AddOperation(&huma.Operation{Method: "GET", Path: inWorkspace + "/stream", OperationID: huma.GenerateOperationID("GET", inWorkspace+"/stream", (*struct{})(nil)),
		Summary: summaries[pattern], Security: security(pattern),
		Parameters: []*huma.Param{{Name: "workspace_id", In: "path", Required: true, Schema: &huma.Schema{Type: "string", Format: "uuid"}}},
		Responses: map[string]*huma.Response{"200": {Description: "OK", Content: map[string]*huma.MediaType{"text/event-stream": {Schema: &huma.Schema{Type: "string",
			Description: `Lines such as data: {"seq": 1042}, the number of the newest event. The connection ends after half an hour; then open another one`}}}}},
	})
	s.handle(pattern, s.stream, access.WorkspaceRead)
}

// stream keeps a connection open that only says "something is new". It takes a place among the requests in progress just
// while the person is checked.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	workspace, err := uuid.Parse(r.PathValue("workspace_id"))
	if err != nil {
		Fail(w, r, Fault{Code: NotFound})
		return
	}
	var refused error
	person := func() uuid.UUID { return answerOf(r.Context()).session.UserID }
	if err := s.admit(w, r, access.WorkspaceRead, func() {
		ctx, cancel := context.WithTimeout(r.Context(), workTime)
		defer cancel()
		refused = s.DB.Read(ctx, answerOf(ctx).who(workspace), func(tx *db.Tx) error { return tx.May(ctx, access.WorkspaceRead, uuid.Nil) })
	}); cmp.Or(err, refused) != nil {
		Fail(w, r, cmp.Or(err, refused))
		return
	}
	if !s.streams.Serve(w, r, workspace, person()) {
		Fail(w, r, Fault{Code: TooManyRequests, RetryAfter: 30 * time.Second})
	}
}

// sentFrom is what feed.Add needs to know about the request. Outside a workspace its id is empty.
func (s *Server) sentFrom(ctx context.Context) feed.Origin {
	a := answerOf(ctx)
	workspace, _ := uuid.Parse(a.r.PathValue("workspace_id")) // workspaceEndpoint has checked it
	via := "web"
	if a.token.ID != uuid.Nil {
		via = "token"
	}
	return feed.Origin{Workspace: workspace, Via: via, IP: s.client(a.r)}
}
