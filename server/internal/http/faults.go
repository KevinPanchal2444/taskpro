package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/filter"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
	"github.com/KevinPanchal2444/taskpro/server/internal/webhooks"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// Code is one meaning of an error. Clients decide by it what to do.
type Code string

const (
	ValidationFailed     Code = "validation_failed"
	FilterInvalid        Code = "filter_invalid"
	IdempotencyMismatch  Code = "idempotency_mismatch"
	NotSignedIn          Code = "not_signed_in"
	ConfirmationRequired Code = "confirmation_required"
	Forbidden            Code = "forbidden"
	NotFound             Code = "not_found"
	Conflict             Code = "conflict"
	AlreadyExists        Code = "already_exists"
	StillInUse           Code = "still_in_use"
	LastOwner            Code = "last_owner"
	FeedExpired          Code = "feed_expired"
	TooLarge             Code = "too_large"
	UnsupportedMediaType Code = "unsupported_media_type"
	AppTooOld            Code = "app_too_old"
	TooManyRequests      Code = "too_many_requests"
	Busy                 Code = "busy"
	StorageFull          Code = "storage_full"
	Internal             Code = "internal"
)

var codes = map[Code]struct {
	status int
	title  string
}{
	ValidationFailed:     {422, "Some fields need another look"},
	FilterInvalid:        {422, "The filter has an unknown field or condition"},
	IdempotencyMismatch:  {422, "This key was already used for another request"},
	NotSignedIn:          {401, "Please sign in"},
	ConfirmationRequired: {403, "Please confirm that it is you"},
	Forbidden:            {403, "Your role does not allow this"},
	NotFound:             {404, "This does not exist, or you cannot see it"},
	Conflict:             {409, "Somebody else changed the same field"},
	AlreadyExists:        {409, "This is already taken"},
	StillInUse:           {409, "This is still in use"},
	LastOwner:            {409, "The workspace needs at least one owner"},
	FeedExpired:          {410, "Please load everything again"},
	TooLarge:             {413, "This is too large"},
	UnsupportedMediaType: {415, "The request must be JSON"},
	AppTooOld:            {426, "Please update the app"},
	TooManyRequests:      {429, "Too many requests, please wait"},
	Busy:                 {503, "The server is busy, please try again"},
	StorageFull:          {507, "The server has no space left for files"},
	Internal:             {500, "Something went wrong on the server"},
}

// Fault is an error that is meant for the client.
type Fault struct {
	Code       Code
	Fields     []FieldFault
	Current    any           // for Conflict: how the thing looks now
	RetryAfter time.Duration // for TooManyRequests and Busy; at least a second is sent
	Detail     string        // what is special about this case, for whoever writes a script
}

func (f Fault) Error() string { return string(f.Code) }

type FieldFault struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Fail answers with err. The handler returns after it.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	_, file, line, _ := runtime.Caller(1)
	a := answerOf(r.Context())
	p := a.problem(err, fmt.Sprintf("%s:%d", file, line))
	if a.status != 0 {
		// Half an answer is out. Cutting the connection is the only way to tell the client.
		panic(http.ErrAbortHandler)
	}
	p.write(w)
}

// problem turns err into what the client gets. Whatever has no meaning for clients is a mistake in the server: they get
// the request id, and the log says where it came from.
func (a *answer) problem(err error, origin string) *problem {
	if a.r.Context().Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, io.ErrUnexpectedEOF)) {
		panic(http.ErrAbortHandler) // the client has hung up: nobody reads the answer, and nothing is broken
	}
	fault, ok := errors.AsType[Fault](err)
	if !ok {
		fault, ok = meaning(err)
		if state, _ := db.Refused(err); state != "" && fault.Code == ValidationFailed {
			// Perhaps our own SQL is wrong and not the request.
			a.log.Warn("the database refused a text", "request_id", a.id, "route", a.r.Pattern, "cause", cause(err), "origin", origin)
		}
	}
	if _, exists := codes[fault.Code]; !ok || !exists || fault.Code == Internal {
		a.log.Error("unexpected error", "request_id", a.id, "route", a.r.Pattern, "cause", cause(err), "origin", origin)
		fault = Fault{Code: Internal}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		a.log.Warn("out of time", "request_id", a.id, "route", a.r.Pattern, "cause", cause(err), "origin", origin)
	}
	// A question of /readyz is not refused: "no" is its answer.
	if (fault.Code == TooManyRequests || fault.Code == Busy) && a.r.Pattern != "GET /readyz" {
		requestsRefused.WithLabelValues(string(fault.Code)).Inc()
	}
	return newProblem(fault, a.id)
}

