package http

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	standard "uuid"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/danielgtaylor/huma/v2/validation"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
	"github.com/KevinPanchal2444/taskpro/server/internal/webhooks"
)

// Parts is what the endpoints work with.
type Parts struct {
	Log      *slog.Logger
	Checks   []Check
	DB       *db.DB
	URL      string // as in the settings
	Proxies  []netip.Prefix
	Version  string
	Accounts *identity.Accounts
	Mails    bool // there is a mail server
	Files    storage.Store
	MaxFile  int64            // bytes of one upload
	HasRoom  func(int64) bool // whether so many bytes still fit; nil: nobody knows
	Imports  *imports.Service
	Exports  *exports.Service
	Webhooks *webhooks.Service
	Status   func(context.Context) []PartState // how the parts of the installation are; nil: nobody knows
	// Session finds the session of a cookie. The error is identity.ErrRefused if there is none that is alive. New takes
	// the one of Accounts if it is nil.
	Session func(ctx context.Context, token string) (Session, error)
}

// Session is who sends a request.
type Session = identity.Session

const inWorkspace = "/api/v1/workspaces/{workspace_id}"

// read declares an endpoint of a workspace that changes nothing. The path starts after the workspace.
func read[I, O any](s *Server, path string, p access.Permission, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	workspaceEndpoint(s, "GET", path, p, s.DB.Read, fn)
}

// change declares an endpoint that changes something in a workspace. If fn fails, nothing has changed. fn writes its
// events with feed.Add; without one nothing is saved, because no client would ever hear of the change. If there is
// nothing to do, fn returns feed.ErrUnchanged beside its answer.
func change[I, O any](s *Server, method, path string, p access.Permission, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	workspaceEndpoint(s, method, path, p, s.changing(), fn)
}

// changeIf is change for the endpoints of a project in which the request decides which of the permissions it needs. fn asks
// for them; before it only project.read is certain.
func changeIf[I, O any](s *Server, method, path string, needs []access.Permission, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	endpointAsking(s, method, path, access.ProjectRead, needs, s.changing(), place(fn), fn)
}

// create is change for a POST that makes something new. With the header Idempotency-Key, a request that is sent again gets
// the answer of the first one, and nothing is made twice. The answer is stored for a day, so it must not contain a secret.
func create[I, O any](s *Server, path string, asks access.Permission, needs []access.Permission, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	endpointAsking(s, "POST", path, asks, needs, s.changing(), place(fn), once(fn))
	s.api.OpenAPI().Paths[inWorkspace+path].Post.Parameters = append(s.api.OpenAPI().Paths[inWorkspace+path].Post.Parameters, &huma.Param{Name: repeatKey, In: "header",
		Description: "8 to 100 letters, digits or signs, chosen by the client. The same request with the same key does nothing twice for 24 hours",
		Schema:      &huma.Schema{Type: "string", MinLength: new(8), MaxLength: new(100)}})
}

const repeatKey = "Idempotency-Key"

var repeatKeyForm = regexp.MustCompile(`^[!-~]{8,100}$`)

func once[I, O any](fn func(context.Context, *db.Tx, *I) (*O, error)) func(context.Context, *db.Tx, *I) (*O, error) {
	return func(ctx context.Context, tx *db.Tx, in *I) (*O, error) {
		r := answerOf(ctx).r
		key := r.Header.Get(repeatKey)
		if key == "" {
			return fn(ctx, tx, in)
		}
		if !repeatKeyForm.MatchString(key) {
			return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{repeatKey, "invalid", "The key needs 8 to 100 letters, digits or signs without spaces"}}}
		}
		sent, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256(append([]byte(r.URL.Path+"\n"), sent...))
		first, err := tx.UseKey(ctx, gen.UseKeyParams{Key: key, Hash: hash[:]})
		if err != nil {
			return nil, err
		}
		if first == 0 {
			// Somebody may have lost the project since then. Where the path does not name it, nobody has asked yet.
			if named, ok := any(in).(interface{ project() uuid.UUID }); ok {
				if err := tx.May(ctx, access.TasksCreate, named.project()); err != nil {
					return nil, err
				}
			}
			stored, err := tx.StoredAnswer(ctx, key)
			if err != nil {
				return nil, err
			}
			if !bytes.Equal(stored.RequestHash, hash[:]) {
				return nil, Fault{Code: IdempotencyMismatch}
			}
			out := new(O)
			if err := json.Unmarshal(stored.ResponseBody, out); err != nil {
				return nil, err
			}
			if made, ok := any(out).(*project); ok { // it was made by this request, so nothing else names it
				if err := tx.May(ctx, access.ProjectRead, made.Body.ID); err != nil {
					return nil, err
				}
			}
			return out, feed.ErrUnchanged
		}
		out, err := fn(ctx, tx, in)
		if err != nil {
			return out, err
		}
		answer, err := json.Marshal(out)
		if err != nil {
			return nil, err
		}
		return out, tx.StoreAnswer(ctx, gen.StoreAnswerParams{Key: key, Body: answer})
	}
}

