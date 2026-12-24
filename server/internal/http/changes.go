package http

import (
	"context"

	"github.com/google/uuid"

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

// sentFrom is what feed.Add needs to know about the request. Outside a workspace its id is empty.
func (s *Server) sentFrom(ctx context.Context) feed.Origin {
	r := answerOf(ctx).r
	workspace, _ := uuid.Parse(r.PathValue("workspace_id")) // workspaceEndpoint has checked it
	return feed.Origin{Workspace: workspace, Via: "web", IP: s.client(r)}
}
