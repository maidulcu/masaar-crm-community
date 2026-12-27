package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/maidulcu/masaar-crm/internal/repo"
	"github.com/maidulcu/masaar-crm/internal/safehttp"
)

// Supported event names — use these constants in handlers.
const (
	EventLeadCreated      = "lead.created"
	EventLeadStageChanged = "lead.stage_changed"
	EventLeadWon          = "lead.won"
	EventLeadLost         = "lead.lost"
	EventPaymentReceived  = "payment.received"
	EventLeaseSigned      = "lease.signed"
	EventContactCreated   = "contact.created"
	EventTest             = "webhook.test"
)

// KnownEvent reports whether a subscription may name event: a supported event (including the
// reserved ones) or "*" for all.
func KnownEvent(event string) bool {
	switch event {
	case "*", EventLeadCreated, EventLeadStageChanged, EventLeadWon, EventLeadLost,
		EventPaymentReceived, EventLeaseSigned, EventContactCreated, EventTest:
		return true
	}
	return false
}

// EventInfo describes an event Masaar sends, for the docs and the OpenAPI webhooks section.
type EventInfo struct {
	Name, Description string
	Data              map[string]any // JSON Schema of the "data" field
}

var (
	uuidProp   = map[string]any{"type": "string", "format": "uuid"}
	stringProp = map[string]any{"type": "string"}
)

// SentEvents are the events Masaar sends today. payment.received, lease.signed and
// contact.created are reserved names that nothing sends yet.
var SentEvents = []EventInfo{
	{EventLeadCreated, "A lead was created: in the app, through the API, the lead intake or a portal.", map[string]any{
		"type": "object", "required": []any{"lead_id", "contact_id", "source"},
		"properties": map[string]any{
			"lead_id": uuidProp, "contact_id": uuidProp, "stage": stringProp, "source": stringProp,
			"deal_value":      map[string]any{"type": "number"},
			"contact":         map[string]any{"type": "object", "properties": map[string]any{"name": stringProp, "phone": stringProp}},
			"external_source": stringProp, "external_ref": stringProp,
		},
	}},
	{EventLeadStageChanged, "A lead moved to another pipeline stage.", stageData},
	{EventLeadWon, "A lead moved to a won stage (sent after lead.stage_changed).", stageData},
	{EventLeadLost, "A lead moved to a lost stage (sent after lead.stage_changed).", stageData},
	{EventTest, "A test ping from POST /api/v1/settings/webhooks/{id}/test.", map[string]any{"type": "object"}},
}

var stageData = map[string]any{
	"type": "object", "required": []any{"lead_id", "stage", "previous_stage"},
	"properties": map[string]any{"lead_id": uuidProp, "stage": stringProp, "previous_stage": stringProp},
}

// Payload is the envelope sent to registered webhook URLs. "type" is the Standard Webhooks
// name for the event; "event" carries the same value for receivers written before it.
type Payload struct {
	Type      string      `json:"type"`
	Event     string      `json:"event"`
	Timestamp string      `json:"timestamp"`
	Data      interface{} `json:"data"`
}

const (
	// maxInFlight bounds how many deliveries this process sends at once.
	maxInFlight = 8
	// pollInterval is how soon a delivery queued by another replica, or a due retry, is noticed.
	// Events queued by this process are sent at once.
	pollInterval = 5 * time.Second
	// requestTimeout bounds one attempt; the lease must outlast it comfortably.
	requestTimeout = 10 * time.Second
	deliveryLease  = 2 * time.Minute
	// storeTimeout bounds one queue query, so a slow database cannot hold up a request.
	storeTimeout = 5 * time.Second
)

// retryDelays is the wait after each failed attempt: 8 attempts over about 21 hours. A receiver
// that is down for a night still gets its events.
var retryDelays = []time.Duration{
	5 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour,
}

