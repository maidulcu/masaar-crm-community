---
title: Rent payments and cheques
summary: Record rent due, manage post-dated cheques, and send rent reminders.
section: Property management
order: 32
---

## Payments

**Payments** (`/payments`) lists rent due on each lease.

- **New Payment**: the lease, amount, due date, method (bank transfer, cash, cheque, credit
  card, online) and notes.
- A payment is **Pending**, **Received**, **Overdue**, **Failed** or **Refunded**.
- From a payment you can send the tenant a **Payment Confirmation**.

## Post-dated cheques

In the UAE rent is often paid with a set of post-dated cheques. Add them on the lease page in
the **Post-dated cheques** panel.

- **Add cheque** one at a time: number, bank, drawer, amount and date.
- Or build the whole set: the number of **Cheques** (up to 24), the **First cheque no.** and
  **First cheque date**. Masaar splits the rent across them and creates one payment per cheque.
- **Upload scan** keeps a picture of each cheque.

A cheque moves like this:

| From | To |
|---|---|
| In hand | Deposited, On hold, Returned or Replaced |
| Deposited | Cleared or Bounced |
| Bounced | Deposited again, Replaced or Returned |

When a cheque **clears**, its payment is marked received. When it **bounces**, the payment is
marked failed, and you are asked for the bank's reason and any returned-cheque charge.

## Cheque register

**Cheques** (`/cheques`) shows every cheque across your leases, with quick filters:
**To deposit today**, **Next 30 days**, **Awaiting clearance** and **Bounced**. Select several
and click **Mark deposited**, or **Print** the list for the bank. A daily list of cheques to
deposit is sent in the morning.

## Rent reminders (admins set up)

In **Settings → Property Management** (`/settings/property`):

- Turn on **Send reminders by email and WhatsApp**.
- Choose how many days before the due date to remind (3 by default).
- Enter the **Approved WhatsApp template name** and its language. The template needs four
  variables, in this order: tenant name, amount, due date, property.

Masaar sends one reminder before rent is due and one when it is late, only between 9:00 and
20:00. Payments covered by a cheque in hand are skipped, and so are tenants who opted out.
Each lease can turn reminders off.
