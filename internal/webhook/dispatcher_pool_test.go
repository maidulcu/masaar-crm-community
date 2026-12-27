package webhook

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/maidulcu/masaar-crm/internal/repo"
)

// memStore is an in-memory queue whose subscriptions all point at url. Unlike the real one it
// lets every delivery run at once, so tests can reach the dispatcher's own limit.
type memStore struct {
	url, secret string
	retryNow    bool // a retry is due at once instead of at RetryAt

	mu    sync.Mutex
	queue []repo.WebhookDelivery
	busy  map[uuid.UUID]repo.WebhookDelivery
	done  []repo.WebhookResult
}

func (m *memStore) Enqueue(_ context.Context, _ uuid.UUID, event, msgID string, payload []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	secret := m.secret
	if secret == "" {
		secret = "s3cret"
	}
	m.queue = append(m.queue, repo.WebhookDelivery{ID: uuid.New(), Event: event, MessageID: msgID, Payload: payload, SubName: "t", URL: m.url, Secret: secret})
	return 1, nil
}

func (m *memStore) EnqueueOne(ctx context.Context, id uuid.UUID, event, msgID string, payload []byte) error {
	_, err := m.Enqueue(ctx, id, event, msgID, payload)
	return err
}

func (m *memStore) ClaimDeliveries(_ context.Context, limit int, _ time.Duration) ([]repo.WebhookDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := min(limit, len(m.queue))
	out := append([]repo.WebhookDelivery(nil), m.queue[:n]...)
	m.queue = m.queue[n:]
	if m.busy == nil {
		m.busy = map[uuid.UUID]repo.WebhookDelivery{}
	}
	for i := range out {
		out[i].Attempt++
		m.busy[out[i].ID] = out[i]
	}
	return out, nil
}

func (m *memStore) FinishDelivery(_ context.Context, id uuid.UUID, _ int, res repo.WebhookResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if res.RetryAt != nil && m.retryNow {
		m.queue = append(m.queue, m.busy[id])
	}
	delete(m.busy, id)
	m.done = append(m.done, res)
	return nil
}

func (m *memStore) results() []repo.WebhookResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]repo.WebhookResult(nil), m.done...)
}

// newTestDispatcher returns a started dispatcher. The SSRF-safe client refuses loopback, so
// tests talk to httptest servers with a plain transport and the production redirect policy.
func newTestDispatcher(store Store) *Dispatcher {
	d := NewDispatcher(store)
	plain := *d.client
	plain.Transport = http.DefaultTransport
	d.client = &plain
	d.poll = 20 * time.Millisecond
	d.Start()
	return d
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out waiting for webhook deliveries")
}

func TestDispatchDeliversSignedPayload(t *testing.T) {
	got := make(chan *http.Request, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r
		w.WriteHeader(204)
	}))
	defer srv.Close()

	store := &memStore{url: srv.URL}
	d := newTestDispatcher(store)
	d.Dispatch(uuid.New(), EventLeadCreated, map[string]string{"id": "1"})
	waitFor(t, func() bool { return len(store.results()) == 1 })
	d.Shutdown(3 * time.Second)

	r := <-got
	if r.Header.Get("X-Masaar-Event") != EventLeadCreated || !strings.HasPrefix(r.Header.Get("X-Masaar-Signature"), "sha256=") {
		t.Fatalf("headers = %v", r.Header)
	}
	if res := store.results()[0]; !res.Success || res.StatusCode != 204 || res.RetryAt != nil {
		t.Fatalf("result = %+v", res)
	}
}

// A burst of events is sent at most maxInFlight at a time, and all of it is sent.
func TestDispatchIsBounded(t *testing.T) {
	release := make(chan struct{})
	var inFlight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inFlight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		<-release
		inFlight.Add(-1)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	store := &memStore{url: srv.URL}
	d := newTestDispatcher(store)
	const burst = 300
	for i := 0; i < burst; i++ {
		d.Dispatch(uuid.New(), EventLeadCreated, i)
	}
	waitFor(t, func() bool { return inFlight.Load() == maxInFlight })
	time.Sleep(100 * time.Millisecond)
	if p := peak.Load(); p != maxInFlight {
		t.Fatalf("%d concurrent deliveries, limit is %d", p, maxInFlight)
	}
	close(release)
	waitFor(t, func() bool { return len(store.results()) == burst })
	d.Shutdown(10 * time.Second)
	if p := peak.Load(); p > maxInFlight {
		t.Fatalf("%d concurrent deliveries, limit is %d", p, maxInFlight)
	}
}

// After Shutdown events are still queued, for the next start, but nothing is sent.
func TestDispatchAfterShutdownOnlyQueues(t *testing.T) {
	store := &memStore{url: "http://127.0.0.1:1"}
	d := newTestDispatcher(store)
	d.Shutdown(time.Second)
	d.Dispatch(uuid.New(), EventLeadCreated, nil)
	d.Shutdown(time.Second) // idempotent
	time.Sleep(60 * time.Millisecond)
	if len(store.queue) != 1 || len(store.results()) != 0 {
		t.Fatalf("queued %d, sent %d; want 1 and 0", len(store.queue), len(store.results()))
	}
}

// A delivery must not follow a redirect: that would resend the signed payload to another host.
func TestDispatchDoesNotFollowRedirects(t *testing.T) {
	var elsewhere atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
		w.WriteHeader(204)
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()

	store := &memStore{url: srv.URL}
	d := newTestDispatcher(store)
	d.Dispatch(uuid.New(), EventLeadCreated, map[string]string{"id": "1"})
	waitFor(t, func() bool { return len(store.results()) == 1 })
	d.Shutdown(3 * time.Second)

	if n := elsewhere.Load(); n != 0 {
		t.Errorf("payload delivered to the redirect target %d times", n)
	}
	if res := store.results()[0]; res.Success || res.StatusCode != http.StatusTemporaryRedirect || res.RetryAt != nil {
		t.Errorf("result = %+v; want a failed 307 that is not retried", res)
	}
}

// A failing receiver is tried 8 times with growing waits, then given up on.
func TestDispatchRetriesThenGivesUp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	store := &memStore{url: srv.URL, retryNow: true}
	d := newTestDispatcher(store)
	start := time.Now()
	d.Dispatch(uuid.New(), EventLeadCreated, nil)
	waitFor(t, func() bool { return len(store.results()) == len(retryDelays)+1 })
	d.Shutdown(3 * time.Second)

	for i, res := range store.results() {
		if res.Success || res.StatusCode != 500 || res.Error != "HTTP 500" {
			t.Fatalf("attempt %d = %+v", i+1, res)
		}
		if i == len(retryDelays) {
			if res.RetryAt != nil {
				t.Errorf("attempt %d is still retried", i+1)
			}
			continue
		}
		if res.RetryAt == nil {
			t.Fatalf("attempt %d is not retried", i+1)
		}
		if wait := res.RetryAt.Sub(start); wait < retryDelays[i] || wait > retryDelays[i]+10*time.Second {
			t.Errorf("attempt %d retried after %v, want %v", i+1, wait, retryDelays[i])
		}
	}
}
