package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
	"github.com/KevinPanchal2444/taskpro/server/internal/outbound"
)

const (
	lookEvery   = time.Second
	patience    = 10 * time.Second // for one attempt, from the connection to the end of the answer
	takenFor    = time.Minute      // an attempt that has not ended by then died with its server
	mostAtOnce  = 50               // connections, of all webhooks together. The query DueDeliveries shares them out
	silentSince = 3 * 24 * time.Hour
)

// pauses lie between an attempt that failed and the next. Together they are a little more than a day.
var pauses = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, 10 * time.Hour}

var failures = promauto.NewCounter(prometheus.CounterOpts{Name: "taskpro_webhook_failures_total", Help: "Attempts to reach a webhook that did not succeed."})

// Run sends what is waiting until ctx ends. Then it waits for the attempts that are under way, which end at once.
// The list is in the database, so nothing is lost if the server stops: what was under way is sent again with the same id.
func (s *Service) Run(ctx context.Context) {
	var under sync.WaitGroup
	defer under.Wait()
	var mu sync.Mutex
	busy := []uuid.UUID{} // the webhook of each attempt that is under way
	freed := make(chan struct{}, 1)
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for failing := false; ; {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-freed:
		}
		mu.Lock()
		look := gen.DueDeliveriesParams{Now: time.Now(), Busy: slices.Clone(busy), Most: int32(mostAtOnce - len(busy))} // #nosec G115 -- at most 50
		mu.Unlock()
		if look.Most == 0 {
			continue
		}
		var due []gen.DueDeliveriesRow
		err := s.DB.Work(ctx, func(tx *db.Tx) (err error) {
			due, err = tx.DueDeliveries(ctx, look)
			return err
		})
		if err != nil && !failing && ctx.Err() == nil {
			s.Log.Error("cannot look for webhooks", "error", err.Error())
		}
		failing = err != nil
		mu.Lock()
		for _, d := range due {
			busy = append(busy, d.WebhookID)
			under.Go(func() {
				sent := s.deliver(ctx, d.ID)
				mu.Lock()
				at := slices.Index(busy, d.WebhookID)
				busy = slices.Delete(busy, at, at+1)
				mu.Unlock()
				if sent { // there may be more, and the receiver is quick
					select {
					case freed <- struct{}{}:
					default:
					}
				}
			})
		}
		mu.Unlock()
	}
}

// message is what a receiver gets.
type message struct {
	Type      string         `json:"type"`
	Timestamp time.Time      `json:"timestamp"`
	Data      map[string]any `json:"data"`
}

// deliver makes one attempt, and says whether it has arrived.
func (s *Service) deliver(ctx context.Context, id uuid.UUID) (sent bool) {
	defer func() { // one strange event must not end the whole server
		if thrown := recover(); thrown != nil {
			s.Log.Error("panic", "delivery", id, "cause", fmt.Sprintf("%T", thrown))
			sent = false
		}
	}()
	var d gen.TakeDeliveryRow
	err := s.DB.Work(ctx, func(tx *db.Tx) (err error) {
		now := time.Now()
		d, err = tx.TakeDelivery(ctx, gen.TakeDeliveryParams{ID: id, Now: now, Until: now.Add(takenFor)})
		return err
	})
	if err != nil { // without a row somebody else has taken it, or the webhook is gone
		if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
			s.Log.Error("cannot take a message for a webhook", "delivery", id, "error", fmt.Sprintf("%T", err))
		}
		return false
	}
	status, problem, begin := 0, "", time.Now()
	switch {
	case !d.Enabled:
		problem = "off"
	case !d.Visible:
		problem = "hidden"
	default:
		var body []byte
		if err = s.DB.Work(ctx, func(tx *db.Tx) (err error) { body, err = bodyOf(ctx, tx, d); return err }); err == nil {
			status, problem = s.send(ctx, d, body)
		} else if problem = "internal"; ctx.Err() == nil {
			s.Log.Error("cannot make a message for a webhook", "delivery", id, "error", fmt.Sprintf("%T", err))
		}
	}
	if problem != "" && ctx.Err() != nil {
		return false // the server stops, so this says nothing about the receiver
	}
	took := time.Since(begin)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patience) // what has arrived is written down also then
	defer cancel()
	if err := s.DB.Work(ctx, func(tx *db.Tx) error { return s.note(ctx, tx, d, status, problem, took) }); err != nil {
		s.Log.Error("cannot write down what a webhook answered", "delivery", id, "error", fmt.Sprintf("%T", err))
		return false
	}
	return problem == ""
}

// bodyOf writes the message. The fields of every message are set last, so that nothing in an event can replace them.
func bodyOf(ctx context.Context, tx *db.Tx, d gen.TakeDeliveryRow) ([]byte, error) {
	var data map[string]any
	if err := json.Unmarshal(d.Data, &data); err != nil {
		return nil, err
	}
	if data == nil {
		data = map[string]any{}
	}
	data["workspace_id"], data["seq"], data["via"], data["actor_id"], data["project_id"] = d.WorkspaceID, d.Seq, d.Via, d.ActorID, d.ProjectID
	for name, value := range map[string]*uuid.UUID{"person_id": d.PersonID, "subject_id": d.SubjectID, "task_id": d.TaskID} {
		if value != nil {
			data[name] = value
		}
	}
	if d.TaskID != nil {
		task, err := tx.TaskForWebhook(ctx, gen.TaskForWebhookParams{ID: *d.TaskID, OfProject: d.OfProject})
		switch {
		case errors.Is(err, pgx.ErrNoRows): // deleted for good, or moved to where the webhook does not reach
			data["task"] = nil
		case err != nil:
			return nil, err
		default:
			data["task"] = taskOf(task)
		}
	}
	return json.Marshal(message{d.EventKind, d.CreatedAt.UTC(), data})
}

