package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func checkApp() *fiber.App {
	app := fiber.New()
	app.Post("/check", NewEInvoiceCheckHandler().Check)
	return app
}

func postCheck(t *testing.T, body any) (int, EInvoiceCheckResult, string) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/check", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := checkApp().Test(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	var res EInvoiceCheckResult
	_ = json.Unmarshal(b, &res)
	return resp.StatusCode, res, string(b)
}

func party(name, tin, trn string) map[string]any {
	return map[string]any{
		"name": name, "tin": tin, "trn": trn, "legal_id": "TL-12345", "legal_id_type": "TL",
		"legal_authority": "Dubai DET", "street": "1 Example Street", "city": "Dubai", "emirate": "DXB",
	}
}

func completeInvoice() map[string]any {
	return map[string]any{
		"issue_date": "2027-07-01", "due_date": "2027-07-31", "iban": "AE070331234567890123456",
		"seller": party("Example Realty LLC", "1000000001", "100000000000003"),
		"buyer":  party("Buyer Trading LLC", "1000000002", "100000000000004"),
		"lines": []map[string]any{
			{"description": "Brokerage commission", "quantity": 1, "unit_price": 20000, "vat_category": "standard"},
		},
		"include_xml": true,
	}
}

func TestEInvoiceCheck_CompleteInvoiceIsReady(t *testing.T) {
	code, res, raw := postCheck(t, completeInvoice())
	if code != 200 || !res.Ready || !res.InScope {
		t.Fatalf("= %d %s, want a ready invoice", code, raw)
	}
	if res.DocumentType != "380" || res.DocumentName != "Tax invoice" {
		t.Errorf("type = %s %s, want 380 Tax invoice", res.DocumentType, res.DocumentName)
	}
	if res.Net != 20000 || res.VAT != 1000 || res.Total != 21000 {
		t.Errorf("totals = %v/%v/%v, want 20000/1000/21000", res.Net, res.VAT, res.Total)
	}
	// 1 July 2027 is a Thursday: 14 business days later, skipping weekends, is 21 July.
	if res.IssueBy != "2027-07-21" {
		t.Errorf("issue_by = %s, want 2027-07-21", res.IssueBy)
	}
	if !strings.Contains(res.XML, "urn:peppol:pint:billing-1@ae-1") {
		t.Errorf("XML missing or not PINT AE: %.200s", res.XML)
	}
}

func TestEInvoiceCheck_ListsWhatIsMissing(t *testing.T) {
	inv := completeInvoice()
	buyer := inv["buyer"].(map[string]any)
	buyer["tin"] = "123"
	delete(inv, "iban")
	code, res, raw := postCheck(t, inv)
	if code != 200 || res.Ready || res.XML != "" {
		t.Fatalf("= %d %s, want not ready and no XML", code, raw)
	}
	joined := strings.Join(res.Missing, "|")
	for _, want := range []string{"buyer TIN", "IBAN"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing = %v, want it to mention %s", res.Missing, want)
		}
	}
}

func TestEInvoiceCheck_DocumentTypes(t *testing.T) {
	exempt := completeInvoice()
	exempt["lines"] = []map[string]any{{"description": "Residential rent", "quantity": 1, "unit_price": 80000, "vat_category": "exempt"}}
	exempt["exemption_code"] = "VATEX-AE-EXEMPT"
	if _, res, raw := postCheck(t, exempt); res.DocumentType != "480" {
		t.Errorf("exempt-only = %s, want 480 commercial invoice", raw)
	}

	noTRN := completeInvoice()
	noTRN["seller"].(map[string]any)["trn"] = ""
	_, res, raw := postCheck(t, noTRN)
	if res.DocumentType != "480" || !strings.Contains(strings.Join(res.Missing, "|"), "seller TRN") {
		t.Errorf("standard line without seller TRN = %s, want 480 and a missing seller TRN", raw)
	}

	credit := completeInvoice()
	credit["kind"] = "credit_note"
	credit["preceding_number"] = "INV-1"
	credit["credit_reason"] = "DL8.61.1.A"
	if _, res, raw := postCheck(t, credit); res.DocumentType != "381" || !res.Ready {
		t.Errorf("credit note = %s, want a ready 381", raw)
	}
}

func TestEInvoiceCheck_IndividualBuyerIsOutOfScope(t *testing.T) {
	inv := completeInvoice()
	inv["buyer"] = map[string]any{"name": "A Person", "individual": true}
	code, res, raw := postCheck(t, inv)
	if code != 200 || res.InScope || res.XML != "" || len(res.Notes) == 0 {
		t.Fatalf("= %d %s, want out of scope with a note", code, raw)
	}
}

func TestEInvoiceCheck_Validation(t *testing.T) {
	lines := make([]map[string]any, 51)
	for i := range lines {
		lines[i] = map[string]any{"description": "x", "quantity": 1, "unit_price": 1, "vat_category": "standard"}
	}
	cases := map[string]func(map[string]any){
		"too many lines": func(m map[string]any) { m["lines"] = lines },
		"unknown category": func(m map[string]any) {
			m["lines"] = []map[string]any{{"quantity": 1, "unit_price": 1, "vat_category": "luxury"}}
		},
		"zero quantity": func(m map[string]any) {
			m["lines"] = []map[string]any{{"quantity": 0, "unit_price": 1, "vat_category": "standard"}}
		},
		"long name": func(m map[string]any) { m["seller"].(map[string]any)["name"] = strings.Repeat("a", 201) },
		"bad date":  func(m map[string]any) { m["issue_date"] = "01/07/2027" },
		"bad kind":  func(m map[string]any) { m["kind"] = "receipt" },
	}
	for name, mod := range cases {
		inv := completeInvoice()
		mod(inv)
		if code, _, raw := postCheck(t, inv); code != 422 {
			t.Errorf("%s = %d %s, want 422", name, code, raw)
		}
	}

	req := httptest.NewRequest("POST", "/check", strings.NewReader("{not json"))
	req.Header.Set("Content-Type", "application/json")
	if resp, _ := checkApp().Test(req); resp.StatusCode != 400 {
		t.Errorf("bad body = %d, want 400", resp.StatusCode)
	}
}
