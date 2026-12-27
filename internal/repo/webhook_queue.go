package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/maidulcu/masaar-crm/internal/tenant"
)

// WebhookDelivery is a queued webhook claimed for sending, with where and how to send it.
type WebhookDelivery struct {
	ID        uuid.UUID
	Event     string
	MessageID string // webhook-id: one per event, the same on every retry and subscriber
	Payload   []byte
	Attempt   int // this attempt's number, from 1
	SubName   string
	URL       string
	Secret    string
}

// WebhookResult is the outcome of one attempt. A nil RetryAt on a failure gives up.
type WebhookResult struct {
	Success    bool
	StatusCode int // 0 when no answer was received
	Error      string
	RetryAt    *time.Time
}

// Enqueue queues an event for every active subscription of the company that listens for it: an
// empty event list or "*" means all events. It reports how many deliveries were queued.
func (r *WebhookRepo) Enqueue(ctx context.Context, companyID uuid.UUID, event, messageID string, payload []byte) (int, error) {
	tag, err := r.db.Exec(ctx, `
		INSERT INTO webhook_deliveries (subscription_id, company_id, event, message_id, payload, status, next_attempt_at)
		SELECT id, company_id, $2, $3, $4, 'pending', NOW()
		  FROM webhook_subscriptions
		 WHERE company_id = $1 AND active
		   AND (events = '' OR string_to_array(REPLACE(events, ' ', ''), ',') && ARRAY[$2::text, '*'])`,
		companyID, event, messageID, payload)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// EnqueueOne queues an event for one active subscription of the caller's company, whatever
// events it listens for. It returns pgx.ErrNoRows when there is no such subscription.
func (r *WebhookRepo) EnqueueOne(ctx context.Context, subscriptionID uuid.UUID, event, messageID string, payload []byte) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `
		INSERT INTO webhook_deliveries (subscription_id, company_id, event, message_id, payload, status, next_attempt_at)
		SELECT id, company_id, $3, $4, $5, 'pending', NOW()
		  FROM webhook_subscriptions WHERE id = $1 AND company_id = $2 AND active`,
		subscriptionID, cid, event, messageID, payload)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// ClaimDeliveries takes up to limit due deliveries for sending, across all companies: it is the
// sender's queue, not a tenant query. Each is locked for lease, so other replicas skip it; if
// this process dies, it becomes due again when the lease ends.
//
// A subscription has at most one delivery in flight. That keeps its events in order when all is
// well, and stops one slow or dead receiver from holding every sender. When more subscriptions
// are due than there are senders, random order gives each a fair turn.
func (r *WebhookRepo) ClaimDeliveries(ctx context.Context, limit int, lease time.Duration) ([]WebhookDelivery, error) {
	rows, err := r.db.Query(ctx, `
		WITH heads AS (
			SELECT DISTINCT ON (d.subscription_id) d.id
			  FROM webhook_deliveries d
			  JOIN webhook_subscriptions s ON s.id = d.subscription_id AND s.active
			 WHERE d.status = 'pending' AND d.next_attempt_at <= NOW()
			   AND NOT EXISTS (SELECT 1 FROM webhook_deliveries f
			                    WHERE f.subscription_id = d.subscription_id AND f.status = 'pending' AND f.locked_until > NOW())
			 ORDER BY d.subscription_id, d.next_attempt_at, d.created_at
		), due AS (
			SELECT id FROM webhook_deliveries
			 WHERE id IN (SELECT id FROM heads)
			   AND status = 'pending' AND next_attempt_at <= NOW()
			   AND (locked_until IS NULL OR locked_until <= NOW())
			 ORDER BY random()
			 LIMIT $1
			   FOR UPDATE SKIP LOCKED
		)
		UPDATE webhook_deliveries d
		   SET locked_until = NOW() + $2 * INTERVAL '1 second', attempts = d.attempts + 1
		  FROM due, webhook_subscriptions s
		 WHERE d.id = due.id AND s.id = d.subscription_id
		RETURNING d.id, d.event, d.message_id, d.payload::text, d.attempts, s.name, s.url, s.secret`,
		limit, lease.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (WebhookDelivery, error) {
		var d WebhookDelivery
		var payload string
		err := row.Scan(&d.ID, &d.Event, &d.MessageID, &payload, &d.Attempt, &d.SubName, &d.URL, &d.Secret)
		d.Payload = []byte(payload)
		return d, err
	})
}

// FinishDelivery stores the outcome of an attempt. It does nothing if the attempt lost its
// lease and another sender has since claimed the delivery.
func (r *WebhookRepo) FinishDelivery(ctx context.Context, id uuid.UUID, attempt int, res WebhookResult) error {
	status := "failed"
	switch {
	case res.Success:
		status = "success"
	case res.RetryAt != nil:
		status = "pending"
	}
	_, err := r.db.Exec(ctx, `
		WITH done AS (
			UPDATE webhook_deliveries
			   SET status = $3, response_code = NULLIF($4, 0), last_error = $5, next_attempt_at = $6,
			       locked_until = NULL, delivered_at = CASE WHEN $3 = 'success' THEN NOW() END
			 WHERE id = $1 AND attempts = $2 AND status = 'pending'
			RETURNING subscription_id
		)
		UPDATE webhook_subscriptions s
		   SET last_fired_at = CASE WHEN $3 = 'success' THEN NOW() ELSE s.last_fired_at END,
		       failure_count = CASE WHEN $3 = 'success' THEN 0 ELSE s.failure_count + 1 END
		  FROM done WHERE s.id = done.subscription_id`,
		id, attempt, status, res.StatusCode, res.Error, res.RetryAt)
	return err
}

// PruneDeliveries deletes deliveries created before the given time and reports how many went.
// Payloads hold contact details, so they are not kept forever.
func (r *WebhookRepo) PruneDeliveries(ctx context.Context, before time.Time) (int64, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM webhook_deliveries WHERE created_at < $1`, before)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
