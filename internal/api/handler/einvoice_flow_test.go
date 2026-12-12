package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maidulcu/masaar-crm/internal/domain"
	"github.com/maidulcu/masaar-crm/internal/repo"
	"github.com/maidulcu/masaar-crm/internal/tenant"
	"github.com/maidulcu/masaar-crm/internal/testdb"
)

// A landlord not registered for VAT invoices exempt rent to a company: the status reports a
// commercial invoice (480) with its issue deadline, an individual buyer is refused as out of
// scope, and a buyer not on e-invoicing yet is addressed to the predefined endpoint.
func TestEInvoiceTypeScopeAndEndpoint(t *testing.T) {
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
	defer pool.Close()
	cid, admin, contact, lead := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO companies (id, name, subdomain) VALUES ($1, 'Landlord Co', $2)`, cid, "ll-"+cid.String()[:8])
	exec(`INSERT INTO company_settings (company_id, name, vat_number, business_address, business_city, region, country,
		trade_license_no, trade_license_authority, einvoice_tin, bank_iban, einvoice_exemption_code)
		VALUES ($1, 'Landlord Co', '', 'Office 4, Al Nahda', 'Dubai', 'AE-DU', 'AE', 'CN-1', 'DET', '1000000009',
		'AE070331234567890123456', 'VATEX-AE-EXAMPLE')`, cid)
	exec(`INSERT INTO users (id, company_id, name, email, password_hash, role) VALUES ($1, $2, 'A', $3, 'x', 'admin')`, admin, cid, admin.String()+"@test.local")
	exec(`INSERT INTO contacts (id, company_id, phone_wa, full_name, language) VALUES ($1, $2, $3, 'Tenant Co', 'en')`, contact, cid, "+9715"+cid.String()[:8])
	exec(`INSERT INTO leads (id, company_id, contact_id, stage, source, currency) VALUES ($1, $2, $3, 'new', 'web', 'AED')`, lead, cid, contact)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM einvoices WHERE company_id = $1`, `DELETE FROM vat_invoices WHERE company_id = $1`,
			`DELETE FROM deals WHERE company_id = $1`, `DELETE FROM leads WHERE company_id = $1`, `DELETE FROM contacts WHERE company_id = $1`,
			`DELETE FROM users WHERE company_id = $1`, `DELETE FROM company_settings WHERE company_id = $1`, `DELETE FROM companies WHERE id = $1`} {
			_, _ = pool.Exec(ctx, q, cid)
		}
	})

	tctx := tenant.With(ctx, cid)
	deal := &domain.Deal{LeadID: lead, Title: "Lease", Stage: domain.DealStageOpen, Amount: 9500, Currency: "AED", OwnerID: admin}
	if err := repo.NewDealRepo(pool).Create(tctx, deal); err != nil {
		t.Fatal(err)
	}
	invoices := repo.NewInvoiceRepo(pool)
	inv := &domain.VATInvoice{Kind: domain.KindInvoice, DealID: deal.ID, Currency: "AED", Subtotal: 9500, Total: 9500,
		Supplier: domain.InvoiceParty{Name: "Landlord Co"}, Customer: domain.InvoiceParty{Name: "Tenant Co"}, CreatedBy: &admin,
		Lines: []domain.InvoiceLine{{Description: "Staff accommodation rent", Quantity: 1, UnitPrice: 9500, VATCategory: "exempt", NetAmount: 9500}}}
	if err := invoices.Issue(tctx, inv); err != nil {
		t.Fatal(err)
	}

	h := NewEInvoiceHandler(repo.NewEInvoiceRepo(pool), invoices, repo.NewAuditLogRepo(pool), nil)
	app := fiber.New()
	g := app.Group("", func(c *fiber.Ctx) error {
		c.Locals("company_id", cid.String())
		c.Locals("user_id", admin)
		return c.Next()
	})
	g.Get("/invoices/:id/einvoice", h.Status)
	g.Post("/invoices/:id/einvoice/xml", h.ExportXML)
	do := func(method, path, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	base := "/invoices/" + inv.ID.String() + "/einvoice"

	code, body := do("GET", base, "")
	var st struct {
		TypeCode string `json:"type_code"`
		Deadline string `json:"deadline"`
	}
	if err := json.Unmarshal([]byte(body), &st); err != nil || code != 200 {
		t.Fatalf("status %d %s", code, body)
	}
	if st.TypeCode != "480" || st.Deadline == "" {
		t.Fatalf("type_code %q deadline %q, want 480 and a date", st.TypeCode, st.Deadline)
	}

	buyer := `"name":"Tenant Co","legal_id":"CN-9","legal_id_type":"TL","legal_authority":"DET","street":"Tower 1","city":"Dubai","emirate":"DXB","country":"AE"`
	code, body = do("POST", base+"/xml", `{"buyer":{`+buyer+`,"individual":true}}`)
	if code != 422 || !strings.Contains(body, `"out_of_scope":true`) {
		t.Fatalf("individual buyer: %d %s", code, body)
	}

	code, body = do("POST", base+"/xml", `{"buyer":{`+buyer+`,"tin":"1000000008","no_participant_id":true}}`)
	if code != 200 {
		t.Fatalf("export: %d %s", code, body)
	}
	for _, want := range []string{`<cbc:InvoiceTypeCode>480</cbc:InvoiceTypeCode>`, `schemeID="0235">9900000098</cbc:EndpointID>`,
		`<cbc:CompanyID>1000000009</cbc:CompanyID>`} {
		if !strings.Contains(body, want) {
			t.Errorf("XML lacks %s", want)
		}
	}
}
