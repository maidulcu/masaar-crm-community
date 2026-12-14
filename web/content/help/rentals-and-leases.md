---
title: Rentals and leases
summary: Add your rental properties and tenants, sign leases, and handle renewals.
section: Property management
order: 30
---

The path is **property → tenant → lease → payments and cheques → renewal**.

## Rental properties

**Rentals** (`/rentals`), then **+ New Property**: name, type, emirate, area, address, number
of units, beds, baths, size and parking. The property page shows how many units are occupied,
its registration details (title deed, municipality number, building and unit number) and
amenities.

## Tenants

**Tenants** (`/tenants`), then **New Tenant**.

- Required: **Full Name (EN)**, **Email** and **ID Number**.
- Optional: Arabic name, WhatsApp number, nationality, ID type (Emirates ID, passport, visa,
  driving licence) and expiry, employer, income, an emergency contact and notes.

## Leases

**Leases** (`/leases`), then **New Lease**.

- Required: **Tenant**, **Property**, **Start Date**, **End Date** and **Monthly Rent**.
- Optional: unit number, security deposit, **Payment Frequency** (monthly, bi-monthly,
  quarterly, semi-annual, annual), payment day, **Ejari Number** and notes.

A lease is **active**, **renewed**, **terminated** or **expired**.

On the lease page you can:

- Set the **Agent responsible**.
- Enter the **Ejari registration expiry**. Alerts go out 30 days, 7 days and on the day it
  expires.
- Turn **Rent reminders to the tenant** on or off. See
  [Rent payments and cheques](/help/rent-payments-and-cheques).
- Add the tenant's **post-dated cheques**.
- **Start renewal**.

**Lease Templates** (`/lease-templates`) save your usual terms (frequency, duration, notice,
deposit, late fee, terms and conditions) so new leases start from them.

## Renewals

Masaar alerts you before a lease ends: by default 120, 90, 60 and 30 days before. Change this in
**Settings → Property Management** (admins).

A renewal moves through **pending**, **in progress**, **offer sent**, then **accepted**,
**rejected** or **expired**. On the renewal page:

1. **Propose New Rent**.
2. **Send Offer** by email or WhatsApp, using a renewal template.
3. **Respond to Counter Offer** if the tenant answers with another figure.
4. **Accept** or **Reject**.

**Renewal Tmpls** (`/renewal-templates`) holds the email and WhatsApp wording for offers, with
placeholders like `{{name}}`. The default notice period for a rent change is 90 days.
