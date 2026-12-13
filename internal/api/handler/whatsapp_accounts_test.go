package handler

// Tests of per-company WhatsApp numbers (Embedded Signup) against a real database: connecting,
// routing inbound webhooks to the owning company, sending with that company's token, and
// disconnecting. Skipped unless TEST_DATABASE_URL is set.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maidulcu/masaar-crm/internal/config"
	"github.com/maidulcu/masaar-crm/internal/domain"
	"github.com/maidulcu/masaar-crm/internal/repo"
	"github.com/maidulcu/masaar-crm/internal/secretbox"
	"github.com/maidulcu/masaar-crm/internal/tenant"
	"github.com/maidulcu/masaar-crm/internal/testdb"
	"github.com/maidulcu/masaar-crm/internal/whatsapp"
	"github.com/maidulcu/masaar-crm/internal/ws"
)

// fakeOnboarder stands in for Meta's Embedded Signup endpoints.
type fakeOnboarder struct {
	mu           sync.Mutex
	token        string
	numbers      []whatsapp.PhoneNumber
	registered   []string
	unsubscribed []string
}

func (f *fakeOnboarder) ExchangeCode(_ context.Context, code string) (string, error) {
	if code != "good-code" {
		return "", fmt.Errorf("bad code")
	}
	return f.token, nil
}
func (f *fakeOnboarder) Subscribe(context.Context, string, string) error { return nil }
func (f *fakeOnboarder) Unsubscribe(_ context.Context, waba, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unsubscribed = append(f.unsubscribed, waba)
	return nil
}
func (f *fakeOnboarder) Register(_ context.Context, pnid, _, pin string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(pin) != 6 {
		return fmt.Errorf("bad pin %q", pin)
	}
	f.registered = append(f.registered, pnid)
	return nil
}
func (f *fakeOnboarder) Numbers(context.Context, string, string) ([]whatsapp.PhoneNumber, error) {
	return f.numbers, nil
}

// sendRecorder is the Graph API /messages endpoint; it records which number and token sent.
type sendRecorder struct {
	srv  *httptest.Server
	mu   sync.Mutex
	sent []string // "<phone number id> <bearer token>"
}

func newSendRecorder(t *testing.T) *sendRecorder {
	r := &sendRecorder{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		pnid := strings.TrimSuffix(strings.TrimPrefix(req.URL.Path, "/"), "/messages")
		r.mu.Lock()
		r.sent = append(r.sent, pnid+" "+strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
		n := len(r.sent)
		r.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]string{{"id": fmt.Sprintf("wamid.S%d", n)}}})
	}))
	t.Cleanup(r.srv.Close)
	return r
}

type waAccountsEnv struct {
	app         *fiber.App
	pool        *pgxpool.Pool
	deployCo    uuid.UUID // APP_COMPANY_ID, owns the environment number
	tenantCo    uuid.UUID // a hosted company that connects its own number
	meta        *fakeOnboarder
	sends       *sendRecorder
	ownNumber   string
	deployPNID  string
	accountsRpo *repo.WAAccountRepo
	senders     *whatsapp.Router
}

