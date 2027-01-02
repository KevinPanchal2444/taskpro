// Package jobs runs what the server does in the background: sending mails, making previews, and removing every night what is old.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

const (
	jobTime = 2 * time.Minute // for one try; more than the minute that mail.Sender takes at most
	// If the server is killed, its jobs still count as running. After this time another one takes them over. It must be
	// longer than jobTime, or a job would run twice at once. A kind of job with a longer Timeout of its own is left alone.
	rescueTime = jobTime + time.Minute
	// When the server stops, running jobs may finish for this long. It passes while requests end, so nobody waits longer.
	finishTime = 10 * time.Second
	// For the administrator. Good and bad ends are kept equally long, or an old fault would outlive the success after it.
	keepEnded = 7 * 24 * time.Hour
)

var mailsFailed = promauto.NewCounter(prometheus.CounterOpts{Name: "taskpro_emails_failed_total",
	Help: "Mails that were given up, also because a mail server refused the recipient."})

// Start runs jobs until ctx ends or stop is called. stop waits until every job has ended or is back in the queue.
// Without a sender, mails fail with a reason instead of waiting for a mail server. troubles finds out what the
// administrators of the installation have to hear of.
func Start(ctx context.Context, database *db.DB, sender *mail.Sender, contents storage.Store, secretKey []byte, bring *imports.Service, take *exports.Service,
	troubles func(context.Context) ([]mail.Kind, error), log *slog.Logger) (stop func(), err error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &sendMail{database: database, sender: sender, secretKey: secretKey})
	river.AddWorker(workers, &cleaner{database: database, contents: contents, log: log, limit: cleanTime})
	river.AddWorker(workers, &purger{database: database})
	river.AddWorker(workers, &teller{database: database})
	river.AddWorker(workers, &unreadMailer{database: database, hasServer: sender != nil, now: time.Now})
	river.AddWorker(workers, &reminder{database: database, now: time.Now})
	river.AddWorker(workers, &thumbnails{database: database, contents: contents})
	river.AddWorker(workers, &importer{imports: bring})
	river.AddWorker(workers, &exporter{exports: take})
	river.AddWorker(workers, &resumer{imports: bring, exports: take})
	river.AddWorker(workers, &watchman{database: database, troubles: troubles, now: time.Now})
	client, err := database.Worker(&river.Config{
		Queues:  map[string]river.QueueConfig{"now": {MaxWorkers: 4}, "default": {MaxWorkers: 3}, "slow": {MaxWorkers: 2}, "pictures": {MaxWorkers: 1}},
		Workers: workers,
		// Another try repeats only what is left. After three the next night comes soon enough.
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(nightly{}, func() (river.JobArgs, *river.InsertOpts) {
				return cleanUp{}, &river.InsertOpts{MaxAttempts: 3} // not in "slow", where two imports can take a day
			}, &river.PeriodicJobOpts{RunOnStart: true}), // for a server that is always off at night
			// These do what is left when their next time comes.
			river.NewPeriodicJob(every(5*time.Minute), func() (river.JobArgs, *river.InsertOpts) { return mailUnread{}, &river.InsertOpts{MaxAttempts: 1} }, nil),
			river.NewPeriodicJob(every(15*time.Minute), func() (river.JobArgs, *river.InsertOpts) { return dueReminders{}, &river.InsertOpts{MaxAttempts: 1} }, nil),
			river.NewPeriodicJob(every(5*time.Minute), func() (river.JobArgs, *river.InsertOpts) { return resumeImports{}, &river.InsertOpts{MaxAttempts: 1} }, nil),
			river.NewPeriodicJob(every(time.Hour), func() (river.JobArgs, *river.InsertOpts) { return watchServer{}, &river.InsertOpts{MaxAttempts: 1} }, nil),
		},
		// Asking every second needs no connection of its own. Listening would hold one of the ten all the time.
		PollOnly:                    true,
		JobTimeout:                  jobTime,
		RescueStuckJobsAfter:        rescueTime,
		SoftStopTimeout:             finishTime,
		CompletedJobRetentionPeriod: keepEnded,
		CancelledJobRetentionPeriod: keepEnded,
		DiscardedJobRetentionPeriod: keepEnded,
		RetryPolicy:                 pauses{},
		Middleware:                  []rivertype.Middleware{river.WorkerMiddlewareFunc(watch(log))},
		Logger:                      slog.New(onlyWarnings{log.Handler(), &told{last: map[string]time.Time{}}}),
	})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	if err := client.Start(ctx); err != nil {
		cancel()
		return nil, err
	}
	wait := patience(ctx, client.Stopped(), log)
	return func() { cancel(); wait() }, nil
}