// Store is the delivery queue, kept in the database by repo.WebhookRepo.
type Store interface {
	Enqueue(ctx context.Context, companyID uuid.UUID, event, messageID string, payload []byte) (int, error)
	EnqueueOne(ctx context.Context, subscriptionID uuid.UUID, event, messageID string, payload []byte) error
	ClaimDeliveries(ctx context.Context, limit int, lease time.Duration) ([]repo.WebhookDelivery, error)
	FinishDelivery(ctx context.Context, id uuid.UUID, attempt int, res repo.WebhookResult) error
}

// Dispatcher queues outbound webhooks for CRM events and sends them. The queue is in the
// database: a restart loses nothing, and several replicas share the work. Delivery is at least
// once (a sender that dies after sending is repeated), so receivers skip repeated webhook-ids.
type Dispatcher struct {
	store  Store
	client *http.Client
	poll   time.Duration

	wake  chan struct{} // something may be due
	slots chan struct{} // one token per delivery in flight

	stopOnce sync.Once
	stop     chan struct{}
	wg       sync.WaitGroup
}

// NewDispatcher returns a dispatcher that queues events. Call Start to also send them.
func NewDispatcher(store Store) *Dispatcher {
	client := safehttp.NewClient(requestTimeout) // refuses internal addresses (SSRF)
	// A delivery goes to the registered URL only: a redirect would resend the signed payload to
	// another host. The 3xx is recorded as a failed delivery, so the owner sees it and fixes the URL.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Dispatcher{
		store:  store,
		client: client,
		poll:   pollInterval,
		wake:   make(chan struct{}, 1),
		slots:  make(chan struct{}, maxInFlight),
		stop:   make(chan struct{}),
	}
}

