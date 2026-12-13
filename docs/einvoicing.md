# UAE e-invoicing (PINT AE)

> **Not legal or tax advice.** The UAE e-invoicing system is being phased in by the
> Ministry of Finance and the Federal Tax Authority. Check the scope, the timeline and the
> data requirements that apply to your business with the official sources and with your
> accredited service provider (ASP) before relying on this feature.

Masaar CRM can turn a tax invoice or credit note into a **PINT AE** e-invoice (the UAE
specialisation of the Peppol international invoice, UBL 2.1) and hand it to an ASP through
a small connector interface. It is off by default: invoices stay PDF/print only until an
admin picks a provider in **Settings → E-invoicing**.

## What is built

| Piece | Where |
|-------|-------|
| UBL 2.1 Invoice / CreditNote in PINT AE (`urn:peppol:pint:billing-1@ae-1`) | `internal/einvoice/pintae.go` |
| Golden files, checked against the official rules in CI | `internal/einvoice/testdata/*.xml`, job *E-invoice (PINT AE)* |
| Provider interface and a mock provider | `internal/einvoice/connector.go` |
| Submissions and their status | table `einvoices` (migration `0078`), `internal/repo/einvoice.go` |
| Status polling and rejection notices | job `einvoice_status` (every 5 minutes), `internal/jobs/einvoice.go` |
| API | `GET/POST /invoices/:id/einvoice`, `POST /invoices/:id/einvoice/xml`, `GET /invoices/:id/einvoice.xml`, `GET/PUT /settings/einvoicing` |
| UI | the *E-invoice* panel on an invoice, Settings → E-invoicing |

### Which document type

The type code follows the VAT treatment (MoF *UAE Electronic Invoicing Guidelines* v2.1,
§18.3.1):

| Type | When |
|------|------|
| `380` tax invoice / `381` tax credit note | at least one standard-rated or zero-rated line |
| `480` commercial invoice / `81` commercial credit note | only exempt and/or out-of-scope lines, or a seller without a TRN (not registered for VAT) |

Examples from real estate: residential rent invoiced to a company (staff housing) is exempt
but still a business transaction, so it needs a `480` commercial invoice; commercial rent
or commission at 5 % is a `380` tax invoice. The status endpoint returns the `type_code`.

### Which buyers

- **Individuals are out of scope.** Supplies to natural persons not acting in business need
  no e-invoice (Guidelines §6). Tick *The buyer is an individual* on the E-invoice panel (or
  send `"individual": true` in `buyer`); export and submit then answer `422` with
  `"out_of_scope": true` and the regular tax invoice is enough.
- **Businesses not on e-invoicing yet.** Until a buyer has a participant ID, tick *The buyer
  is not on e-invoicing yet* (`"no_participant_id": true`). The e-invoice is addressed to
  the predefined endpoint `0235:9900000098`, the buyer is identified by its TIN or TRN, and
  **the regular (PDF) tax invoice must be sent as well** (Guidelines §10.2.2, §18.3.3).

### Issue deadline

An e-invoice must be issued and transmitted within **14 business days** of the transaction
(Ministerial Decision 243 of 2025, Art. 6(5), as amended by MD 197 of 2026). The status
endpoint returns `deadline` (14 business days after the invoice date, skipping the UAE
weekend but not public holidays) and `overdue`; the panel shows it until the e-invoice is
submitted.

### Data the e-invoice needs

Beyond the tax invoice, PINT AE needs:

- **Seller**: the 10-digit **TIN** (the e-invoicing participant ID), the TRN if registered
  for VAT (without one, the TIN is stated as the seller tax registration identifier and
  only commercial invoices are possible), the legal
  registration (trade licence by default, with its issuing authority), street, city and
  emirate (taken from the company's region), and the IBAN for the payment means.
- **Buyer**: the same set: name, TIN (also sent as the buyer identifier), TRN if
  VAT-registered, legal registration, address, emirate. Entered on the invoice's E-invoice
  panel and kept with the submission. A buyer not on e-invoicing yet needs a TIN or a TRN.
- **Invoice**: a due date (30 days after issue unless given).
- **Credit note**: the reason code (`DL8.61.1.A`–`E`, the cases of Article 61(1) of the
  VAT Decree-Law, or `VD` for a volume discount) and the invoice it corrects.
- **Exempt lines**: a VAT exemption reason code (company setting; use the code your ASP
  specifies).

When something is missing, the export and submit endpoints answer `422` with
`{"error": "...", "missing": ["buyer TIN (10 digits, ...)", ...]}`.

### Known limits

- **AED only.** A document in another currency also needs the AED tax total and the
  exchange rate, which the invoice model does not hold yet.
- **One SAC for all lines.** Service lines carry the company's service accounting code.
- **No real ASP connector ships.** The `mock` provider accepts everything, or rejects a
  document whose notes contain `#mock-reject`, so the workflow can be tried end to end.
- **Assumptions to verify with an ASP**: the TIN is entered, not derived from the TRN;
  the exemption reason code is free text; the issuing authority is free text; the tax
  scheme code of a seller's TIN (no TRN) is `TAX`.
- **Not covered yet**: self-billing, exports (`0235:9900000099`), the other transaction
  types (free zone, deemed supply, disclosed agent, e-commerce), and public holidays in
  the issue deadline.

## Validating the XML

`scripts/pint-ae/validate.sh file.xml ...` checks documents against the UBL 2.1 schema and
the official PINT AE Schematron (release 2026.11), as packaged in
`com.helger.phive.rules:phive-rules-peppol-pint` on Maven Central. The script downloads the
pinned jars (SHA-256 checked) to `~/.cache/masaar-pint-ae` and needs `java` and `xmllint`.
It fails on any fatal assertion. CI runs it on the golden files.

After changing the generator, regenerate and re-validate the golden files:

```sh
go test ./internal/einvoice/ -update
scripts/pint-ae/validate.sh internal/einvoice/testdata/*.xml
```

Review the diff of `testdata/` like code: it is the contract with the ASP.

## Adding a provider

Implement `einvoice.Connector` and register it in an `init()`:

```go
type Connector interface {
	Name() string
	Submit(ctx context.Context, s Submission) (ref string, err error)
	Status(ctx context.Context, ref string) (Result, error)
}

func init() { einvoice.Register(myASP{...}) }
```

- `Submit` sends the XML and returns the provider's reference. An error is recorded as
  status `error` (the invoice can be submitted again).
- `Status` reports `submitted` (still processing), `accepted` or `rejected` with a reason.
  The `einvoice_status` job asks every five minutes; on rejection the issuer and the
  submitter are notified.
- Keep credentials in environment variables, never in the database or the repository.
