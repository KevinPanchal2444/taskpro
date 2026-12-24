package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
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
	RetryAfter time.Duration // for TooManyRequests and Busy; at least a second is sent
}

func (f Fault) Error() string { return string(f.Code) }

type FieldFault struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Fail answers with err. Whatever is neither a Fault nor the answer of a permission check is a mistake in the server:
// the client gets the request id, and the log says where it came from. The handler returns after it.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	a := r.Context().Value(answerKey{}).(*answer)
	if r.Context().Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, io.ErrUnexpectedEOF)) {
		panic(http.ErrAbortHandler) // the client has hung up: nobody reads the answer, and nothing is broken
	}
	fault, ok := errors.AsType[Fault](err)
	switch {
	case ok:
	case errors.Is(err, access.ErrHidden):
		fault, ok = Fault{Code: NotFound}, true
	case errors.Is(err, access.ErrForbidden):
		fault, ok = Fault{Code: Forbidden}, true
	}
	if _, exists := codes[fault.Code]; !ok || !exists || fault.Code == Internal {
		_, file, line, _ := runtime.Caller(1)
		a.log.Error("unexpected error", "request_id", a.id, "route", r.Pattern, "cause", cause(err), "origin", fmt.Sprintf("%s:%d", file, line))
		fault = Fault{Code: Internal}
	}
	if a.status != 0 {
		// Half an answer is out. Cutting the connection is the only way to tell the client.
		panic(http.ErrAbortHandler)
	}
	writeFault(w, a.id, fault)
}

func writeFault(w http.ResponseWriter, requestID string, fault Fault) {
	// These describe the answer that the handler had begun to prepare.
	for _, name := range []string{"Content-Length", "Content-Encoding", "Etag", "Last-Modified", "Set-Cookie"} {
		w.Header().Del(name)
	}
	w.Header().Set("Cache-Control", "no-store")
	if fault.Code == TooManyRequests || fault.Code == Busy {
		seconds := (fault.RetryAfter + time.Second - 1) / time.Second
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(seconds))))
	}
	w.Header().Set("Content-Type", "application/problem+json")
	kind := codes[fault.Code]
	w.WriteHeader(kind.status)
	_ = json.NewEncoder(w).Encode(struct { // fails only when the client is gone
		Type      string       `json:"type"`
		Title     string       `json:"title"`
		Status    int          `json:"status"`
		Code      Code         `json:"code"`
		Errors    []FieldFault `json:"errors,omitempty"`
		RequestID string       `json:"request_id"`
	}{"https://docs.taskpro.example/errors/" + string(fault.Code), kind.title, kind.status, fault.Code, fault.Fields, requestID})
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
	if err, ok := v.(error); ok {
		if inner := errors.Unwrap(err); inner != nil {
			text += ": " + cause(inner)
		}
	}
	return text
}