func taskOf(t gen.TaskForWebhookRow) map[string]any {
	custom := json.RawMessage(t.Custom)
	return map[string]any{"id": t.ID, "key": t.Key, "project_id": t.ProjectID, "title": t.Title, "type_id": t.TypeID, "status_id": t.StatusID, "status_category": t.Category,
		"priority": t.Priority, "assignee_id": t.AssigneeID, "parent_id": t.ParentID, "start_date": feed.DayOf(t.StartDate), "due_date": feed.DayOf(t.DueDate), "labels": t.Labels, "custom": custom,
		"version": t.Version, "created_by": t.CreatedBy, "created_at": t.CreatedAt.UTC(), "updated_at": t.UpdatedAt.UTC(), "completed_at": utc(t.CompletedAt), "deleted_at": utc(t.DeletedAt)}
}

func utc(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	return new(at.UTC())
}

// sign makes the signature of the specification: over the id, the moment and the body.
func sign(secret, id, moment string, body []byte) (string, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, secretPrefix))
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = fmt.Fprintf(mac, "%s.%s.%s", id, moment, body) // never fails
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// send makes the request. The problem is a word for which the web app has a sentence; empty means that it has arrived.
func (s *Service) send(ctx context.Context, d gen.TakeDeliveryRow, body []byte) (status int, problem string) {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	id, moment := d.ID.String(), fmt.Sprint(time.Now().Unix())
	var signatures []string
	for _, sealed := range [][]byte{d.SecretSealed, d.OldSecretSealed} {
		if sealed == nil {
			continue
		}
		secret, err := crypto.Unseal(s.SecretKey, SecretPlace(d.WebhookID), sealed)
		if err != nil && len(signatures) > 0 {
			break // the old one is from before the installation got another key, and the new one is enough
		}
		if err != nil {
			return 0, "sealed"
		}
		signature, err := sign(secret, id, moment, body)
		if err != nil {
			return 0, "sealed"
		}
		signatures = append(signatures, signature)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Url, bytes.NewReader(body))
	if err != nil {
		return 0, "no_answer"
	}
	request.Header = http.Header{"Content-Type": {"application/json"}, "User-Agent": {"Taskpro-Webhooks"}, "Webhook-Id": {id}, "Webhook-Timestamp": {moment},
		"Webhook-Signature": {strings.Join(signatures, " ")}}
	answer, err := s.Outside.Do(request)
	if err != nil {
		_, certificate := errors.AsType[*tls.CertificateVerificationError](err)
		switch {
		case errors.Is(err, outbound.ErrBlocked):
			return 0, "blocked"
		case certificate:
			return 0, "certificate"
		case errors.Is(err, context.DeadlineExceeded):
			return 0, "slow"
		}
		return 0, "no_answer"
	}
	defer answer.Body.Close()
	_, _ = io.CopyN(io.Discard, answer.Body, 64<<10) // so that the connection can be used again; what it says counts for nothing
	switch {
	case answer.StatusCode < 200 || answer.StatusCode >= 400:
		return answer.StatusCode, "refused"
	case answer.StatusCode >= 300:
		return answer.StatusCode, "redirect"
	}
	return answer.StatusCode, ""
}

// note writes down how an attempt has ended, and when the next one comes.
func (s *Service) note(ctx context.Context, tx *db.Tx, d gen.TakeDeliveryRow, status int, problem string, took time.Duration) error {
	now := time.Now()
	w, err := tx.LockWebhook(ctx, gen.LockWebhookParams{ID: d.WebhookID, TurnAt: now.Add(30 * took)}) // so that slow receivers let quick ones go first, for 5 minutes at most
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // deleted in the meantime, with all its deliveries
	}
	if err != nil {
		return err
	}
	if problem == "" {
		return tx.DeliverySent(ctx, gen.DeliverySentParams{ID: d.ID, Status: int32(status), Now: now}) // #nosec G115 -- a status has three digits
	}
	failed := gen.DeliveryFailedParams{ID: d.ID, State: "failed", Problem: &problem, FinishedAt: &now}
	if problem == "off" || problem == "hidden" {
		return tx.DeliveryFailed(ctx, failed) // nobody was asked
	}
	failures.Inc()
	failed.Tried = 1
	if status != 0 {
		failed.Status = new(int32(status)) // #nosec G115 -- a status has three digits
	}
	if int(d.Attempts) < len(pauses) && (w.Enabled || d.EventKind == "webhook.tested") { // it can have been switched off meanwhile
		failed.State, failed.FinishedAt, failed.NextAt = "waiting", nil, new(now.Add(pauses[d.Attempts]))
	}
	if err := tx.DeliveryFailed(ctx, failed); err != nil {
		return err
	}
	if d.EventKind == "webhook.tested" || problem == "internal" {
		return nil // somebody is trying things out, or the fault is here
	}
	isOff, err := tx.WebhookFailed(ctx, gen.WebhookFailedParams{ID: d.WebhookID, Now: now, Since: now.Add(-silentSince)})
	if err != nil || !isOff {
		return err
	}
	if err := tx.EndWaiting(ctx, d.WebhookID); err != nil {
		return err
	}
	if err := tx.Queue(ctx, mail.Job{Mail: mail.WebhookOff, ID: d.WebhookID}); err != nil {
		return err
	}
	return feed.Add(ctx, tx, feed.Origin{Workspace: d.WorkspaceID, Via: "system"},
		feed.WebhookUpdated{AboutWebhook: feed.AboutWebhook{Webhook: w.ID, Project: w.ProjectID, Host: hostOf(w.Url), Kinds: w.EventKinds}})
}
