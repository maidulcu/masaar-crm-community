package einvoice

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden PINT AE files in testdata")

func sampleSeller() Party {
	return Party{Name: "Example Realty LLC", TIN: "1000000001", TRN: "100000000100003", LegalID: "CN-1234567",
		LegalIDType: LegalTradeLicence, LegalAuthority: "Dubai Department of Economy and Tourism",
		Street: "Office 1201, Marina Plaza", City: "Dubai", Emirate: "DXB", Country: "AE", Email: "billing@example.ae"}
}

func sampleBuyer() Party {
	return Party{Name: "Buyer Holdings LLC", TIN: "1000000002", TRN: "100000000200003", LegalID: "CN-7654321",
		LegalIDType: LegalTradeLicence, LegalAuthority: "Abu Dhabi Department of Economic Development",
		Street: "Tower 2, Al Maryah Island", City: "Abu Dhabi", Emirate: "AUH", Country: "AE"}
}

func sampleInvoice() *Document {
	due := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	return &Document{
		Kind: KindInvoice, Number: "INV-2026-0042", UUID: "6f1c0b8e-2d1f-4b43-9a3e-7c0f9d2b5a11",
		IssueDate: time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC), DueDate: &due, Currency: "AED",
		Seller: sampleSeller(), Buyer: sampleBuyer(), IBAN: "AE070331234567890123456", ServiceSAC: "997212",
		Lines: []Line{
			{Description: "Agency commission: sale of Marina Vista 2BR, 2% of AED 2,400,000", Quantity: 1, UnitPrice: 48000, Net: 48000, Category: "standard", Rate: 0.05, VAT: 2400},
			{Description: "Tenancy contract registration fee (disbursement)", Quantity: 1, UnitPrice: 220, Net: 220, Category: "zero_rated", Rate: 0, VAT: 0},
		},
	}
}

func sampleCreditNote() *Document {
	return &Document{
		Kind: KindCreditNote, Number: "CN-2026-0007", UUID: "0b9a7e52-8a1c-4d5f-b0f4-2e6d8c9a1b33",
		IssueDate: time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC), Currency: "AED",
		Seller: sampleSeller(), Buyer: sampleBuyer(), ServiceSAC: "997212",
		PrecedingNumber: "INV-2026-0042", PrecedingDate: time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC), CreditReason: "DL8.61.1.C",
		Lines: []Line{{Description: "Discount on agency commission", Quantity: 1, UnitPrice: 4000, Net: 4000, Category: "standard", Rate: 0.05, VAT: 200}},
	}
}

