// Package webhooks tells other servers what happens in a workspace, as the Standard Webhooks specification says.
package webhooks

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

// Service manages webhooks and sends to them.
type Service struct {
	DB        *db.DB
	Outside   *http.Client // it refuses internal networks, see the package outbound
	SecretKey []byte
	Log       *slog.Logger
}

const (
	most         = 20       // for one project, or for the whole workspace
	secretPrefix = "whsec_" // as in the specification, so that the libraries take the secret as it is
)

// ErrOff means that nothing can be sent again to a webhook that is switched off.
var ErrOff = errors.New("the webhook is switched off")

// Wish is what somebody wants to have or to change. Nil stays as it is.
type Wish struct {
	URL     *string
	Kinds   []string
	Enabled *bool
}

func checkAddress(faults *identity.Invalid, address *string) {
	*address = strings.TrimSpace(*address)
	u, err := url.Parse(*address)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" || len(*address) > 2000 {
		faults.Refuse("url", "invalid", "This is not the address of a web server. It begins with https://, has no name and password in it, and is at most 2000 characters long")
	}
}

// checkKinds sorts them too. project is nil for the whole workspace.
func checkKinds(faults *identity.Invalid, kinds *[]string, project *uuid.UUID) {
	chosen := slices.Clone(*kinds)
	slices.Sort(chosen)
	*kinds = slices.Compact(chosen)
	if len(*kinds) == 0 {
		faults.Refuse("event_kinds", "required", "Choose at least one kind of event")
	}
	for _, kind := range *kinds {
		if !slices.Contains(feed.ForWebhooks, kind) {
			faults.Refuse("event_kinds", "invalid", "No webhook can hear of one of these events")
			break
		}
		if project != nil && strings.HasPrefix(kind, "member.") {
			faults.Refuse("event_kinds", "invalid", "Only a webhook for the whole workspace can hear who joins and leaves it")
			break
		}
	}
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Host
}

// May asks for the right to look after webhooks: those of a project, or without one those of the whole workspace.
func May(ctx context.Context, tx *db.Tx, project *uuid.UUID) error {
	if project == nil {
		return tx.May(ctx, access.WebhooksManage, uuid.Nil)
	}
	return tx.May(ctx, access.ProjectManage, *project)
}

// SecretPlace is for which row a secret is sealed, also the one from before a change.
func SecretPlace(id uuid.UUID) string { return "webhooks.secret_sealed " + id.String() }

func newSecret(secretKey []byte, id uuid.UUID) (secret string, sealed []byte, err error) {
	random := make([]byte, 32)
	_, _ = rand.Read(random) // never fails
	secret = secretPrefix + base64.StdEncoding.EncodeToString(random)
	sealed, err = crypto.Seal(secretKey, SecretPlace(id), secret)
	return secret, sealed, err
}

// Add makes a webhook. Its secret is shown this once.
func (s *Service) Add(ctx context.Context, tx *db.Tx, from feed.Origin, project *uuid.UUID, address string, kinds []string) (id uuid.UUID, secret string, err error) {
	if err := tx.LockWorkspace(ctx); err != nil {
		return id, "", err
	}
	if err := May(ctx, tx, project); err != nil {
		return id, "", err
	}
	var faults identity.Invalid
	checkAddress(&faults, &address)
	checkKinds(&faults, &kinds, project)
	if faults != nil {
		return id, "", faults
	}
	if all, err := tx.Webhooks(ctx, project); err != nil {
		return id, "", err
	} else if len(all) >= most {
		return id, "", identity.Invalid{{Field: "url", Code: "too_many", Message: fmt.Sprintf("There are %d webhooks here. Delete one first", most)}}
	}
	id = uuid.New()
	secret, sealed, err := newSecret(s.SecretKey, id)
	if err != nil {
		return id, "", err
	}
	if err := tx.AddWebhook(ctx, gen.AddWebhookParams{ID: id, ProjectID: project, Url: address, SecretSealed: sealed, EventKinds: kinds}); err != nil {
		return id, "", err
	}
	return id, secret, feed.Add(ctx, tx, from, feed.WebhookCreated{AboutWebhook: feed.AboutWebhook{Webhook: id, Project: project, Host: hostOf(address), Kinds: kinds}})
}