func newWAAccountsEnv(t *testing.T) *waAccountsEnv {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	testdb.Migrate(t, url)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	mkCompany := func() uuid.UUID {
		id := uuid.New()
		for _, q := range []string{
			`INSERT INTO companies (id, name, subdomain) VALUES ($1::uuid, 'WA acct test', 'waa-' || substr($1::uuid::text,1,8))`,
			`INSERT INTO company_settings (company_id, name, vat_number, business_address) VALUES ($1::uuid, 'WA acct test', '', '')`,
			`INSERT INTO users (id, company_id, name, email, password_hash, role) VALUES ($1::uuid, $1::uuid, 'Admin', $1::uuid::text || '@test.local', 'x', 'admin')`,
		} {
			if _, err := pool.Exec(ctx, q, id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	deployCo, tenantCo := mkCompany(), mkCompany()
	t.Cleanup(func() {
		c := context.Background()
		for _, co := range []uuid.UUID{deployCo, tenantCo} {
			for _, q := range []string{
				`DELETE FROM whatsapp_outbound WHERE company_id = $1`,
				`DELETE FROM whatsapp_messages WHERE thread_id IN (SELECT id FROM whatsapp_threads WHERE company_id = $1)`,
				`DELETE FROM whatsapp_threads WHERE company_id = $1`,
				`DELETE FROM communication_history WHERE company_id = $1`,
				`DELETE FROM contacts WHERE company_id = $1`,
				`DELETE FROM audit_logs WHERE company_id = $1`,
				`DELETE FROM wa_accounts WHERE company_id = $1`,
				`DELETE FROM users WHERE company_id = $1`,
				`DELETE FROM company_settings WHERE company_id = $1`,
				`DELETE FROM companies WHERE id = $1`,
			} {
				_, _ = pool.Exec(c, q, co)
			}
		}
	})

	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)
	e := &waAccountsEnv{
		pool: pool, deployCo: deployCo, tenantCo: tenantCo,
		ownNumber: "7" + suffix, deployPNID: "8" + suffix,
		sends: newSendRecorder(t),
	}
	e.meta = &fakeOnboarder{token: "token-of-tenant", numbers: []whatsapp.PhoneNumber{
		{ID: e.ownNumber, DisplayPhoneNumber: "+971 50 123 4567", VerifiedName: "Tenant Realty"},
	}}

	box, err := secretbox.New("whatsapp-token", "test-key")
	if err != nil {
		t.Fatal(err)
	}
	e.accountsRpo = repo.NewWAAccountRepo(pool)
	deploySender := whatsapp.NewSender(&whatsapp.SenderConfig{BaseURL: e.sends.srv.URL, PhoneNumberID: e.deployPNID, AccessToken: "deploy-token"})
	senders := &whatsapp.Router{Deployment: deploySender, DeploymentCompany: deployCo, Accounts: e.accountsRpo, Tokens: box}
	e.senders = senders

	cfg := &config.Config{WAAppSecret: waTestSecret, AppCompanyID: deployCo.String(), WAPhoneNumberID: e.deployPNID}
	waRepo := repo.NewWhatsAppRepo(pool)
	comms := repo.NewCommunicationHistoryRepo(pool)
	media := NewWAMediaService(senders, nil, waRepo, 1)
	wa := NewWhatsAppHandler(waRepo, repo.NewContactRepo(pool), repo.NewWhatsAppOutboundRepo(pool), comms, media, nil, ws.NewHub(), cfg).
		UseAccounts(e.accountsRpo)
	out := NewWhatsAppOutboundHandler(senders, repo.NewWhatsAppOutboundRepo(pool), waRepo, comms, media)
	acc := NewWhatsAppAccountsHandler(e.accountsRpo, e.meta, box, repo.NewAuditLogRepo(pool), WASignupConfig{Enabled: true, AppID: "1", ConfigID: "2"})

	e.app = fiber.New()
	e.app.Post("/webhooks/whatsapp", wa.Receive)
	for prefix, company := range map[string]uuid.UUID{"/deploy": deployCo, "/tenant": tenantCo} {
		company := company
		g := e.app.Group(prefix, func(c *fiber.Ctx) error {
			c.Locals("user_id", company) // each company's admin has the company's id
			c.Locals("company_id", company.String())
			return c.Next()
		})
		g.Get("/settings/whatsapp", acc.Get)
		g.Post("/settings/whatsapp/embedded-signup", acc.Connect)
		g.Post("/settings/whatsapp/accounts/:id/disconnect", acc.Disconnect)
		g.Post("/threads/:id/send-message", out.SendMessage)
	}
	return e
}

func (e *waAccountsEnv) call(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (e *waAccountsEnv) webhook(t *testing.T, body string) int {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(waTestSecret))
	mac.Write([]byte(body))
	req := httptest.NewRequest("POST", "/webhooks/whatsapp", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := e.app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

func inboundTo(pnid, from, msgID string) string {
	return fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"id":"W","changes":[{"field":"messages","value":{
		"messaging_product":"whatsapp","metadata":{"phone_number_id":%q},
		"contacts":[{"profile":{"name":"Buyer"},"wa_id":%q}],
		"messages":[{"from":%q,"id":%q,"timestamp":"1700000000","type":"text","text":{"body":"hi"}}]}}]}]}`, pnid, from, from, msgID)
}

func (e *waAccountsEnv) threadOf(t *testing.T, company uuid.UUID, phone string) string {
	t.Helper()
	var id string
	err := e.pool.QueryRow(context.Background(), `SELECT t.id FROM whatsapp_threads t JOIN contacts c ON c.id = t.contact_id
		WHERE t.company_id = $1 AND c.phone_wa LIKE '%' || $2`, company, phone).Scan(&id)
	if err != nil {
		t.Fatalf("thread for %s in company %s: %v", phone, company, err)
	}
	return id
}

func (e *waAccountsEnv) contactCount(t *testing.T, company uuid.UUID) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM contacts WHERE company_id = $1`, company).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWAAccounts_ConnectRouteSendDisconnect(t *testing.T) {
	e := newWAAccountsEnv(t)
	connect := fmt.Sprintf(`{"code":"good-code","waba_id":"555","business_id":"444","phone_number_id":%q}`, e.ownNumber)

	// A bad code or a number that is not on the account is refused.
	if st, _ := e.call(t, "POST", "/tenant/settings/whatsapp/embedded-signup", strings.Replace(connect, "good-code", "stale", 1)); st != http.StatusBadGateway {
		t.Fatalf("stale code = %d, want 502", st)
	}
	if st, _ := e.call(t, "POST", "/tenant/settings/whatsapp/embedded-signup", `{"code":"good-code","waba_id":"555","phone_number_id":"123"}`); st != http.StatusUnprocessableEntity {
		t.Fatalf("foreign number = %d, want 422", st)
	}

	st, acct := e.call(t, "POST", "/tenant/settings/whatsapp/embedded-signup", connect)
	if st != http.StatusCreated {
		t.Fatalf("connect = %d %v", st, acct)
	}
	if acct["own_token"] != true || acct["phone_e164"] != "+971501234567" || acct["display_name"] != "Tenant Realty" {
		t.Fatalf("account = %v", acct)
	}
	if len(e.meta.registered) != 1 {
		t.Fatalf("number registered %d times, want 1", len(e.meta.registered))
	}
	var sealed string
	_ = e.pool.QueryRow(context.Background(), `SELECT access_token_enc FROM wa_accounts WHERE id = $1`, acct["id"]).Scan(&sealed)
	if sealed == "" || strings.Contains(sealed, "token-of-tenant") {
		t.Fatalf("token stored as %q, want it sealed", sealed)
	}

	// Another company cannot take the same number.
	if st, _ := e.call(t, "POST", "/deploy/settings/whatsapp/embedded-signup", connect); st != http.StatusConflict {
		t.Fatalf("second company connect = %d, want 409", st)
	}

	// Inbound for the connected number lands in the tenant company only.
	if got := e.webhook(t, inboundTo(e.ownNumber, "971501112233", "wamid.T1")); got != 200 {
		t.Fatalf("webhook = %d", got)
	}
	if e.contactCount(t, e.tenantCo) != 1 || e.contactCount(t, e.deployCo) != 0 {
		t.Fatalf("contacts tenant=%d deploy=%d, want 1/0", e.contactCount(t, e.tenantCo), e.contactCount(t, e.deployCo))
	}
	// The deployment number still belongs to the deployment company; unknown numbers are dropped.
	_ = e.webhook(t, inboundTo(e.deployPNID, "971501114455", "wamid.D1"))
	_ = e.webhook(t, inboundTo("999000111", "971501116677", "wamid.X1"))
	if e.contactCount(t, e.deployCo) != 1 || e.contactCount(t, e.tenantCo) != 1 {
		t.Fatalf("after deployment + unknown webhooks: deploy=%d tenant=%d, want 1/1", e.contactCount(t, e.deployCo), e.contactCount(t, e.tenantCo))
	}

	// Replies go out from each company's own number with its own token.
	tenantThread := e.threadOf(t, e.tenantCo, "501112233")
	if st, body := e.call(t, "POST", "/tenant/threads/"+tenantThread+"/send-message", `{"message":"hello"}`); st != http.StatusCreated {
		t.Fatalf("tenant send = %d %v", st, body)
	}
	deployThread := e.threadOf(t, e.deployCo, "501114455")
	if st, body := e.call(t, "POST", "/deploy/threads/"+deployThread+"/send-message", `{"message":"hello"}`); st != http.StatusCreated {
		t.Fatalf("deploy send = %d %v", st, body)
	}
	want := []string{e.ownNumber + " token-of-tenant", e.deployPNID + " deploy-token"}
	if fmt.Sprint(e.sends.sent) != fmt.Sprint(want) {
		t.Fatalf("sent = %v, want %v", e.sends.sent, want)
	}

	// Disconnecting drops the token, stops sending and stops routing.
	st, after := e.call(t, "POST", "/tenant/settings/whatsapp/accounts/"+acct["id"].(string)+"/disconnect", "")
	if st != 200 || after["status"] != string(domain.WAAccountLoggedOut) || after["own_token"] != false {
		t.Fatalf("disconnect = %d %v", st, after)
	}
	if len(e.meta.unsubscribed) != 1 {
		t.Fatalf("unsubscribed %v, want once", e.meta.unsubscribed)
	}
	if st, _ := e.call(t, "POST", "/tenant/threads/"+tenantThread+"/send-message", `{"message":"again"}`); st != http.StatusServiceUnavailable {
		t.Fatalf("send after disconnect = %d, want 503", st)
	}
	_ = e.webhook(t, inboundTo(e.ownNumber, "971501118899", "wamid.T2"))
	if e.contactCount(t, e.tenantCo) != 1 || e.contactCount(t, e.deployCo) != 1 {
		t.Fatal("a message for a disconnected number was stored")
	}

	// Connecting again reuses the row, so the old conversation is attached to it.
	st, again := e.call(t, "POST", "/tenant/settings/whatsapp/embedded-signup", connect)
	if st != http.StatusCreated || again["id"] != acct["id"] {
		t.Fatalf("reconnect = %d %v (was %v)", st, again["id"], acct["id"])
	}

	// Meta reporting that the business removed the app logs the number out.
	removed := `{"object":"whatsapp_business_account","entry":[{"id":"P","changes":[{"field":"account_update","value":{"event":"PARTNER_REMOVED","waba_info":{"waba_id":"555","owner_business_id":"444"}}}]}]}`
	if got := e.webhook(t, removed); got != 200 {
		t.Fatalf("account_update webhook = %d", got)
	}
	_, list := e.call(t, "GET", "/tenant/settings/whatsapp", "")
	accounts := list["accounts"].([]any)
	if len(accounts) != 1 || accounts[0].(map[string]any)["status"] != "logged_out" {
		t.Fatalf("accounts after PARTNER_REMOVED = %v", accounts)
	}
}

func TestWAAccounts_CoexistenceSkipsRegistration(t *testing.T) {
	e := newWAAccountsEnv(t)
	st, acct := e.call(t, "POST", "/tenant/settings/whatsapp/embedded-signup", `{"code":"good-code","waba_id":"555","coexistence":true}`)
	if st != http.StatusCreated || acct["coexistence"] != true || acct["phone_number_id"] != e.ownNumber {
		t.Fatalf("coexistence connect = %d %v", st, acct)
	}
	if len(e.meta.registered) != 0 {
		t.Fatal("a coexistence number was registered again")
	}
	ctx := tenant.With(context.Background(), e.tenantCo)
	if s := e.senders.For(ctx, ""); !s.IsConfigured() {
		t.Fatal("no sender for a connected company")
	}
	// A company that connected its own number never falls back to the deployment number, even
	// after disconnecting it; nor does any company other than the deployment's.
	if _, _, err := e.accountsRpo.Disconnect(ctx, uuid.MustParse(acct["id"].(string)), "test"); err != nil {
		t.Fatal(err)
	}
	if s := e.senders.For(ctx, ""); s.IsConfigured() {
		t.Fatal("a disconnected company fell back to the deployment number")
	}
	if s := e.senders.For(tenant.With(context.Background(), uuid.New()), ""); s.IsConfigured() {
		t.Fatal("another company got the deployment number")
	}
	if s := e.senders.For(tenant.With(context.Background(), e.deployCo), ""); !s.IsConfigured() {
		t.Fatal("the deployment company lost its number")
	}
}