// patience returns a function that waits for the jobs. The time begins when ctx ends and not when somebody waits:
// requests may have used up most of the 30 seconds that Docker gives already.
func patience(ctx context.Context, stopped <-chan struct{}, log *slog.Logger) (wait func()) {
	over := make(chan struct{})
	context.AfterFunc(ctx, func() { time.AfterFunc(finishTime+5*time.Second, func() { close(over) }) })
	return func() {
		select {
		case <-stopped:
			return
		case <-over:
		}
		select {
		case <-stopped: // both, because the requests took long
		default:
			log.Warn("not all jobs stopped in time; they run again later")
		}
	}
}

// pauses replaces River's own times between two tries.
type pauses struct{}

func (pauses) NextRetry(job *rivertype.JobRow) time.Time { return time.Now().Add(pause(job.Attempt)) }

// pause grows from a minute to four hours: 1, 2, 4 … 128 minutes, then 4 hours each time.
func pause(attempt int) time.Duration {
	return min(time.Minute<<min(max(attempt, 1)-1, 8), 4*time.Hour)
}

// fault is an error whose text may be stored and logged. Of all others only the kind is shown, because their texts can
// repeat an address or a link.
type fault struct {
	text  string
	final bool // another try is useless
}

func (f fault) Error() string { return f.text }

// notNeeded is a good end without doing anything. Its text is a fixed word for the reason.
type notNeeded string

func (n notNeeded) Error() string { return string(n) }

// watch gives every try a log line, and lets no foreign text into the log or the table of the queue.
func watch(log *slog.Logger) func(context.Context, *rivertype.JobRow, func(context.Context) error) error {
	return func(ctx context.Context, job *rivertype.JobRow, run func(context.Context) error) (err error) {
		start := time.Now()
		line := log.With("job", job.Kind, "job_id", job.ID, "attempt", job.Attempt)
		defer func() {
			if thrown := recover(); thrown != nil {
				line.Error("panic", "cause", cause(thrown), "origin", origin())
				err = fault{text: "a panic: " + cause(thrown)}
			}
			line = line.With("duration_ms", float64(time.Since(start).Microseconds())/1000)
			f, known := errors.AsType[fault](err)
			reason, unnecessary := errors.AsType[notNeeded](err)
			switch {
			case unnecessary:
				line.Info("not needed", "reason", string(reason))
				err = nil
				return
			case err == nil:
				line.Info("job")
				return
			case errors.Is(ctx.Err(), context.Canceled): // The server stops. With this error River puts the job back without counting the try.
				line.Info("job", "stopped", true)
				err = ctx.Err()
				return
			case !known:
				f = fault{text: cause(err)}
			}
			line.Warn("job", "error", f.text, "final", f.final)
			if err = f; f.final {
				if job.Kind == (mail.Job{}).Kind() {
					mailsFailed.Inc()
				}
				err = river.JobCancel(f)
			}
		}()
		return run(ctx)
	}
}

// cause describes an error or the value of a panic without its text, unless the text is from Go or this program.
func cause(v any) string {
	err, _ := v.(error)
	var state interface{ SQLState() string }
	if inner, ok := errors.AsType[runtime.Error](err); ok {
		return inner.Error()
	}
	switch {
	case errors.As(err, &state):
		return "the database refused, code " + state.SQLState()
	case errors.Is(err, db.ErrBusy):
		return db.ErrBusy.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "it took too long"
	}
	return fmt.Sprintf("%T", v)
}

// origin lists the places that led to a panic, the nearest first. Unlike debug.Stack it shows no arguments.
func origin() string {
	callers := make([]uintptr, 32)
	frames := runtime.CallersFrames(callers[:runtime.Callers(3, callers)])
	var places []string
	for {
		frame, more := frames.Next()
		places = append(places, fmt.Sprintf("%s %s:%d", frame.Function, frame.File, frame.Line))
		if !more {
			return strings.Join(places, "\n")
		}
	}
}

// onlyWarnings leaves out what River tells about its daily work. The line of each job comes from watch. Without the
// database River repeats the same few messages all the time, so each passes once a minute.
type onlyWarnings struct {
	slog.Handler
	*told
}

type told struct {
	mu   sync.Mutex
	last map[string]time.Time // River's messages are fixed texts, so these are few
}

func (h onlyWarnings) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn && h.Handler.Enabled(ctx, level)
}

func (h onlyWarnings) Handle(ctx context.Context, record slog.Record) error {
	h.mu.Lock()
	last, before := h.last[record.Message]
	repeated := before && time.Since(last) < time.Minute
	if !repeated {
		h.last[record.Message] = time.Now()
	}
	h.mu.Unlock()
	if repeated {
		return nil
	}
	return h.Handler.Handle(ctx, record)
}
