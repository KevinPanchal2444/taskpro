package http

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/webhooks"
)

// The package webhooks asks for the permission: the one in the project of the webhook, or the one in the workspace.
func (s *Server) webhookEndpoints() {
	needs := []access.Permission{access.WebhooksManage, access.ProjectManage}
	const again = "/webhooks/{id}/deliveries/{delivery_id}/retry"
	endpointAsking(s, "GET", "/webhooks", "", needs, s.DB.Read, place(webhookList), webhookList)
	endpointAsking(s, "POST", "/webhooks", "", needs, s.changing(), place(s.addWebhook), s.addWebhook)
	endpointAsking(s, "PATCH", "/webhooks/{id}", "", needs, s.changing(), place(s.changeWebhook), s.changeWebhook)
	endpointAsking(s, "DELETE", "/webhooks/{id}", "", needs, s.changing(), place(s.deleteWebhook), s.deleteWebhook)
	endpointAsking(s, "POST", "/webhooks/{id}/secret", "", needs, s.changing(), place(s.changeWebhookSecret), s.changeWebhookSecret)
	endpointAsking(s, "POST", "/webhooks/{id}/test", "", needs, s.changing(), place(s.testWebhook), s.testWebhook)
	endpointAsking(s, "GET", "/webhooks/{id}/deliveries", "", needs, s.DB.Read, place(deliveryList), deliveryList)
	s.withoutEvent["POST "+inWorkspace+again] = "what becomes of a message is not an event either"
	endpointAsking(s, "POST", again, "", needs, s.DB.Change, place(retryDelivery), retryDelivery)
}

type webhookItem struct {
	ID           uuid.UUID  `json:"id"`
	ProjectID    *uuid.UUID `json:"project_id" nullable:"true" doc:"null: all projects that are open to the workspace"`
	URL          string     `json:"url"`
	EventKinds   []string   `json:"event_kinds"`
	Enabled      bool       `json:"enabled"`
	FailingSince *time.Time `json:"failing_since" doc:"Nothing has arrived since then. After three days the webhook is switched off"`
	CreatedBy    uuid.UUID  `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
}

type webhooksAnswer struct {
	Body struct {
		Items []webhookItem `json:"items"`
	}
}

func webhookList(ctx context.Context, tx *db.Tx, in *struct {
	ProjectID string `query:"project_id" format:"uuid" doc:"Without it: the webhooks for the whole workspace"`
}) (*webhooksAnswer, error) {
	var project *uuid.UUID
	if in.ProjectID != "" {
		id, err := uuid.Parse(in.ProjectID)
		if err != nil {
			return nil, access.ErrHidden
		}
		project = &id
	}
	if err := webhooks.May(ctx, tx, project); err != nil {
		return nil, err
	}
	rows, err := tx.Webhooks(ctx, project)
	out := webhooksAnswer{}
	out.Body.Items = make([]webhookItem, len(rows))
	for i, w := range rows {
		out.Body.Items[i] = webhookItem{w.ID, w.ProjectID, w.Url, w.EventKinds, w.Enabled, inUTC(w.FailingSince), w.CreatedBy, w.CreatedAt.UTC()}
	}
	return &out, err
}

type newWebhook struct {
	Body struct {
		ID     uuid.UUID `json:"id"`
		Secret string    `json:"secret" doc:"With it the receiver checks that a message is from here. It is never shown again"`
	}
}

func (s *Server) addWebhook(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		ProjectID  *uuid.UUID `json:"project_id,omitempty" nullable:"true" doc:"Without it: all projects that are open to the workspace"`
		URL        string     `json:"url" doc:"Where the messages go. https, unless the administrator has allowed an internal network"`
		EventKinds []string   `json:"event_kinds" maxItems:"100"`
	}
}) (*newWebhook, error) {
	var out newWebhook
	var err error
	out.Body.ID, out.Body.Secret, err = s.Webhooks.Add(ctx, tx, s.sentFrom(ctx), in.Body.ProjectID, in.Body.URL, in.Body.EventKinds)
	return &out, err
}

func (s *Server) changeWebhook(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		URL        *string  `json:"url,omitempty"`
		EventKinds []string `json:"event_kinds,omitempty" maxItems:"100"`
		Enabled    *bool    `json:"enabled,omitempty"`
	}
}) (*struct{}, error) {
	return nil, webhooks.Change(ctx, tx, s.sentFrom(ctx), in.ID, webhooks.Wish{URL: in.Body.URL, Kinds: in.Body.EventKinds, Enabled: in.Body.Enabled})
}

func (s *Server) deleteWebhook(ctx context.Context, tx *db.Tx, in *givenID) (*struct{}, error) {
	return nil, webhooks.Delete(ctx, tx, s.sentFrom(ctx), in.ID)
}

type newSecret struct {
	Body struct {
		Secret string `json:"secret" doc:"It is never shown again. For one day each message has a signature of the old one too"`
	}
}

func (s *Server) changeWebhookSecret(ctx context.Context, tx *db.Tx, in *givenID) (*newSecret, error) {
	var out newSecret
	var err error
	out.Body.Secret, err = s.Webhooks.ChangeSecret(ctx, tx, s.sentFrom(ctx), in.ID)
	return &out, err
}

func (s *Server) testWebhook(ctx context.Context, tx *db.Tx, in *givenID) (*struct{}, error) {
	return nil, webhooks.Test(ctx, tx, s.sentFrom(ctx), in.ID)
}

type delivery struct {
	ID             uuid.UUID  `json:"id" doc:"The header webhook-id of the message"`
	EventKind      string     `json:"event_kind"`
	State          string     `json:"state" enum:"waiting,sent,failed"`
	Attempts       int32      `json:"attempts"`
	ResponseStatus *int32     `json:"response_status" doc:"What the receiver answered last"`
	Problem        *string    `json:"problem" doc:"refused, redirect, no_answer, slow, blocked, certificate, sealed, internal, too_many (5,000 were waiting already), off (the webhook is switched off) or hidden (it may no longer hear of this event)"`
	CreatedAt      time.Time  `json:"created_at"`
	FinishedAt     *time.Time `json:"finished_at"`
	NextAt         *time.Time `json:"next_at" doc:"When a waiting message is sent, or sent again"`
}

type deliveriesAnswer struct {
	Body struct {
		Items []delivery `json:"items" doc:"The newest 50"`
	}
}

func deliveryList(ctx context.Context, tx *db.Tx, in *givenID) (*deliveriesAnswer, error) {
	rows, err := webhooks.Deliveries(ctx, tx, in.ID)
	out := deliveriesAnswer{}
	out.Body.Items = make([]delivery, len(rows))
	for i, d := range rows {
		out.Body.Items[i] = delivery{d.ID, d.EventKind, d.State, d.Attempts, d.ResponseStatus, d.Problem, d.CreatedAt.UTC(), inUTC(d.FinishedAt), nil}
		if d.State == "waiting" {
			out.Body.Items[i].NextAt = new(d.NextAt.UTC())
		}
	}
	return &out, err
}

func retryDelivery(ctx context.Context, tx *db.Tx, in *struct {
	ID         uuid.UUID `path:"id"`
	DeliveryID uuid.UUID `path:"delivery_id"`
}) (*struct{}, error) {
	return nil, webhooks.SendAgain(ctx, tx, in.ID, in.DeliveryID)
}
