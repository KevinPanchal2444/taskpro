// Command relay wakes phones for servers of customers. Google and Apple take messages for an app only from its publisher,
// so a customer's server signs a request, and the relay passes on the id of a notification, never its text.
//
//	TASKPRO_RELAY_DATABASE  address of a PostgreSQL database of its own
//	TASKPRO_RELAY_GOOGLE    path of the service-account file from Firebase
//	TASKPRO_RELAY_LISTEN    address and port, 127.0.0.1:8090 if empty; TLS is the work of a proxy in front
package main

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	requestTime = 30 * time.Second // for everything one request does; what Google has not taken by then is "later"
	maxBody     = 32 << 10         // 100 messages need about 12 KB
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	database := os.Getenv("TASKPRO_RELAY_DATABASE")
	if database == "" { // the driver would quietly use its own defaults
		return errors.New("TASKPRO_RELAY_DATABASE is not set")
	}
	account, err := os.ReadFile(os.Getenv("TASKPRO_RELAY_GOOGLE")) // #nosec G703 -- whoever runs the relay names the file
	if err != nil {
		return errors.Join(errors.New("TASKPRO_RELAY_GOOGLE must name the service-account file"), err)
	}
	sender, err := newGoogle(account, http.DefaultTransport)
	if err != nil {
		return err
	}
	if err := migrate(ctx, database); err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		return err
	}
	defer pool.Close()
	server := http.Server{
		Addr:              cmp.Or(os.Getenv("TASKPRO_RELAY_LISTEN"), "127.0.0.1:8090"),
		Handler:           (&relay{store: store{pool}, google: sender, now: time.Now}).routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      requestTime + 20*time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          log.New(io.Discard, "", 0), // its lines contain addresses of clients
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Printf("listening on %s", server.Addr)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	log.Print("stopping")
	last, cancel := context.WithTimeout(context.Background(), requestTime+20*time.Second)
	defer cancel()
	return server.Shutdown(last)
}

type relay struct {
	store  store
	google *google
	now    func() time.Time
	seen   seen
}

func (r *relay) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/devices", r.register)
	mux.HandleFunc("POST /v1/push", r.push)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// The server's own message about a panic is switched off together with its other lines.
		defer func() {
			if fault := recover(); fault != nil {
				log.Printf("panic: %T\n%s", fault, debug.Stack())
				refuse(w, http.StatusInternalServerError, "The relay has a fault.")
			}
		}()
		ctx, cancel := context.WithTimeout(req.Context(), requestTime)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, req.WithContext(ctx))
	})
}

// Google does not promise a form or length for its ids. They are about 200 characters today.
var deviceForm = regexp.MustCompile(`^[!-~]{1,1000}$`)

func (r *relay) register(w http.ResponseWriter, req *http.Request) {
	body, ok := readBody(w, req)
	if !ok {
		return
	}
	var in struct {
		System    string `json:"system"`
		Device    string `json:"device"`
		ServerKey string `json:"server_key"`
	}
	err := json.Unmarshal(body, &in, json.RejectUnknownMembers(true))
	key, keyErr := decode(in.ServerKey, ed25519.PublicKeySize)
	if err != nil || keyErr != nil || in.System != "android" && in.System != "ios" || !deviceForm.MatchString(in.Device) {
		refuse(w, http.StatusBadRequest, "This is not a registration.")
		return
	}
	handle, err := r.store.add(req.Context(), device{in.System, in.Device}, key)
	if err != nil {
		log.Printf("register: %s", kind(err))
		refuse(w, http.StatusServiceUnavailable, "Try again later.")
		return
	}
	log.Print("register: 1")
	answer(w, http.StatusCreated, map[string]string{"handle": handle})
}

func readBody(w http.ResponseWriter, req *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, maxBody))
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		refuse(w, http.StatusRequestEntityTooLarge, "The body is too large.")
	} else if err != nil {
		refuse(w, http.StatusBadRequest, "The body did not arrive completely.")
	}
	return body, err == nil
}

// decode accepts exactly one way to write a value, so that a key has one hash.
func decode(text string, size int) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err == nil && (len(raw) != size || base64.RawURLEncoding.EncodeToString(raw) != text) {
		err = errors.New("wrong length or another way to write it")
	}
	return raw, err
}

func refuse(w http.ResponseWriter, status int, text string) {
	answer(w, status, map[string]string{"error": text})
}

func answer(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.MarshalWrite(w, value); err != nil {
		log.Printf("answer: %s", kind(err))
	}
}

// kind names a fault without its text, because the text can contain addresses and values.
func kind(err error) string {
	var fault *pgconn.PgError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "too slow"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &fault):
		return "SQL " + fault.Code
	}
	return "no connection"
}
