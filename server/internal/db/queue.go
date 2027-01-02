package db

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
)

const riverSchema = "river"

// Job is what a queued job is made of. It is stored as JSON, so its fields hold ids, and never an address, a link or a
// text that somebody typed.
type Job interface {
	Kind() string
	Queue() string // now, default or slow
	Priority() int // inside its queue: 1 runs first, 4 last
}

// Without a pool this client can only add jobs to a transaction.
var queue = func() *river.Client[pgx.Tx] {
	client, err := river.NewClient(riverpgxv5.New(nil), &river.Config{Schema: riverSchema, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		panic(err) // the configuration is part of the program
	}
	return client
}()

// Queue adds a job that runs after the commit, and never if the transaction is taken back. There is no other way to
// queue one; `go run ./tools/dev check` refuses it.
func (tx *Tx) Queue(ctx context.Context, job Job) error {
	_, err := queue.InsertTx(ctx, tx.DBTX.(pgx.Tx), job, &river.InsertOpts{Queue: job.Queue(), Priority: job.Priority()}) // transaction makes every Tx from one of these
	return err
}

// RetryJob lets a job run again at once that waits for its next try or has failed for good. Only a transaction of
// DB.Work may do it. The answer for any other job is access.ErrHidden.
func (tx *Tx) RetryJob(ctx context.Context, id int64) error {
	n, err := tx.JobToRetry(ctx, id)
	if err == nil && n == 0 {
		err = access.ErrHidden
	}
	if err != nil {
		return err
	}
	_, err = queue.JobRetryTx(ctx, tx.DBTX.(pgx.Tx), id)
	return err
}

// Worker makes the client that runs jobs, with the connections of taskpro_worker. Only the package jobs may use it.
func (d *DB) Worker(config *river.Config) (*river.Client[pgx.Tx], error) {
	jobs := 0
	for _, q := range config.Queues {
		jobs += q.MaxWorkers
	}
	if most := int(d.worker.Config().MaxConns); jobs > most {
		return nil, fmt.Errorf("%d jobs at once need more than the %d connections of taskpro_worker", jobs, most)
	}
	config.Schema = riverSchema
	return river.NewClient(riverpgxv5.New(d.worker), config)
}
