package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
)

func TestTries(t *testing.T) {
	queued := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, test := range map[string]struct {
		link time.Duration // 0: a mail without a secret link
		want string
	}{
		"reset":      {time.Hour, "[0 1 3 7 15 31]"},
		"address":    {24 * time.Hour, "[0 1 3 7 15 31 63 127 255 495 735 975 1215]"},
		"invitation": {7 * 24 * time.Hour, "[0 1 3 7 15 31 63 127 255 495 735 975 1215]"},
		"no link":    {0, "[0 1 3 7 15 31 63 127 255 495 735 975 1215]"},
	} {
		var ends time.Time
		if test.link != 0 {
			ends = queued.Add(test.link)
		}
		tries, now := []int{0}, queued
		for attempt := 1; !lastTry(now, queued, ends, attempt); attempt++ {
			now = now.Add(pause(attempt))
			tries = append(tries, int(now.Sub(queued).Minutes()))
		}
		if got := fmt.Sprint(tries); got != test.want || len(tries) > river.MaxAttemptsDefault {
			t.Errorf("%s: tries after %s minutes, want %s", name, got, test.want)
		}
	}
	for _, attempt := range []int{-1, 0, 1, 1000} {
		if p := pause(attempt); p < time.Minute || p > 4*time.Hour {
			t.Errorf("attempt %d: %v", attempt, p)
		}
	}
}

func TestNoForeignTextGetsOut(t *testing.T) {
	marked := errors.New("MARKED@x.test")
	stopped, stop := context.WithCancel(t.Context())
	stop()
	late, end := context.WithTimeout(t.Context(), 0)
	defer end()
	for name, test := range map[string]struct {
		ctx  context.Context
		run  func(context.Context) error
		want string // in the error that River stores
		line string // in the log
	}{
		"good":    {t.Context(), func(context.Context) error { return nil }, "", `"level":"INFO"`},
		"own":     {t.Context(), func(context.Context) error { return fault{text: "known"} }, "known", `"error":"known","final":false`},
		"final":   {t.Context(), func(context.Context) error { return fault{"known", true} }, "JobCancelError: known", `"final":true`},
		"foreign": {t.Context(), func(context.Context) error { return marked }, "*errors.errorString", `"level":"WARN"`},
		"database": {t.Context(), func(context.Context) error {
			return fmt.Errorf("MARKED: %w", &pgconn.PgError{Code: "23505", Message: "MARKED"})
		}, "code 23505", "23505"},
		"busy":            {t.Context(), func(context.Context) error { return fmt.Errorf("%w: %w", db.ErrBusy, marked) }, "the database is busy", "busy"},
		"panic":           {t.Context(), func(context.Context) error { panic("MARKED") }, "a panic: string", `"origin":"`},
		"fault in Go":     {t.Context(), func(context.Context) error { return []error{}[len("MARKED")] }, "index out of range", "TestNoForeignTextGetsOut"},
		"while it stops":  {stopped, func(context.Context) error { return fault{"known", true} }, "context canceled", `"stopped":true`},
		"too long":        {late, func(ctx context.Context) error { return ctx.Err() }, "it took too long", `"error":"it took too long","final":false`},
		"done as it ends": {stopped, func(context.Context) error { return nil }, "", `"level":"INFO"`},
	} {
		var log strings.Builder
		err := watch(slog.New(slog.NewJSONHandler(&log, nil)))(test.ctx, &rivertype.JobRow{ID: 7, Kind: "send_mail"}, test.run)
		if (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", name, err)
		}
		if name == "while it stops" && !errors.Is(err, context.Canceled) {
			t.Errorf("River puts a job back only with this error, not with %v", err)
		}
		if !strings.Contains(log.String(), test.line) || strings.Contains(log.String()+fmt.Sprint(err), "MARKED") {
			t.Errorf("%s: %v\n%s", name, err, &log)
		}
	}
}