// meaning translates the errors of the packages below.
func meaning(err error) (Fault, bool) {
	state, _ := errors.AsType[interface {
		error
		SQLState() string
	}](err)
	if used, ok := errors.AsType[projects.StatusInUse](err); ok {
		return Fault{Code: StillInUse, Fields: []FieldFault{{"move_to", "required", fmt.Sprintf("Tasks with this status: %d, those in the bin included. Choose which status they get", used.Tasks)}}}, true
	}
	if used, ok := errors.AsType[workspaces.RoleInUse](err); ok {
		if used.Hidden > 0 {
			return Fault{Code: StillInUse, Fields: []FieldFault{{"id", "hidden", fmt.Sprintf("Projects in which this role is used and you do not manage people: %d. Ask their managers, or join them. Deleted projects count for 30 days", used.Hidden)}}}, true
		}
		return Fault{Code: StillInUse, Fields: []FieldFault{{"move_to", "required", fmt.Sprintf("People with this role: %d. Choose which role they get", used.People)}}}, true
	}
	if wrong, ok := errors.AsType[filter.Invalid](err); ok {
		return Fault{Code: FilterInvalid, Fields: []FieldFault{{wrong.At, wrong.Code, wrong.Message}}}, true
	}
	if fields, ok := errors.AsType[identity.Invalid](err); ok {
		fault := Fault{Code: ValidationFailed}
		for _, field := range fields {
			fault.Fields = append(fault.Fields, FieldFault(field))
		}
		return fault, true
	}
	if limit, ok := errors.AsType[identity.TooMany](err); ok {
		return Fault{Code: TooManyRequests, RetryAfter: limit.RetryAfter}, true
	}
	switch {
	case errors.Is(err, identity.ErrRefused):
		return Fault{Code: NotSignedIn}, true
	case errors.Is(err, identity.ErrUnconfirmed):
		return Fault{Code: ConfirmationRequired}, true
	case errors.Is(err, identity.ErrTaken):
		return Fault{Code: AlreadyExists}, true
	case errors.Is(err, access.ErrHidden):
		return Fault{Code: NotFound}, true
	case errors.Is(err, access.ErrForbidden):
		return Fault{Code: Forbidden}, true
	case errors.Is(err, workspaces.ErrLastOwner), errors.Is(err, identity.ErrNeedsOwner):
		return Fault{Code: LastOwner}, true
	case errors.Is(err, identity.ErrOnlyOwner):
		return Fault{Code: LastOwner, Fields: []FieldFault{{"without_owner", "required", "This person is the only owner of a workspace; only_owner_of in the list names it. Send the ids of those that may be without one until you name another"}}}, true
	case errors.Is(err, workspaces.ErrSlugTaken):
		return Fault{Code: AlreadyExists, Fields: []FieldFault{{"slug", "taken", "Another workspace has this address part"}}}, true
	case errors.Is(err, projects.ErrKeyTaken):
		return Fault{Code: AlreadyExists, Fields: []FieldFault{{"key", "taken", "This key is taken, perhaps by a project that was deleted or that you cannot see"}}}, true
	case errors.Is(err, workspaces.ErrLabelTaken):
		return Fault{Code: AlreadyExists, Fields: []FieldFault{{"name", "taken", "There is a label with this name already"}}}, true
	case errors.Is(err, workspaces.ErrRoleTaken):
		return Fault{Code: AlreadyExists, Fields: []FieldFault{{"name", "taken", "There is a role of this kind with this name already"}}}, true
	case errors.Is(err, workspaces.ErrTypeTaken):
		return Fault{Code: AlreadyExists, Fields: []FieldFault{{"name", "taken", "There is a type with this name already"}}}, true
	case errors.Is(err, tasks.ErrLinked):
		return Fault{Code: AlreadyExists, Fields: []FieldFault{{"task_id", "taken", "These two tasks are linked like this already, in one direction or the other"}}}, true
	case errors.Is(err, webhooks.ErrOff):
		return Fault{Code: Conflict, Detail: "The webhook is switched off. Switch it on first"}, true
	case errors.Is(err, imports.ErrRunning):
		return Fault{Code: StillInUse, Fields: []FieldFault{{"state", "running", "This import is running. Wait for its end, or cancel it"}}}, true
	case errors.Is(err, workspaces.ErrFieldTaken):
		return Fault{Code: AlreadyExists, Fields: []FieldFault{{"name", "taken", "There is a field with this name already"}}}, true
	case errors.Is(err, projects.ErrStatusTaken):
		return Fault{Code: AlreadyExists, Fields: []FieldFault{{"name", "taken", "This project has a status with this name already"}}}, true
	case errors.Is(err, db.ErrBusy), errors.Is(err, db.ErrNotThere), errors.Is(err, context.DeadlineExceeded): // see workTime
		return Fault{Code: Busy}, true
	case state != nil && (state.SQLState() == "22021" || state.SQLState() == "22P05"): // a character that PostgreSQL cannot store, such as \x00
		return Fault{Code: ValidationFailed}, true
	}
	return Fault{}, false
}

