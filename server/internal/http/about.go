package http

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// oldestApp is the oldest version of the apps that this server still understands.
const oldestApp = "1.0.0"

type about struct {
	Body struct {
		Name      string   `json:"name" doc:"What the administrator calls this server"`
		Version   string   `json:"version" doc:"Of the server"`
		OldestApp string   `json:"oldest_app" doc:"The oldest version of the apps that this server supports"`
		SignIn    []string `json:"sign_in" enum:"password" doc:"The ways to sign in"`
		MaxFile   int64    `json:"max_file_bytes" doc:"The largest upload"`
	}
}

// about tells everybody what an app must know before somebody signs in.
func (s *Server) about(ctx context.Context, _ *struct{}) (*about, error) {
	var out about
	out.Body.Version, out.Body.OldestApp, out.Body.MaxFile = s.Version, oldestApp, s.MaxFile
	err := s.DB.AuthQuery(ctx, func(q *gen.Queries) error {
		settings, err := q.AboutInstallation(ctx)
		if errors.Is(err, pgx.ErrNoRows) { // before the first set-up
			settings, err = gen.AboutInstallationRow{Name: "Taskpro", PasswordSignIn: true}, nil
		}
		out.Body.Name, out.Body.SignIn = settings.Name, []string{}
		if settings.PasswordSignIn {
			out.Body.SignIn = append(out.Body.SignIn, "password")
		}
		return err
	})
	return &out, err
}
