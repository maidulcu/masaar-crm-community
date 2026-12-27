package webhook

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maidulcu/masaar-crm/internal/repo"
	"github.com/maidulcu/masaar-crm/internal/tenant"
	"github.com/maidulcu/masaar-crm/internal/testdb"
)

// The queue is shared by all companies, so claims in these tests see each other's rows. They
// all live in this package, and do not run in parallel, for that reason.
type queueEnv struct {
	t    *testing.T
	pool *pgxpool.Pool
	repo *repo.WebhookRepo
}

func newQueueEnv(t *testing.T) *queueEnv {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	testdb.Migrate(t, url)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return &queueEnv{t: t, pool: pool, repo: repo.NewWebhookRepo(pool)}
}

func (e *queueEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

func (e *queueEnv) company() uuid.UUID {
	id := uuid.New()
	e.exec(`INSERT INTO companies (id, name, subdomain) VALUES ($1, 'Hooks', $2)`, id, "wh-"+id.String()[:8])
	e.t.Cleanup(func() {
		e.exec(`DELETE FROM webhook_subscriptions WHERE company_id = $1`, id)
		e.exec(`DELETE FROM companies WHERE id = $1`, id)
	})
	return id
}

func (e *queueEnv) sub(company uuid.UUID, url, events string) uuid.UUID {
	e.t.Helper()
	s, err := e.repo.Create(context.Background(), company, "s", url, events, "s3cret")
	if err != nil {
		e.t.Fatal(err)
	}
	return s.ID
}

func (e *queueEnv) enqueue(company uuid.UUID, event string) int {
	e.t.Helper()
	n, err := e.repo.Enqueue(context.Background(), company, event, "msg_"+uuid.NewString(), []byte(`{"type":"x"}`))
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *queueEnv) claim(limit int) []repo.WebhookDelivery {
	e.t.Helper()
	out, err := e.repo.ClaimDeliveries(context.Background(), limit, time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *queueEnv) count(where string, args ...any) (n int) {
	e.t.Helper()
	if err := e.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM webhook_deliveries WHERE `+where, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestEnqueueMatchesSubscriptions(t *testing.T) {
	e := newQueueEnv(t)
	for events, want := range map[string]int{
		"": 1, "*": 1, "lead.created": 1, "lead.won, lead.created": 1, "lead.won": 0, "lead.created.extra": 0,
	} {
		co := e.company()
		e.sub(co, "https://example.com", events)
		if got := e.enqueue(co, EventLeadCreated); got != want {
			t.Errorf("events %q: queued %d, want %d", events, got, want)
		}
	}
	a, b := e.company(), e.company()
	sub := e.sub(a, "https://example.com", "")
	if n := e.enqueue(b, EventLeadCreated); n != 0 {
		t.Error("B's event was queued for A's webhook")
	}
	e.exec(`UPDATE webhook_subscriptions SET active = FALSE WHERE id = $1`, sub)
	if n := e.enqueue(a, EventLeadCreated); n != 0 {
		t.Error("event queued for an inactive webhook")
	}
}

// A test event reaches the chosen webhook whatever it listens for, and only its own company's.
func TestDispatchToOneSubscription(t *testing.T) {
	e := newQueueEnv(t)
	a, b := e.company(), e.company()
	sub, other := e.sub(a, "https://example.com", "lead.created"), e.sub(a, "https://example.com", "")
	d := NewDispatcher(e.repo)
	if err := d.DispatchTo(tenant.With(context.Background(), b), sub, EventTest, nil); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("B tested A's webhook: %v", err)
	}
	if err := d.DispatchTo(tenant.With(context.Background(), a), sub, EventTest, nil); err != nil {
		t.Fatal(err)
	}
	if e.count(`subscription_id = $1 AND event = 'webhook.test'`, sub) != 1 || e.count(`subscription_id = $1`, other) != 0 {
		t.Error("the test event did not go to exactly the chosen webhook")
	}
}

func TestClaimAndFinish(t *testing.T) {
	e := newQueueEnv(t)
	ctx := context.Background()
	co := e.company()
	sub := e.sub(co, "https://example.com", "")
	e.enqueue(co, EventLeadCreated)
	e.enqueue(co, EventLeadWon)
	// History from before the queue has no due time and is never sent.
	e.exec(`INSERT INTO webhook_deliveries (subscription_id, company_id, event, payload, status) VALUES ($1,$2,'old','{}','pending')`, sub, co)

	first := e.claim(10)
	if len(first) != 1 || first[0].Event != EventLeadCreated || first[0].Attempt != 1 {
		t.Fatalf("claimed %+v; want only the oldest event", first)
	}
	if again := e.claim(10); len(again) != 0 {
		t.Fatalf("claimed %d more while one is in flight", len(again))
	}

	// The sender dies: when its lease ends the delivery is claimed again, and the late result of
	// the first attempt no longer counts.
	e.exec(`UPDATE webhook_deliveries SET locked_until = NOW() - INTERVAL '1 second' WHERE id = $1`, first[0].ID)
	second := e.claim(10)
	if len(second) != 1 || second[0].ID != first[0].ID || second[0].Attempt != 2 || second[0].MessageID != first[0].MessageID {
		t.Fatalf("after the lease ended claimed %+v", second)
	}
	if err := e.repo.FinishDelivery(ctx, first[0].ID, 1, repo.WebhookResult{Success: true, StatusCode: 200}); err != nil {
		t.Fatal(err)
	}
	if e.count(`id = $1 AND status = 'pending'`, first[0].ID) != 1 {
		t.Fatal("a stale attempt finished the delivery")
	}

	// A failed attempt waits, and does not hold up the next event.
	later := time.Now().Add(time.Hour)
	if err := e.repo.FinishDelivery(ctx, first[0].ID, 2, repo.WebhookResult{StatusCode: 500, Error: "HTTP 500", RetryAt: &later}); err != nil {
		t.Fatal(err)
	}
	next := e.claim(10)
	if len(next) != 1 || next[0].Event != EventLeadWon {
		t.Fatalf("claimed %+v; want lead.won", next)
	}
	subs, err := e.repo.List(ctx, co)
	if err != nil || subs[0].FailureCount != 1 || subs[0].LastFiredAt != nil {
		t.Fatalf("after a failure: %+v, %v", subs, err)
	}
	if err := e.repo.FinishDelivery(ctx, next[0].ID, 1, repo.WebhookResult{Success: true, StatusCode: 204}); err != nil {
		t.Fatal(err)
	}
	if subs, _ = e.repo.List(ctx, co); subs[0].FailureCount != 0 || subs[0].LastFiredAt == nil {
		t.Fatalf("after a success: %+v", subs)
	}
	if e.count(`subscription_id = $1 AND event = 'old' AND attempts = 0`, sub) != 1 {
		t.Error("history was sent")
	}
}

// Events queued before a restart are sent after it, each exactly once, with two replicas
// working the same queue, and one at a time per subscription.
func TestQueueSurvivesRestartAndSharesWork(t *testing.T) {
	e := newQueueEnv(t)
	var mu sync.Mutex
	seen, busy, overlap := map[string]int{}, map[string]bool{}, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		mu.Lock()
		seen[r.Header.Get("webhook-id")]++
		overlap = overlap || busy[r.URL.Path]
		busy[r.URL.Path] = true
		mu.Unlock()
		time.Sleep(2 * time.Millisecond)
		mu.Lock()
		busy[r.URL.Path] = false
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer srv.Close()

	const companies, events = 5, 12
	before := NewDispatcher(e.repo) // queues, but stops before sending anything
	var ids []uuid.UUID
	for i := 0; i < companies; i++ {
		co := e.company()
		ids = append(ids, co)
		e.sub(co, srv.URL+"/"+co.String(), "*")
		for n := 0; n < events; n++ {
			before.Dispatch(co, EventLeadCreated, map[string]int{"n": n})
		}
	}
	before.Shutdown(time.Second)

	a, b := newTestDispatcher(e.repo), newTestDispatcher(e.repo)
	waitFor(t, func() bool { return e.count(`company_id = ANY($1) AND status = 'success'`, ids) == companies*events })
	a.Shutdown(5 * time.Second)
	b.Shutdown(5 * time.Second)

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != companies*events {
		t.Errorf("%d events received, want %d", len(seen), companies*events)
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("%s received %d times", id, n)
		}
	}
	if overlap {
		t.Error("a subscription had two requests at once")
	}
}

func TestPruneDeliveries(t *testing.T) {
	e := newQueueEnv(t)
	co := e.company()
	sub := e.sub(co, "https://example.com", "")
	e.enqueue(co, EventLeadCreated)
	e.enqueue(co, EventLeadWon)
	e.exec(`UPDATE webhook_deliveries SET created_at = NOW() - INTERVAL '31 days' WHERE subscription_id = $1 AND event = 'lead.won'`, sub)
	if n, err := e.repo.PruneDeliveries(context.Background(), time.Now().AddDate(0, 0, -30)); err != nil || n < 1 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	if e.count(`subscription_id = $1`, sub) != 1 || e.count(`subscription_id = $1 AND event = 'lead.created'`, sub) != 1 {
		t.Error("pruning removed the wrong rows")
	}
}