// problem is the body of every error (RFC 9457).
type problem struct {
	Type       string       `json:"type"`
	Title      string       `json:"title"`
	Detail     string       `json:"detail,omitempty"`
	Status     int          `json:"status"`
	Code       Code         `json:"code"`
	Errors     []FieldFault `json:"errors,omitempty"`
	Current    any          `json:"current,omitempty"`
	RequestID  string       `json:"request_id"`
	retryAfter int
}

func newProblem(fault Fault, requestID string) *problem {
	kind := codes[fault.Code]
	p := &problem{"https://docs.taskpro.example/errors/" + string(fault.Code), kind.title, fault.Detail, kind.status, fault.Code, fault.Fields, fault.Current, requestID, 0}
	if fault.Code == TooManyRequests || fault.Code == Busy {
		p.retryAfter = max(1, int((fault.RetryAfter+time.Second-1)/time.Second))
	}
	return p
}

func (p *problem) Error() string           { return string(p.Code) }
func (p *problem) GetStatus() int          { return p.Status }
func (*problem) ContentType(string) string { return "application/problem+json" }

func (p *problem) GetHeaders() http.Header {
	if p.retryAfter == 0 {
		return nil
	}
	return http.Header{"Retry-After": {strconv.Itoa(p.retryAfter)}}
}

func (p *problem) write(w http.ResponseWriter) {
	// These describe the answer that the handler had begun to prepare.
	for _, name := range []string{"Content-Length", "Content-Encoding", "Etag", "Last-Modified", "Set-Cookie"} {
		w.Header().Del(name)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", p.ContentType(""))
	maps.Copy(w.Header(), p.GetHeaders())
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p) // fails only when the client is gone
}

// Schema lists the codes in the description of the API.
func (Code) Schema(huma.Registry) *huma.Schema {
	s := &huma.Schema{Type: "string"}
	for _, code := range slices.Sorted(maps.Keys(codes)) {
		s.Enum = append(s.Enum, code)
	}
	return s
}

// cause describes an error or the value of a panic for the log. Only Go's own errors show their text.
// Others are named by their types, because their texts can repeat what a person has typed.
func cause(v any) string {
	if err, ok := v.(runtime.Error); ok {
		return err.Error()
	}
	text := fmt.Sprintf("%T", v)
	if fault, ok := v.(interface{ SQLState() string }); ok { // a fault from PostgreSQL; its text repeats values
		text += " " + fault.SQLState()
	}
	switch err := v.(type) {
	case interface{ Unwrap() error }:
		if inner := err.Unwrap(); inner != nil {
			text += ": " + cause(inner)
		}
	case interface{ Unwrap() []error }: // such as db.ErrBusy with what PostgreSQL said
		var inner []string
		for _, one := range err.Unwrap() {
			inner = append(inner, cause(one))
		}
		text += ": " + strings.Join(inner, ", ")
	}
	return text
}
