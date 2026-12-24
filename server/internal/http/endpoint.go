package http

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"reflect"
	"regexp"
	"runtime"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/danielgtaylor/huma/v2/validation"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
)

// Parts is what the endpoints work with.
type Parts struct {
	Log     *slog.Logger
	Checks  []Check
	DB      *db.DB
	URL     string // as in the settings
	Proxies []netip.Prefix
	Version string
	// Session finds the session of a cookie. The error is Fault{Code: NotSignedIn} if there is none that is alive.
	Session func(ctx context.Context, token string) (Session, error)
}

// Session is who sends a request.
type Session struct {
	ID, User      uuid.UUID
	InstanceAdmin bool
}

const inWorkspace = "/api/v1/workspaces/{workspace_id}"

// read declares an endpoint of a workspace that changes nothing. The path starts after the workspace.
func read[I, O any](s *Server, path string, p access.Permission, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	workspaceEndpoint(s, "GET", path, p, s.DB.Read, fn)
}

// change declares an endpoint that changes something in a workspace. If fn fails, nothing has changed.
func change[I, O any](s *Server, method, path string, p access.Permission, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	workspaceEndpoint(s, method, path, p, s.DB.Change, fn)
}

func workspaceEndpoint[I, O any](s *Server, method, path string, p access.Permission,
	transaction func(context.Context, db.Who, func(*db.Tx) error) error, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	if p.Scope() != "workspace" {
		panic(fmt.Sprintf("%s %s: read and change can ask only for permissions in a workspace, not for %q", method, path, p))
	}
	register(s, method, inWorkspace+path, p, place(fn), func(ctx context.Context, in *I) (out *O, err error) {
		a := answerOf(ctx)
		workspace, err := uuid.Parse(a.r.PathValue("workspace_id"))
		if err != nil {
			return nil, Fault{Code: NotFound}
		}
		err = transaction(ctx, db.Who{User: a.session.User, Workspace: workspace}, func(tx *db.Tx) error {
			// In the same transaction as the change, so that nothing happens in between.
			if err := tx.May(ctx, p, uuid.Nil); err != nil {
				return err
			}
			out, err = fn(ctx, tx, in)
			return err
		})
		return out, err
	})
}

// account declares an endpoint outside a workspace, for access.Public, Self or Instance. fn begins its own transactions.
func account[I, O any](s *Server, method, path string, p access.Permission, fn func(context.Context, *I) (*O, error)) {
	if scope := p.Scope(); scope == "workspace" || scope == "project" {
		panic(fmt.Sprintf("%s %s: account cannot ask for %q, use read or change", method, path, p))
	}
	register(s, method, path, p, place(fn), fn)
}

func register[I, O any](s *Server, method, path string, p access.Permission, origin string, fn func(context.Context, *I) (*O, error)) {
	op := huma.Operation{Method: method, Path: path, OperationID: huma.GenerateOperationID(method, path, (*O)(nil)), Metadata: map[string]any{"permission": p}}
	if strings.Contains(path, "{workspace_id}") {
		op.Parameters = []*huma.Param{{Name: "workspace_id", In: "path", Required: true, Schema: &huma.Schema{Type: "string", Format: "uuid"}}}
	}
	if p != access.Public {
		op.Security = []map[string][]string{{"cookie": {}}}
	}
	huma.Register(s.api, op, func(ctx context.Context, in *I) (*O, error) {
		out, err := fn(ctx, in)
		if err != nil {
			return nil, answerOf(ctx).problem(err, origin)
		}
		return out, nil
	})
}

// place names the line where a function begins, for the log.
func place(fn any) string {
	pc := reflect.ValueOf(fn).Pointer()
	file, line := runtime.FuncForPC(pc).FileLine(pc)
	return fmt.Sprintf("%s:%d", file, line)
}

// adapter puts the endpoints that huma describes behind the checks of admit.
type adapter struct{ *Server }

func (a adapter) Handle(op *huma.Operation, handler func(huma.Context)) {
	p := op.Metadata["permission"].(access.Permission)
	a.handle(op.Method+" "+op.Path, func(w http.ResponseWriter, r *http.Request) {
		if err := a.admit(w, r, p, func() { handler(humago.NewContext(op, r, w)) }); err != nil {
			Fail(w, r, err)
		}
	}, p)
}

func newAPI(s *Server) huma.API {
	return huma.NewAPI(huma.Config{
		OpenAPI: &huma.OpenAPI{
			Info: &huma.Info{Title: "Taskpro", Version: "1"},
			Components: &huma.Components{SecuritySchemes: map[string]*huma.SecurityScheme{
				"cookie": {Type: "apiKey", In: "cookie", Name: cookieName},
			}},
		},
		Formats:                      map[string]huma.Format{"application/json": huma.DefaultJSONFormat, "json": huma.DefaultJSONFormat},
		DefaultFormat:                "application/json",
		RejectUnknownQueryParameters: true,
	}, adapter{s})
}

func init() {
	// huma makes all its errors with these two. The first one is also the pattern for the description.
	huma.NewError = func(status int, _ string, _ ...error) huma.StatusError { return &problem{Status: status} }
	huma.NewErrorWithContext = func(ctx huma.Context, status int, message string, errs ...error) huma.StatusError {
		return answerOf(ctx.Context()).problem(shapeFault(status, message, errs), "huma")
	}
}

// shapeFault says in our words what huma found wrong with the shape of a request.
func shapeFault(status int, message string, errs []error) error {
	if status >= 500 {
		return fmt.Errorf("huma: %s: %w", message, errors.Join(errs...))
	}
	fault := Fault{Code: ValidationFailed}
	for _, err := range errs {
		field, code, text := "", "invalid", "This does not have the expected form"
		if e, ok := err.(huma.ErrorDetailer); ok {
			detail := e.ErrorDetail()
			var in string
			in, field, _ = strings.Cut(detail.Location, ".")
			if in == "path" {
				return Fault{Code: NotFound} // an id that is none
			}
			text = detail.Message
			switch missing := requiredProperty.FindStringSubmatch(text); {
			case missing != nil:
				field, code = strings.TrimPrefix(field+"."+missing[1], "."), "required"
			case strings.HasPrefix(text, "required "):
				code = "required"
			case text == validation.MsgUnexpectedProperty:
				code = "unknown"
			}
		}
		fault.Fields = append(fault.Fields, FieldFault{field, code, text})
	}
	return fault
}

var requiredProperty = regexp.MustCompile(`^expected required property (\S+) to be present$`)