// The golden files are what CI validates against the official PINT AE rules
// (scripts/pint-ae/validate.sh); this test keeps them in step with the generator.
func TestGolden(t *testing.T) {
	mixed := sampleInvoice()
	mixed.Number, mixed.UUID, mixed.ExemptionCode = "INV-2026-0043", "9d2c4e61-7b3a-4f0e-8c51-1a2b3c4d5e6f", "VATEX-AE-EXAMPLE"
	mixed.Lines = []Line{
		{Description: "Property management fee, October", Quantity: 1, UnitPrice: 1500, Net: 1500, Category: "standard", Rate: 0.05, VAT: 75},
		{Description: "Residential rent collected for the landlord", Quantity: 2, UnitPrice: 7500, Net: 15000, Category: "exempt", Rate: 0, VAT: 0},
		{Description: "Government fee passed through", Quantity: 1, UnitPrice: 580, Net: 580, Category: "out_of_scope", Rate: 0, VAT: 0},
	}
	oos := sampleInvoice()
	oos.Number, oos.UUID = "INV-2026-0044", "3e8f1a27-5c6d-4b9e-a0f1-2b3c4d5e6f70"
	oos.Lines = []Line{{Description: "Government fees paid on the client's behalf", Quantity: 1, UnitPrice: 4200, Net: 4200, Category: "out_of_scope"}}
	// Residential rent invoiced to a company: exempt only, so a commercial invoice (480).
	exempt := sampleInvoice()
	exempt.Number, exempt.UUID, exempt.ExemptionCode = "INV-2026-0045", "5a7b9c1d-2e3f-4a5b-8c6d-7e8f9a0b1c2d", "VATEX-AE-EXAMPLE"
	exempt.Lines = []Line{{Description: "Staff accommodation rent, Al Nahda villa, November", Quantity: 1, UnitPrice: 9500, Net: 9500, Category: "exempt"}}
	// A landlord not registered for VAT: no seller TRN, commercial invoice.
	unreg := sampleInvoice()
	unreg.Number, unreg.UUID, unreg.ExemptionCode = "INV-2026-0046", "7c9d1e2f-3a4b-4c5d-9e6f-8a9b0c1d2e3f", "VATEX-AE-EXAMPLE"
	unreg.Seller.TRN = ""
	unreg.Lines = []Line{{Description: "Office rent, unit 304, December (landlord not VAT-registered)", Quantity: 1, UnitPrice: 12000, Net: 12000, Category: "out_of_scope"}}
	// A credit note against the exempt invoice: commercial credit note (81).
	ccn := sampleCreditNote()
	ccn.Number, ccn.UUID, ccn.ExemptionCode = "CN-2026-0008", "1d2e3f4a-5b6c-4d7e-8f9a-0b1c2d3e4f5a", "VATEX-AE-EXAMPLE"
	ccn.PrecedingNumber, ccn.CreditReason = "INV-2026-0045", "DL8.61.1.C"
	ccn.Lines = []Line{{Description: "Rent reduction for November", Quantity: 1, UnitPrice: 1500, Net: 1500, Category: "exempt"}}
	// A buyer not on the e-invoicing system yet: the predefined endpoint, identified by TIN.
	nopid := sampleInvoice()
	nopid.Number, nopid.UUID = "INV-2026-0047", "9e0f1a2b-3c4d-4e5f-a0b1-c2d3e4f5a6b7"
	nopid.Buyer.TRN, nopid.Buyer.NoParticipantID = "", true
	for name, d := range map[string]*Document{"invoice.xml": sampleInvoice(), "credit-note.xml": sampleCreditNote(),
		"invoice-mixed.xml": mixed, "invoice-out-of-scope.xml": oos, "invoice-exempt.xml": exempt,
		"invoice-unregistered-seller.xml": unreg, "credit-note-commercial.xml": ccn, "invoice-no-participant.xml": nopid} {
		got, err := d.XML()
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join("testdata", name)
		if *update {
			if err := os.WriteFile(path, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (run go test ./internal/einvoice -update)", err)
		}
		if string(got) != string(want) {
			t.Errorf("%s is out of date: run go test ./internal/einvoice -update and validate it", name)
		}
	}
}

func TestCheckListsMissingData(t *testing.T) {
	d := sampleInvoice()
	d.Seller.TIN, d.Buyer.Emirate, d.IBAN, d.DueDate = "", "", "", nil
	err := d.Check()
	me, ok := err.(*MissingError)
	if !ok || len(me.Fields) != 4 {
		t.Fatalf("missing = %v", err)
	}
}

func TestTypeCode(t *testing.T) {
	cases := []struct {
		name string
		kind string
		trn  string
		cats []string
		want string
	}{
		{"taxable", KindInvoice, "100000000100003", []string{"standard"}, "380"},
		{"zero-rated is taxable", KindInvoice, "100000000100003", []string{"zero_rated"}, "380"},
		{"mixed with a taxable line", KindInvoice, "100000000100003", []string{"exempt", "standard"}, "380"},
		{"exempt only", KindInvoice, "100000000100003", []string{"exempt"}, "480"},
		{"exempt and out of scope", KindInvoice, "100000000100003", []string{"exempt", "out_of_scope"}, "480"},
		{"seller not VAT-registered", KindInvoice, "", []string{"out_of_scope"}, "480"},
		{"tax credit note", KindCreditNote, "100000000100003", []string{"standard"}, "381"},
		{"commercial credit note", KindCreditNote, "100000000100003", []string{"exempt"}, "81"},
	}
	for _, c := range cases {
		d := &Document{Kind: c.kind, Seller: Party{TRN: c.trn}}
		for _, cat := range c.cats {
			d.Lines = append(d.Lines, Line{Category: cat})
		}
		if got := d.TypeCode(); got != c.want {
			t.Errorf("%s: type code %s, want %s", c.name, got, c.want)
		}
	}
}

func TestIndividualBuyerIsOutOfScope(t *testing.T) {
	d := sampleInvoice()
	d.Buyer.Individual = true
	if err := d.Check(); err != ErrOutOfScope {
		t.Fatalf("Check = %v, want ErrOutOfScope", err)
	}
	if _, err := d.XML(); err != ErrOutOfScope {
		t.Fatalf("XML = %v, want ErrOutOfScope", err)
	}
}

func TestUnregisteredSellerCannotChargeVAT(t *testing.T) {
	d := sampleInvoice() // has a standard-rated line
	d.Seller.TRN = ""
	me, ok := d.Check().(*MissingError)
	if !ok || len(me.Fields) != 1 {
		t.Fatalf("Check = %v", d.Check())
	}
}

func TestBuyerWithoutParticipantID(t *testing.T) {
	d := sampleInvoice()
	d.Buyer.NoParticipantID, d.Buyer.TIN, d.Buyer.TRN = true, "", ""
	if me, ok := d.Check().(*MissingError); !ok || len(me.Fields) != 1 {
		t.Fatalf("no TIN or TRN: Check = %v", d.Check())
	}
	d.Buyer.TRN = "100000000200003"
	if err := d.Check(); err != nil {
		t.Fatalf("with a TRN: %v", err)
	}
}

func TestIssueDeadline(t *testing.T) {
	weekend := []time.Weekday{time.Saturday, time.Sunday}
	// Monday 14 Dec 2026 + 14 business days = Friday 1 Jan 2027.
	got := IssueDeadline(time.Date(2026, 12, 14, 15, 30, 0, 0, time.UTC), weekend)
	if want := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("deadline %v, want %v", got, want)
	}
	// Saturday 12 Dec: counting starts Monday 14, so Thursday 31 Dec.
	got = IssueDeadline(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), weekend)
	if want := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("deadline %v, want %v", got, want)
	}
}
