package handler

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/maidulcu/masaar-crm/internal/config"
)

func requireVerification(c *config.Config) { c.RequireEmailVerification = true }

// verifyToken finds the verification token stored for a user (the test has no mailbox).
func (e *authEnv) verifyToken(t *testing.T, userID string) string {
	t.Helper()
	keys, err := e.rdb.Keys(context.Background(), "verify_email:*").Result()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if v, _ := e.rdb.Get(context.Background(), k).Result(); v == userID {
			return strings.TrimPrefix(k, "verify_email:")
		}
	}
	t.Fatalf("no verification token for %s", userID)
	return ""
}

func TestRegister_VerificationRequiredGivesNoSession(t *testing.T) {
	e := newAuthEnvWith(t, requireVerification)
	addr := e.email("verify")
	code, out := e.post(t, "/register", fiber.Map{"name": "V", "email": addr, "password": "Password1",
		"company_name": "Co V", "subdomain": e.sub("verify"), "accept_terms": true})
	if code != 201 || out["verification_required"] != true || out["access_token"] != nil {
		t.Fatalf("register = %d %v, want 201 verification_required without a token", code, out)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM users WHERE email = $1 AND email_verified_at IS NULL AND terms_accepted_at IS NOT NULL`, addr); n != 1 {
		t.Fatalf("want an unverified user with terms accepted, got %d", n)
	}

	// Password login is refused until the address is confirmed.
	if code, out := e.post(t, "/login", fiber.Map{"email": addr, "password": "Password1"}); code != 403 || out["error"] != "email_not_verified" {
		t.Fatalf("login before verifying = %d %v", code, out)
	}

	var id string
	if err := e.pool.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email = $1`, addr).Scan(&id); err != nil {
		t.Fatal(err)
	}
	token := e.verifyToken(t, id)
	code, out = e.post(t, "/verify-email", fiber.Map{"token": token})
	if code != 200 || out["access_token"] == nil {
		t.Fatalf("verify = %d %v, want a session", code, out)
	}
	// The link works once.
	if code, _ := e.post(t, "/verify-email", fiber.Map{"token": token}); code != 401 {
		t.Fatalf("second use of the link = %d, want 401", code)
	}
	if code, _ := e.post(t, "/login", fiber.Map{"email": addr, "password": "Password1"}); code != 200 {
		t.Fatalf("login after verifying = %d", code)
	}
}