// changing is the transaction of change.
func (s *Server) changing() func(context.Context, db.Who, func(*db.Tx) error) error {
	return func(ctx context.Context, who db.Who, run func(*db.Tx) error) error {
		var newest int64
		err := s.DB.Change(ctx, who, func(tx *db.Tx) error {
			if err := run(tx); err != nil {
				return err
			}
			if newest = tx.NewestEvent; newest == 0 {
				return noEvent{}
			}
			return nil
		})
		if errors.Is(err, feed.ErrUnchanged) {
			return nil
		}
		if err == nil {
			s.streams.Wake(who.Workspace, newest)
		}
		return err
	}
}

// noEvent has a name of its own because the log shows only the type of an error.
type noEvent struct{}

func (noEvent) Error() string {
	return "the change has no event: call feed.Add, or declare the endpoint with changeWithoutEvent"
}

// changeWithoutEvent is change for the few endpoints whose changes no client needs to hear of. why says the reason.
func changeWithoutEvent[I, O any](s *Server, method, path string, p access.Permission, why string, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	s.withoutEvent[method+" "+inWorkspace+path] = why
	workspaceEndpoint(s, method, path, p, s.DB.Change, fn)
}

func workspaceEndpoint[I, O any](s *Server, method, path string, p access.Permission,
	transaction func(context.Context, db.Who, func(*db.Tx) error) error, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	endpointAsking(s, method, path, p, []access.Permission{p}, transaction, place(fn), fn)
}

// projectOf finds the project of what a path names. Its permissions decide.
var projectOf = map[string]func(tx *db.Tx, ctx context.Context, id uuid.UUID) (uuid.UUID, error){
	"/projects/{id}": func(_ *db.Tx, _ context.Context, id uuid.UUID) (uuid.UUID, error) { return id, nil },
	"/statuses/{id}": (*db.Tx).ProjectOfStatus,
	"/tasks/{id}":    (*db.Tx).ProjectOfTask,
	"/comments/{id}": (*db.Tx).ProjectOfComment,
	"/files/{id}":    (*db.Tx).ProjectOfFile,
	"/links/{id}":    (*db.Tx).ProjectOfLink,
}

