package handler

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/maidulcu/masaar-crm/internal/einvoice"
)

// EInvoiceCheckHandler runs the PINT AE checks on an invoice typed into the public checker
// page. Nothing is stored and no account is needed: it shows a business what its invoices
// lack for UAE e-invoicing, using the same rules as the invoices Masaar issues.
type EInvoiceCheckHandler struct{}

func NewEInvoiceCheckHandler() *EInvoiceCheckHandler { return &EInvoiceCheckHandler{} }

// EInvoiceCheckLine is one line of the invoice to check.
type EInvoiceCheckLine struct {
	Description string  `json:"description"`
	Quantity    float64 `json:"quantity"`
	UnitPrice   float64 `json:"unit_price"`
	VATCategory string  `json:"vat_category"` // standard | zero_rated | exempt | out_of_scope
}

// EInvoiceCheckRequest is the invoice to check.
type EInvoiceCheckRequest struct {
	Kind          string              `json:"kind"`       // invoice (default) | credit_note
	IssueDate     string              `json:"issue_date"` // YYYY-MM-DD, default today
	DueDate       string              `json:"due_date"`   // YYYY-MM-DD
	Currency      string              `json:"currency"`   // default AED
	Seller        einvoice.Party      `json:"seller"`
	Buyer         einvoice.Party      `json:"buyer"`
	Lines         []EInvoiceCheckLine `json:"lines"`
	IBAN          string              `json:"iban"`
	ExemptionCode string              `json:"exemption_code"`
	PrecedingNo   string              `json:"preceding_number"` // credit notes: the invoice credited
	CreditReason  string              `json:"credit_reason"`    // credit notes: reason code
	IncludeXML    bool                `json:"include_xml"`
}

// EInvoiceCheckResult says what the invoice would be and what it lacks.
type EInvoiceCheckResult struct {
	InScope      bool     `json:"in_scope"`      // false: the buyer is an individual, no e-invoice is due
	Ready        bool     `json:"ready"`         // nothing missing
	DocumentType string   `json:"document_type"` // 380, 480, 381 or 81
	DocumentName string   `json:"document_name"`
	Missing      []string `json:"missing"`
	Notes        []string `json:"notes"`
	IssueBy      string   `json:"issue_by"` // YYYY-MM-DD: 14 business days after the issue date
	Net          float64  `json:"net"`
	VAT          float64  `json:"vat"`
	Total        float64  `json:"total"`
	XML          string   `json:"xml,omitempty"` // the PINT AE document, when ready and asked for
}

var documentNames = map[string]string{
	einvoice.TypeTaxInvoice:        "Tax invoice",
	einvoice.TypeCommercialInvoice: "Commercial invoice",
	einvoice.TypeTaxCreditNote:     "Tax credit note",
	einvoice.TypeCommercialCredit:  "Commercial credit note",
}

var checkRates = map[string]float64{"standard": 0.05, "zero_rated": 0, "exempt": 0, "out_of_scope": 0}

// uaeWeekend: the federal working week runs Monday to Friday.
var uaeWeekend = []time.Weekday{time.Saturday, time.Sunday}

func (r *EInvoiceCheckRequest) validate() error {
	if r.Kind == "" {
		r.Kind = einvoice.KindInvoice
	}
	if r.Kind != einvoice.KindInvoice && r.Kind != einvoice.KindCreditNote {
		return errors.New("kind must be invoice or credit_note")
	}
	if len(r.Lines) > 50 {
		return errors.New("at most 50 lines")
	}
	short := map[string]string{
		"currency": r.Currency, "iban": r.IBAN, "exemption_code": r.ExemptionCode,
		"preceding_number": r.PrecedingNo, "credit_reason": r.CreditReason,
	}
	for _, p := range []struct {
		who string
		p   einvoice.Party
	}{{"seller", r.Seller}, {"buyer", r.Buyer}} {
		for f, v := range map[string]string{
			"name": p.p.Name, "tin": p.p.TIN, "trn": p.p.TRN, "legal_id": p.p.LegalID,
			"legal_id_type": p.p.LegalIDType, "legal_authority": p.p.LegalAuthority,
			"street": p.p.Street, "city": p.p.City, "emirate": p.p.Emirate, "country": p.p.Country, "email": p.p.Email,
		} {
			short[p.who+"."+f] = v
		}
	}
	for f, v := range short {
		if utf8.RuneCountInString(v) > 200 {
			return fmt.Errorf("%s is longer than 200 characters", f)
		}
	}
	for i, l := range r.Lines {
		if utf8.RuneCountInString(l.Description) > 500 {
			return fmt.Errorf("line %d: description is longer than 500 characters", i+1)
		}
		if _, ok := checkRates[l.VATCategory]; !ok {
			return fmt.Errorf("line %d: vat_category must be standard, zero_rated, exempt or out_of_scope", i+1)
		}
		if l.Quantity <= 0 || l.Quantity > 1e6 || math.IsNaN(l.Quantity) {
			return fmt.Errorf("line %d: quantity must be between 0 and 1,000,000", i+1)
		}
		if l.UnitPrice < 0 || l.UnitPrice > 1e10 || math.IsNaN(l.UnitPrice) {
			return fmt.Errorf("line %d: unit price must be between 0 and 10,000,000,000", i+1)
		}
	}
	return nil
}

