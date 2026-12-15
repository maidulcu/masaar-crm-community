---
title: UAE e-invoicing
summary: Create the electronic version of your tax invoices (PINT AE) for the UAE e-invoicing system.
section: Money
order: 52
---

From **1 July 2027**, businesses in the UAE with revenue under AED 50 million must send their
invoices electronically through an **Accredited Service Provider (ASP)**. The ASP must be
appointed by **31 March 2027**. Larger businesses start earlier. Masaar creates the e-invoice in
the official format (PINT AE) from your normal tax invoices.

> Not sure your invoices are ready? Try the free [e-invoicing checker](/e-invoicing): no account needed.

## Set up once

Go to **Settings → E-invoicing** (`/settings/einvoicing`), an admin page, and fill in your
company's details:

- **TIN**: the 10-digit tax identification number, which is your e-invoicing ID.
- **TRN**, if you are registered for VAT.
- Trade licence number and issuing authority, address and emirate.
- **IBAN** for payments.
- The exemption reason code for exempt lines, such as residential rent. Use the code your ASP
  gives you.

## For each invoice

1. Create the tax invoice as usual. See [Invoices and VAT](/help/invoices-and-vat).
2. On the invoice, open the **E-invoice** panel and click **Buyer details & export**.
3. Enter the buyer's details: name, TIN, TRN if they have one, licence and address.
4. Tick the right box when it applies:
   - **The buyer is an individual, not a business.** Sales to individuals are outside
     e-invoicing, so your normal tax invoice is enough.
   - **The buyer is not on e-invoicing yet.** It is still sent through your ASP. Send them the
     PDF tax invoice as well.
5. Click **Download PINT AE XML**, or **Submit to provider**. If something is missing, the panel
   lists exactly what.

## Which document type you get

Masaar picks it for you:

| Invoice | Document |
|---|---|
| At least one line with VAT (standard or zero-rated) | Tax invoice (380) |
| Only exempt or out-of-scope lines, such as residential rent | Commercial invoice (480) |
| Your company has no TRN | Commercial invoice (480), with no VAT |
| Correcting one of these | The matching credit note (381 or 81) |

## Deadline

The panel shows **Issue by** and a date: e-invoices are due within 14 business days. After that it shows
**Issue deadline passed**. Public holidays are not counted, so allow for them yourself.

> Sending to an ASP needs a connection to your chosen provider. Until your server has one, you
> can export the XML.
