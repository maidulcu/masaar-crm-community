---
title: Invoices and VAT
summary: Issue UAE VAT invoices from a deal, record payment, and correct them with credit notes.
section: Money
order: 50
---

Masaar issues tax invoices that follow UAE VAT rules. Your company's name, address and TRN come
from **Settings → Company**.

## Create an invoice

Invoices are issued from a deal, so the sale is tracked from lead to payment.

1. Open the deal and click **+ New Invoice**.
2. Check the **Customer name** (taken from the deal's contact), and add their address. For a
   business customer, add their **TRN**.
3. Add a line for each item: **Description**, **Qty**, **Unit price** and **VAT category**.
4. Optionally set the **Supply date** and **Notes**.
5. Click **Issue invoice**.

| VAT category | Use for |
|---|---|
| Standard rated | Most services, such as brokerage commission and commercial rent |
| Zero rated | Supplies the law taxes at 0%, such as the first supply of a new residential building |
| Exempt | Exempt supplies, such as residential rent after the first supply |
| Out of scope | Amounts outside VAT, such as fees collected on behalf of a government body |

Ask your tax adviser when unsure which category applies.

> Without a company TRN, the document says it is not a tax invoice and charges no VAT.

## After issuing

On the invoice page:

- **Print / Save as PDF** to send it.
- **Mark as Sent**, then **Mark as Paid**. Invoices are **Draft**, **Sent**, **Paid** or **Void**.
- **Issue credit note** to correct it. Give a reason, and an amount if you are crediting only
  part. Leave the amount empty to credit the whole invoice.
- **Void** a draft or sent invoice that has no credit notes. A reason is required.

Changing an invoice's status and issuing credit notes is for admins.

The **Invoices** list (`/invoices`) shows the subtotal, VAT and total. Credit notes are
subtracted and void invoices are left out.

## E-invoicing

To send invoices through the UAE e-invoicing system, see [UAE e-invoicing](/help/e-invoicing).
