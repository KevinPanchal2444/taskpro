package http

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// oldestApp is the oldest version of the apps that this server still understands.
const oldestApp = "1.0.0"

type about struct {
	Body struct {
		Name      string     `json:"name" doc:"What the administrator calls this server"`
		Version   string     `json:"version" doc:"Of the server"`
		OldestApp string     `json:"oldest_app" doc:"The oldest version of the apps that this server supports"`
		SignIn    []string   `json:"sign_in" enum:"password" doc:"The ways to sign in without a provider. Empty: a password works only for instance administrators"`
		Providers []provider `json:"providers" doc:"For single sign-on. Each gets a button"`
		MaxFile   int64      `json:"max_file_bytes" doc:"The largest upload"`
		Shortest  int32      `json:"min_password_length" doc:"How many characters a new password needs at least"`
	}
}

type provider struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// about tells everybody what an app must know before somebody signs in.
func (s *Server) about(ctx context.Context, _ *struct{}) (*about, error) {
	var out about
	out.Body.Version, out.Body.OldestApp, out.Body.MaxFile = s.Version, oldestApp, s.MaxFile
	err := s.DB.AuthQuery(ctx, func(q *gen.Queries) error {
		settings, err := q.AboutInstallation(ctx)
		if errors.Is(err, pgx.ErrNoRows) { // before the first set-up
			settings, err = gen.AboutInstallationRow{Name: "Taskpro", PasswordSignIn: true, MinPasswordLength: 15}, nil
		}
		out.Body.Name, out.Body.SignIn, out.Body.Shortest = settings.Name, []string{}, settings.MinPasswordLength
		if settings.PasswordSignIn {
			out.Body.SignIn = append(out.Body.SignIn, "password")
		}
		if err != nil {
			return err
		}
		providers, err := q.SignInProviders(ctx)
		for _, p := range providers {
			out.Body.Providers = append(out.Body.Providers, provider(p))
		}
		return err
	})
	return &out, err
}