// endpointAsking asks for one permission before fn, and says in the lists which ones the endpoint needs. A permission in a
// project is asked for the project of what the path names.
func endpointAsking[I, O any](s *Server, method, path string, asks access.Permission, needs []access.Permission,
	transaction func(context.Context, db.Who, func(*db.Tx) error) error, origin string, fn func(context.Context, *db.Tx, *I) (*O, error)) {
	scope := "workspace"
	if asks != "" { // otherwise fn asks
		scope = asks.Scope()
	}
	find := projectOf[strings.SplitAfter(path, "}")[0]]
	if scope != "workspace" && (scope != "project" || find == nil) {
		panic(fmt.Sprintf("%s %s: read and change can ask only for permissions in a workspace or in the project of the path, not for %q", method, path, asks))
	}
	register(s, method, inWorkspace+path, needs, origin, func(ctx context.Context, in *I) (out *O, err error) {
		a := answerOf(ctx)
		workspace, err := uuid.Parse(a.r.PathValue("workspace_id"))
		if err != nil {
			return nil, Fault{Code: NotFound}
		}
		var id, project uuid.UUID
		if scope == "project" {
			if id, err = uuid.Parse(a.r.PathValue("id")); err != nil {
				return nil, Fault{Code: NotFound}
			}
		}
		err = transaction(ctx, a.who(workspace), func(tx *db.Tx) error {
			if scope == "project" {
				if project, err = find(tx, ctx, id); err != nil {
					return db.Found(err)
				}
			}
			// In the same transaction as the change, so that nothing happens in between.
			if asks != "" {
				if err := tx.May(ctx, asks, project); err != nil {
					return err
				}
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
	register(s, method, path, []access.Permission{p}, place(fn), fn)
}

func register[I, O any](s *Server, method, path string, needs []access.Permission, origin string, fn func(context.Context, *I) (*O, error)) {
	for _, t := range []reflect.Type{reflect.TypeFor[I](), reflect.TypeFor[O]()} {
		if hidden := hiddenIn(t, map[reflect.Type]bool{}); hidden != "" {
			panic(fmt.Sprintf("%s %s: huma leaves out the fields of %s, because a type is embedded with a small letter", method, path, hidden))
		}
	}
	op := huma.Operation{Method: method, Path: path, Summary: summaries[method+" "+path], OperationID: huma.GenerateOperationID(method, path, (*O)(nil)), Metadata: map[string]any{"permissions": needs}}
	if strings.Contains(path, "{workspace_id}") {
		op.Parameters = []*huma.Param{{Name: "workspace_id", In: "path", Required: true, Schema: &huma.Schema{Type: "string", Format: "uuid"}}}
	}
	if needs[0] != access.Public {
		op.Security = security(method + " " + path)
	}
	huma.Register(s.api, op, func(ctx context.Context, in *I) (*O, error) {
		out, err := fn(ctx, in)
		if err != nil {
			return nil, answerOf(ctx).problem(err, origin)
		}
		return out, nil
	})
}

// security says how one can sign in for an endpoint: with the cookie of a browser, and mostly also with an API token.
func security(endpoint string) []map[string][]string {
	ways := []map[string][]string{{"cookie": {}}}
	if scope := access.All().ScopeOfToken(endpoint); scope != "" {
		ways = append(ways, map[string][]string{"token": {scope}})
	}
	return ways
}

// hiddenIn finds a struct whose fields would be missing in the description, and in what is read from a request.
func hiddenIn(t reflect.Type, seen map[reflect.Type]bool) string {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return hiddenIn(t.Elem(), seen)
	case reflect.Struct:
	default:
		return ""
	}
	if seen[t] || t.PkgPath() == "time" {
		return ""
	}
	seen[t] = true
	for field := range t.Fields() {
		if field.Anonymous && !field.IsExported() {
			return t.String() + "." + field.Name
		}
		if !field.IsExported() {
			continue
		}
		if hidden := hiddenIn(field.Type, seen); hidden != "" {
			return hidden
		}
	}
	return ""
}

// place names the line where a function begins, for the log.
func place(fn any) string {
	pc := reflect.ValueOf(fn).Pointer()
	file, line := runtime.FuncForPC(pc).FileLine(pc)
	if file == "<autogenerated>" { // a method
		return strings.TrimSuffix(runtime.FuncForPC(pc).Name(), "-fm")
	}
	return fmt.Sprintf("%s:%d", file, line)
}

// adapter puts the endpoints that huma describes behind the checks of admit.
type adapter struct{ *Server }

func (a adapter) Handle(op *huma.Operation, handler func(huma.Context)) {
	needs := op.Metadata["permissions"].([]access.Permission)
	a.handle(op.Method+" "+op.Path, func(w http.ResponseWriter, r *http.Request) {
		// The answer waits here until the place is given back. Otherwise somebody who reads slowly would keep it.
		ready := &held{ResponseWriter: w}
		if err := a.admit(w, r, needs[0], func() {
			ctx, cancel := context.WithTimeout(r.Context(), workTime)
			defer cancel()
			handler(humago.NewContext(op, r.WithContext(ctx), ready))
			ready.pack(r)
		}); err != nil {
			Fail(w, r, err)
			return
		}
		person, size := answerOf(r.Context()).session.UserID.String(), ready.body.Len()
		a.limits.wait(person, size)
		defer a.limits.wait(person, -size)
		if ready.status != 0 {
			w.WriteHeader(ready.status)
		}
		if _, err := ready.body.WriteTo(w); err != nil {
			panic(http.ErrAbortHandler) // the client is gone or too slow
		}
	}, needs[0], needs[1:]...)
}

// held keeps an answer in memory.
type held struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (h *held) WriteHeader(status int)      { h.status = status }
func (h *held) Write(b []byte) (int, error) { return h.body.Write(b) }

// Below this size an answer fits into one packet anyway.
const worthPacking = 1400

// packers are few, because each needs about a megabyte. Whoever comes later waits some milliseconds.
var packers = make(chan *gzip.Writer, 4)

func init() {
	for range cap(packers) {
		packers <- nil // made when it is needed
	}
}

// pack makes a large answer smaller, if whoever asked can unpack it. A page of another website can open an address here with
// words of its own, and its size would then tell what stands beside them. So browsers get only what our own pages ask for.
func (h *held) pack(r *http.Request) {
	site := r.Header.Get("Sec-Fetch-Site")
	if h.body.Len() < worthPacking || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || site != "" && site != "same-origin" {
		return
	}
	packer := <-packers
	defer func() { packers <- packer }()
	if packer == nil {
		packer, _ = gzip.NewWriterLevel(nil, gzip.BestSpeed) // fails only for a wrong level
	}
	var small bytes.Buffer
	packer.Reset(&small)
	_, _ = h.body.WriteTo(packer) // memory takes everything
	_ = packer.Close()
	h.body = small
	h.Header().Set("Content-Encoding", "gzip")
	h.Header().Add("Vary", "Accept-Encoding")
}

func newAPI(s *Server) huma.API {
	schemas := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	schemas.RegisterTypeAlias(reflect.TypeFor[uuid.UUID](), reflect.TypeFor[standard.UUID]()) // huma knows only this one
	format := huma.Format{
		// An empty list is [] and never null, as the description says.
		Marshal:   func(w io.Writer, v any) error { return jsonv2.MarshalWrite(w, v) },
		Unmarshal: huma.DefaultJSONFormat.Unmarshal,
	}
	return huma.NewAPI(huma.Config{
		OpenAPI: &huma.OpenAPI{
			Info: &huma.Info{Title: "Taskpro", Version: "1"},
			Components: &huma.Components{Schemas: schemas, SecuritySchemes: map[string]*huma.SecurityScheme{
				"cookie": {Type: "apiKey", In: "cookie", Name: cookieName},
				"token":  {Type: "http", Scheme: "bearer", Description: "An API token of a person for one workspace. The list beside it names the smallest scope that is enough: read, write or manage"},
			}},
		},
		Formats:                      map[string]huma.Format{"application/json": format, "json": format},
		DefaultFormat:                "application/json",
		RejectUnknownQueryParameters: true,
	}, adapter{s})
}

func init() {
	huma.DefaultArrayNullable = false
	huma.ValidateStrictCasing = true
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
	for _, err := range errs[:min(len(errs), maxFieldFaults)] {
		field, code, text := "", "invalid", "This does not have the expected form"
		if e, ok := err.(huma.ErrorDetailer); ok {
			detail := e.ErrorDetail()
			var in string
			in, field, _ = strings.Cut(detail.Location, ".")
			if in == "path" {
				return Fault{Code: NotFound} // an id that is none
			}
			if in != "body" || field != "" || requiredProperty.MatchString(detail.Message) {
				text = detail.Message
			} else if unread := unreadField.FindStringSubmatch(detail.Message); unread != nil {
				field = unread[1] // the message itself names Go types and repeats the value
			}
			switch missing := requiredProperty.FindStringSubmatch(text); {
			case missing != nil:
				field, code = strings.TrimPrefix(field+"."+missing[1], "."), "required"
			case strings.HasPrefix(text, "required "):
				code = "required"
			case text == validation.MsgUnexpectedProperty, text == "unknown query parameter":
				code = "unknown"
			}
		}
		fault.Fields = append(fault.Fields, FieldFault{field, code, text})
	}
	return fault
}

// A request can have thousands of faults, and the answer would be many times as large as the request.
const maxFieldFaults = 20

var (
	requiredProperty = regexp.MustCompile(`^expected required property (\S+) to be present$`)
	unreadField      = regexp.MustCompile(`Go struct field [^ .]*\.(\S+) of type`)
)