// find locks a webhook and asks for the right to change it.
func find(ctx context.Context, tx *db.Tx, id uuid.UUID) (w gen.WebhookToChangeRow, about feed.AboutWebhook, err error) {
	if err := tx.LockWorkspace(ctx); err != nil {
		return w, about, err
	}
	if w, err = tx.WebhookToChange(ctx, id); err != nil {
		return w, about, db.Found(err)
	}
	return w, feed.AboutWebhook{Webhook: id, Project: w.ProjectID, Host: hostOf(w.Url), Kinds: w.EventKinds}, May(ctx, tx, w.ProjectID)
}

func Change(ctx context.Context, tx *db.Tx, from feed.Origin, id uuid.UUID, wish Wish) error {
	w, about, err := find(ctx, tx, id)
	if err != nil {
		return err
	}
	now := gen.ChangeWebhookParams{ID: id, Url: w.Url, EventKinds: w.EventKinds, Enabled: w.Enabled}
	var faults identity.Invalid
	if wish.URL != nil {
		now.Url = *wish.URL
		checkAddress(&faults, &now.Url)
	}
	if wish.Kinds != nil {
		now.EventKinds = wish.Kinds
		checkKinds(&faults, &now.EventKinds, w.ProjectID)
	}
	if wish.Enabled != nil {
		now.Enabled = *wish.Enabled
	}
	if faults != nil {
		return faults
	}
	if now.Url == w.Url && slices.Equal(now.EventKinds, w.EventKinds) && now.Enabled == w.Enabled {
		return feed.ErrUnchanged
	}
	if err := tx.ChangeWebhook(ctx, now); err != nil {
		return err
	}
	if !now.Enabled {
		if err := tx.EndWaiting(ctx, id); err != nil {
			return err
		}
	}
	about.Host, about.Kinds = hostOf(now.Url), now.EventKinds
	return feed.Add(ctx, tx, from, feed.WebhookUpdated{AboutWebhook: about})
}

// ChangeSecret makes a new secret. For a day each message has a signature of both, so that the receiver can change over.
func (s *Service) ChangeSecret(ctx context.Context, tx *db.Tx, from feed.Origin, id uuid.UUID) (string, error) {
	_, about, err := find(ctx, tx, id)
	if err != nil {
		return "", err
	}
	secret, sealed, err := newSecret(s.SecretKey, id)
	if err != nil {
		return "", err
	}
	if err := tx.ReplaceWebhookSecret(ctx, gen.ReplaceWebhookSecretParams{ID: id, SecretSealed: sealed}); err != nil {
		return "", err
	}
	return secret, feed.Add(ctx, tx, from, feed.WebhookUpdated{AboutWebhook: about})
}

func Delete(ctx context.Context, tx *db.Tx, from feed.Origin, id uuid.UUID) error {
	_, about, err := find(ctx, tx, id)
	if err != nil {
		return err
	}
	// The event first: whoever has the counter may be about to write down a delivery, which needs the webhook.
	if err := feed.Add(ctx, tx, from, feed.WebhookDeleted{AboutWebhook: about}); err != nil {
		return err
	}
	return tx.DeleteWebhook(ctx, id)
}

// Test sends an event that says nothing, also to a webhook that is switched off.
func Test(ctx context.Context, tx *db.Tx, from feed.Origin, id uuid.UUID) error {
	_, about, err := find(ctx, tx, id)
	if err != nil {
		return err
	}
	return feed.Add(ctx, tx, from, feed.WebhookTested{AboutWebhook: about})
}

// Deliveries lists the newest 50.
func Deliveries(ctx context.Context, tx *db.Tx, id uuid.UUID) ([]gen.DeliveriesOfRow, error) {
	if _, err := seen(ctx, tx, id); err != nil {
		return nil, err
	}
	return tx.DeliveriesOf(ctx, id)
}

// seen is find for somebody who only looks.
func seen(ctx context.Context, tx *db.Tx, id uuid.UUID) (bool, error) {
	w, err := tx.WebhookToSee(ctx, id)
	if err != nil {
		return false, db.Found(err)
	}
	return w.Enabled, May(ctx, tx, w.ProjectID)
}

// SendAgain sends one delivery once more, with the same id.
func SendAgain(ctx context.Context, tx *db.Tx, id, delivery uuid.UUID) error {
	enabled, err := seen(ctx, tx, id)
	if err != nil {
		return err
	}
	if !enabled {
		return ErrOff
	}
	n, err := tx.SendAgain(ctx, gen.SendAgainParams{ID: delivery, WebhookID: id})
	if err == nil && n == 0 {
		return access.ErrHidden // or it is waiting already
	}
	return err
}