func TestRegister_WithoutVerificationSettingSignsInAtOnce(t *testing.T) {
	e := newAuthEnv(t)
	code, out := e.register(t, "Plain", e.email("plain"), "Password1", e.sub("plain"))
	if code != 201 || out["access_token"] == nil {
		t.Fatalf("register = %d %v, want a session", code, out)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM users WHERE email = $1 AND email_verified_at IS NOT NULL`, e.email("plain")); n != 1 {
		t.Fatal("user should count as verified")
	}
}

func TestResendVerification_OnlyForUnverifiedAccounts(t *testing.T) {
	e := newAuthEnvWith(t, requireVerification)
	addr := e.email("resend")
	e.post(t, "/register", fiber.Map{"name": "R", "email": addr, "password": "Password1", "company_name": "Co R", "subdomain": e.sub("resend")})
	before, _ := e.rdb.Keys(context.Background(), "verify_email:*").Result()

	if code, _ := e.post(t, "/verify-email/resend", fiber.Map{"email": addr}); code != 200 {
		t.Fatalf("resend = %d", code)
	}
	after, _ := e.rdb.Keys(context.Background(), "verify_email:*").Result()
	if len(after) != len(before)+1 {
		t.Fatalf("resend stored %d new tokens, want 1", len(after)-len(before))
	}
	// Unknown address: same answer, nothing stored.
	if code, _ := e.post(t, "/verify-email/resend", fiber.Map{"email": e.email("nobody")}); code != 200 {
		t.Fatalf("resend unknown = %d", code)
	}
	if again, _ := e.rdb.Keys(context.Background(), "verify_email:*").Result(); len(again) != len(after) {
		t.Fatal("resend for an unknown address stored a token")
	}
	if code, _ := e.post(t, "/verify-email/resend", fiber.Map{"email": "not-an-email"}); code != 400 {
		t.Fatalf("resend bad address = %d, want 400", code)
	}
}

func TestMagicLinkMarksEmailVerified(t *testing.T) {
	e := newAuthEnvWith(t, requireVerification)
	addr := e.email("magic")
	e.post(t, "/register", fiber.Map{"name": "M", "email": addr, "password": "Password1", "company_name": "Co M", "subdomain": e.sub("magic")})
	var id string
	if err := e.pool.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email = $1`, addr).Scan(&id); err != nil {
		t.Fatal(err)
	}
	token := "t-" + e.tag
	e.rdb.Set(context.Background(), "magic:"+token, "id:"+id+"|en", 0)
	if code, out := e.post(t, "/magic/verify", fiber.Map{"token": token}); code != 200 {
		t.Fatalf("magic link = %d %v", code, out)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM users WHERE id = $1 AND email_verified_at IS NOT NULL`, id); n != 1 {
		t.Fatal("magic link should confirm the address")
	}
}

func TestRegister_StoresLimitsAndTheyAreEnforced(t *testing.T) {
	e := newAuthEnvWith(t, func(c *config.Config) {
		c.SignupMaxUsers, c.SignupMaxLeads, c.SignupMaxListings = 3, 2, 1
	})
	code, out := e.register(t, "Cap", e.email("cap"), "Password1", e.sub("cap"))
	if code != 201 {
		t.Fatalf("register = %d %v", code, out)
	}
	companyID := uuid.MustParse(out["company"].(map[string]any)["id"].(string))
	ctx := context.Background()

	var users, leads, listings, props *int
	if err := e.pool.QueryRow(ctx, `SELECT max_users, max_leads, max_listings, max_properties FROM companies WHERE id = $1`, companyID).
		Scan(&users, &leads, &listings, &props); err != nil {
		t.Fatal(err)
	}
	if users == nil || *users != 3 || leads == nil || *leads != 2 || listings == nil || *listings != 1 || props != nil {
		t.Fatalf("limits = %v %v %v %v, want 3 2 1 nil", users, leads, listings, props)
	}

	addLead := func() error {
		var contactID uuid.UUID
		if err := e.pool.QueryRow(ctx, `INSERT INTO contacts (company_id, phone_wa, full_name) VALUES ($1, $2, 'C') RETURNING id`,
			companyID, "+9715"+uuid.NewString()[:7]).Scan(&contactID); err != nil {
			t.Fatal(err)
		}
		_, err := e.pool.Exec(ctx, `INSERT INTO leads (company_id, contact_id) VALUES ($1, $2)`, companyID, contactID)
		return err
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM contacts WHERE company_id = $1`, companyID)
	})
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM listings WHERE company_id = $1`, companyID)
	})
	for i := 0; i < 2; i++ {
		if err := addLead(); err != nil {
			t.Fatalf("lead %d under the cap: %v", i+1, err)
		}
	}
	err := addLead()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Message != "record_limit:leads" {
		t.Fatalf("third lead = %v, want record_limit:leads", err)
	}
	if status, msg := apiError(err); status != 409 || !strings.Contains(msg, "leads") {
		t.Fatalf("apiError = %d %q, want 409 naming leads", status, msg)
	}
	// A deleted lead frees its slot.
	if _, err := e.pool.Exec(ctx, `UPDATE leads SET deleted_at = NOW() WHERE id = (SELECT id FROM leads WHERE company_id = $1 LIMIT 1)`, companyID); err != nil {
		t.Fatal(err)
	}
	if err := addLead(); err != nil {
		t.Fatalf("lead after deleting one: %v", err)
	}

	addListing := func() error {
		_, err := e.pool.Exec(ctx, `INSERT INTO listings (company_id, title, property_type, price) VALUES ($1, 'L', 'apartment', 1)`, companyID)
		return err
	}
	if err := addListing(); err != nil {
		t.Fatalf("first listing: %v", err)
	}
	if err := addListing(); err == nil {
		t.Fatal("second listing should hit the cap of 1")
	}
}

func TestRegister_NoLimitsByDefault(t *testing.T) {
	e := newAuthEnv(t)
	_, out := e.register(t, "Free", e.email("nolimit"), "Password1", e.sub("nolimit"))
	id := out["company"].(map[string]any)["id"]
	if n := e.count(t, `SELECT COUNT(*) FROM companies WHERE id = $1 AND max_users IS NULL AND max_leads IS NULL AND max_listings IS NULL AND max_properties IS NULL`, id); n != 1 {
		t.Fatal("a company should have no limits when SIGNUP_MAX_* are unset")
	}
}