func checkDay(s string) (time.Time, error) {
	return time.Parse("2006-01-02", strings.TrimSpace(s))
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// Check runs the e-invoicing checks on an invoice.
// @Summary      Check an invoice for UAE e-invoicing (public)
// @Description  Runs the PINT AE checks Masaar applies to its own e-invoices on the invoice in the body: the document type it would be, the data it lacks and the issue deadline. Nothing is stored. With `include_xml` and nothing missing, the PINT AE XML is returned too. No authentication; limited to 20 requests a minute per IP.
// @Tags         Public
// @Accept       json
// @Produce      json
// @Param        request  body      EInvoiceCheckRequest  true  "Invoice to check"
// @Success      200      {object}  EInvoiceCheckResult
// @Failure      400      {object}  map[string]string
// @Failure      422      {object}  map[string]string
// @Failure      429      {object}  map[string]string
// @Router       /api/public/einvoice/check [post]
func (h *EInvoiceCheckHandler) Check(c *fiber.Ctx) error {
	var req EInvoiceCheckRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request body"})
	}
	if err := req.validate(); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": err.Error()})
	}

	issue := time.Now().UTC()
	if req.IssueDate != "" {
		d, err := checkDay(req.IssueDate)
		if err != nil {
			return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": "issue_date must be YYYY-MM-DD"})
		}
		issue = d
	}
	doc := &einvoice.Document{
		Kind: req.Kind, Number: "CHECK-1", UUID: uuid.NewString(), IssueDate: issue,
		Currency: strings.ToUpper(strings.TrimSpace(req.Currency)), Seller: req.Seller, Buyer: req.Buyer,
		IBAN: strings.TrimSpace(req.IBAN), ExemptionCode: strings.TrimSpace(req.ExemptionCode),
		PrecedingNumber: strings.TrimSpace(req.PrecedingNo), CreditReason: strings.TrimSpace(req.CreditReason),
	}
	if doc.Currency == "" {
		doc.Currency = "AED"
	}
	if doc.Seller.Country == "" {
		doc.Seller.Country = "AE"
	}
	if doc.Buyer.Country == "" {
		doc.Buyer.Country = "AE"
	}
	if req.DueDate != "" {
		d, err := checkDay(req.DueDate)
		if err != nil {
			return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": "due_date must be YYYY-MM-DD"})
		}
		doc.DueDate = &d
	}
	if doc.Kind == einvoice.KindCreditNote && doc.PrecedingNumber != "" {
		doc.PrecedingDate = issue
	}

	res := EInvoiceCheckResult{InScope: true, Missing: []string{}, Notes: []string{}}
	for _, l := range req.Lines {
		net := round2(l.Quantity * l.UnitPrice)
		rate := checkRates[l.VATCategory]
		vat := round2(net * rate)
		doc.Lines = append(doc.Lines, einvoice.Line{
			Description: strings.TrimSpace(l.Description), Quantity: l.Quantity, UnitPrice: l.UnitPrice,
			Net: net, Category: l.VATCategory, Rate: rate, VAT: vat,
		})
		res.Net += net
		res.VAT += vat
	}
	res.Net, res.VAT = round2(res.Net), round2(res.VAT)
	res.Total = round2(res.Net + res.VAT)
	res.DocumentType = doc.TypeCode()
	res.DocumentName = documentNames[res.DocumentType]
	res.IssueBy = einvoice.IssueDeadline(issue, uaeWeekend).Format("2006-01-02")

	err := doc.Check()
	var missing *einvoice.MissingError
	switch {
	case errors.Is(err, einvoice.ErrOutOfScope):
		res.InScope = false
		res.Notes = append(res.Notes, "Sales to individuals who are not acting in business are outside e-invoicing: issue your normal tax invoice.")
		return c.JSON(res)
	case errors.As(err, &missing):
		res.Missing = missing.Fields
	case err != nil:
		return serverError(c, err)
	}
	res.Ready = len(res.Missing) == 0

	if doc.Seller.TRN == "" {
		res.Notes = append(res.Notes, "The seller has no TRN, so this is a commercial document with no VAT.")
	} else if doc.Commercial() {
		res.Notes = append(res.Notes, "No line is standard- or zero-rated, so this is a commercial document, not a tax invoice.")
	}
	if doc.Buyer.NoParticipantID {
		res.Notes = append(res.Notes, "The buyer is not on e-invoicing yet: the e-invoice still goes through your provider, and you also send the buyer a PDF tax invoice.")
	}
	res.Notes = append(res.Notes, "The deadline counts business days only; add any public holidays yourself.")

	if req.IncludeXML && res.Ready {
		x, err := doc.XML()
		if err != nil {
			return serverError(c, err)
		}
		res.XML = string(x)
	}
	return c.JSON(res)
}