// Dispatch queues event for the company's subscriptions. It never fails the caller: a problem
// is logged. data is JSON-serialisable and becomes the "data" field in the payload.
func (d *Dispatcher) Dispatch(companyID uuid.UUID, event string, data interface{}) {
	msgID, body, err := envelope(event, data)
	if err != nil {
		log.Printf("webhook dispatcher: marshal payload: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	n, err := d.store.Enqueue(ctx, companyID, event, msgID, body)
	if err != nil {
		log.Printf("webhook dispatcher: queue %s: %v", event, err)
		return
	}
	if n > 0 {
		d.signal()
	}
}

// DispatchTo queues event for one subscription of the caller's company, whatever events it
// listens for. It returns pgx.ErrNoRows when there is no such subscription.
func (d *Dispatcher) DispatchTo(ctx context.Context, subscriptionID uuid.UUID, event string, data interface{}) error {
	msgID, body, err := envelope(event, data)
	if err != nil {
		return err
	}
	if err := d.store.EnqueueOne(ctx, subscriptionID, event, msgID, body); err != nil {
		return err
	}
	d.signal()
	return nil
}

func envelope(event string, data interface{}) (msgID string, body []byte, err error) {
	body, err = json.Marshal(Payload{
		Type:      event,
		Event:     event,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Data:      data,
	})
	return "msg_" + uuid.NewString(), body, err
}

// signal wakes the sender without blocking; one pending wake-up is enough.
func (d *Dispatcher) signal() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// Start sends queued deliveries until Shutdown.
func (d *Dispatcher) Start() {
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		tick := time.NewTicker(d.poll)
		defer tick.Stop()
		for {
			d.sendDue()
			select {
			case <-d.stop:
				return
			case <-d.wake:
			case <-tick.C:
			}
		}
	}()
}

// Shutdown stops claiming deliveries and waits up to timeout for those in flight. Whatever is
// still queued is sent after the next start.
func (d *Dispatcher) Shutdown(timeout time.Duration) {
	d.stopOnce.Do(func() { close(d.stop) })
	done := make(chan struct{})
	go func() { d.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
		log.Printf("webhook dispatcher: shutdown timed out with deliveries still running")
	}
}

// sendDue claims as many due deliveries as there are free slots and sends them in the
// background. Each one that finishes wakes the sender to claim the next.
func (d *Dispatcher) sendDue() {
	select {
	case <-d.stop:
		return
	default:
	}
	free := cap(d.slots) - len(d.slots) // only this goroutine takes slots, so this can only grow
	if free == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	due, err := d.store.ClaimDeliveries(ctx, free, deliveryLease)
	if err != nil {
		log.Printf("webhook dispatcher: claim deliveries: %v", err)
		return
	}
	for _, dl := range due {
		d.slots <- struct{}{}
		d.wg.Add(1)
		go func(dl repo.WebhookDelivery) {
			defer d.wg.Done()
			d.deliver(dl)
			<-d.slots
			d.signal()
		}(dl)
	}
}

// deliver makes one attempt and records its outcome.
func (d *Dispatcher) deliver(dl repo.WebhookDelivery) {
	res, permanent := d.send(dl)
	if !res.Success {
		log.Printf("webhook [%s] %s attempt %d: %s", dl.SubName, dl.Event, dl.Attempt, res.Error)
		if !permanent && dl.Attempt <= len(retryDelays) {
			at := time.Now().Add(retryDelays[dl.Attempt-1])
			res.RetryAt = &at
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := d.store.FinishDelivery(ctx, dl.ID, dl.Attempt, res); err != nil {
		log.Printf("webhook dispatcher: record delivery %s: %v", dl.ID, err) // retried when the lease ends
	}
}

// send posts a signed webhook once. permanent reports a failure that a retry cannot fix.
func (d *Dispatcher) send(dl repo.WebhookDelivery) (res repo.WebhookResult, permanent bool) {
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, dl.URL, bytes.NewReader(dl.Payload))
	if err != nil {
		return repo.WebhookResult{Error: truncate(err.Error())}, true
	}

	// Standard Webhooks (https://www.standardwebhooks.com): the timestamp is the attempt's,
	// so a receiver's replay window also accepts retries.
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("webhook-id", dl.MessageID)
	req.Header.Set("webhook-timestamp", ts)
	req.Header.Set("webhook-signature", SignStandard(signingKey(dl.Secret), dl.MessageID, ts, dl.Payload))
	// Masaar's original headers, kept for receivers that verify them.
	req.Header.Set("X-Masaar-Signature", "sha256="+sign(dl.Payload, dl.Secret))
	req.Header.Set("X-Masaar-Event", dl.Event)
	req.Header.Set("X-Masaar-Delivery", dl.MessageID)
	req.Header.Set("User-Agent", "Masaar-CRM-Webhooks/1.0")

	resp, err := d.client.Do(req)
	if err != nil {
		return repo.WebhookResult{Error: truncate(err.Error())}, false
	}
	// Drain (a bounded amount) so the connection can be reused.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()

	res.StatusCode = resp.StatusCode
	res.Success = resp.StatusCode >= 200 && resp.StatusCode < 300
	if !res.Success {
		res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	// Redirects are not followed, so a retry would get the same answer.
	return res, resp.StatusCode >= 300 && resp.StatusCode < 400
}

// truncate keeps a stored error message short and valid UTF-8.
func truncate(s string) string {
	if len(s) > 500 {
		s = s[:500]
	}
	return strings.ToValidUTF8(s, "")
}

// sign computes the legacy X-Masaar-Signature value: hex HMAC-SHA256 of body, keyed with the
// secret string as is.
func sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// signingKey derives the Standard Webhooks key from a subscription secret the way the standard
// libraries do: drop a "whsec_" prefix, then base64-decode. Secrets created before whsec_
// (64 hex characters) are valid base64 too, so those libraries accept them unchanged.
func signingKey(secret string) []byte {
	s := strings.TrimPrefix(secret, "whsec_")
	if key, err := base64.StdEncoding.DecodeString(s); err == nil && len(key) > 0 {
		return key
	}
	return []byte(s)
}

// SignStandard returns the webhook-signature header value: "v1," + base64 HMAC-SHA256 of
// "<msgID>.<timestamp>.<body>".
func SignStandard(key []byte, msgID, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msgID + "." + timestamp + "."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// GenerateSecret creates a new subscription secret: "whsec_" + 32 random bytes, base64.
func GenerateSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate secret: %w", err)
	}
	return "whsec_" + base64.StdEncoding.EncodeToString(b), nil
}
