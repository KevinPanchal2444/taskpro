package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	nethttp "net/http"
	"net/url"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// serveMeasurements answers /metrics on a port of its own, which compose.yaml does not open to the outside.
func serveMeasurements(settings Settings, database *db.DB, log *slog.Logger) (stop func(), err error) {
	listener, err := net.Listen("tcp", settings.MetricsAddr) // #nosec G102 -- the administrator chooses the address
	if err != nil {
		return nil, err
	}
	lookedUp := prometheus.NewRegistry()
	lookedUp.MustRegister(state{settings, database, log})
	// The other packages count into the default registry.
	metrics := promhttp.HandlerFor(prometheus.Gatherers{prometheus.DefaultGatherer, lookedUp}, promhttp.HandlerOpts{MaxRequestsInFlight: 3})
	server := &nethttp.Server{
		Handler: nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
			if r.URL.Path != "/metrics" {
				nethttp.NotFound(w, r)
				return
			}
			metrics.ServeHTTP(w, r)
		}),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 30 * time.Second,
		ErrorLog:     quiet, // its lines contain addresses
	}
	go func() {
		if err := server.Serve(listener); !errors.Is(err, nethttp.ErrServerClosed) {
			log.Error("the measurements have ended", "error", err.Error())
		}
	}()
	log.Info("measurements", "listen", listener.Addr().String())
	return func() { _ = server.Close() }, nil
}

var quiet = log.New(io.Discard, "", 0)

// state looks up the measurements that nobody counts, whenever somebody asks for them. What cannot be found out is left
// out, and the log says why.
type state struct {
	settings Settings
	database *db.DB
	log      *slog.Logger
}

func (state) Describe(chan<- *prometheus.Desc) {} // so what it sends may change

func (s state) Collect(out chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) // Prometheus waits for ten
	defer cancel()
	send := func(name, help string, value float64, label ...string) { // label is nothing, or a name and a value
		var names, values []string
		if len(label) == 2 {
			names, values = label[:1], label[1:]
		}
		out <- prometheus.MustNewConstMetric(prometheus.NewDesc(name, help, names, nil), prometheus.GaugeValue, value, values...)
	}
	missing := func(what string, err error) { s.log.Warn("cannot measure", "what", what, "error", err.Error()) }

	for _, use := range s.database.PoolUse() {
		send("taskpro_db_pool_in_use", "Connections to the database that are in use.", float64(use.InUse), "pool", use.Pool)
		send("taskpro_db_pool_max", "The most connections that a pool may have.", float64(use.Max), "pool", use.Pool)
	}
	err := s.database.Work(ctx, func(tx *db.Tx) error {
		queues, err := tx.QueueState(ctx)
		for _, queue := range queues {
			send("taskpro_jobs_waiting", "Jobs that have not begun, also the next try of one that failed.", float64(queue.Waiting), "queue", queue.Queue)
			send("taskpro_job_oldest_seconds", "How long the oldest job has been waiting since its time came.", queue.OldestSeconds, "queue", queue.Queue)
		}
		return err
	})
	if err != nil {
		missing("jobs", err)
	}
	if free, size, err := storage.Space(filesFolder); err != nil {
		missing("storage", err)
	} else {
		send("taskpro_storage_free_bytes", "Free space where the files lie.", float64(free))
		send("taskpro_storage_size_bytes", "Size of the disk where the files lie.", float64(size))
	}
	if last, err := lastBackup(ctx, s.database); err != nil {
		missing("backup", err)
	} else {
		if !last.at.IsZero() {
			send("taskpro_backup_last_success_timestamp", "When the newest complete backup was made. Missing if there is none.", float64(last.at.Unix()))
			send("taskpro_backup_missing_files", "Files that the last backup is without, because the server has lost them or cannot read them.", float64(last.missing))
		}
		if !last.tried.IsZero() {
			send("taskpro_backup_last_trial_timestamp", "When a backup was last restored for trial. Missing if that never succeeded.", float64(last.tried.Unix()))
		}
	}
	if s.settings.TLS != "off" {
		if certificate, err := readCertificate(s.settings); err != nil {
			missing("certificate", err)
		} else {
			send("taskpro_certificate_expires_timestamp", "Until when the certificate is valid.", float64(certificate.NotAfter.Unix()))
		}
	}
}

// readCertificate reads the certificate that the server uses, from the files of the administrator or the folder in which
// autocert keeps its own. If a new file is broken, the server goes on with the old one; this then answers the fault.
func readCertificate(settings Settings) (*x509.Certificate, error) {
	certificate, key := settings.TLSCert, settings.TLSKey
	if settings.TLS == "auto" {
		address, err := url.Parse(settings.URL)
		if err != nil {
			return nil, err
		}
		certificate = filepath.Join(tlsFolder, address.Hostname()) // both in one file
		key = certificate
	}
	pair, err := tls.LoadX509KeyPair(certificate, key)
	return pair.Leaf, err
}

// backupNote is what the database knows of the last complete backup. Without any, at is zero.
type backupNote struct {
	at      time.Time
	bytes   int64
	missing int32     // files that it is without
	setupAt time.Time // when the set-up was completed
	tried   time.Time // when one was last restored for trial
}

var errNoDatabase = errors.New("the database cannot be used")

// lastBackup reads the note that `taskpro backup` leaves in the database, because the server's container does not see the
// folder of the backups. database may be nil.
func lastBackup(ctx context.Context, database *db.DB) (backupNote, error) {
	if database == nil {
		return backupNote{}, errNoDatabase
	}
	var note gen.LastBackupRow
	err := database.AuthQuery(ctx, func(q *gen.Queries) error {
		row, err := q.LastBackup(ctx)
		if errors.Is(err, pgx.ErrNoRows) { // the server has never been started
			return nil
		}
		note = row
		return err
	})
	last := backupNote{bytes: note.Bytes, missing: note.LastBackupMissing}
	for to, from := range map[*time.Time]*time.Time{&last.at: note.LastBackupAt, &last.setupAt: note.SetupCompletedAt, &last.tried: note.LastTrialAt} {
		if from != nil {
			*to = *from
		}
	}
	return last, err
}
