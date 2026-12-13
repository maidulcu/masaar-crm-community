---
title: API keys and webhooks
summary: Connect Masaar to your website, forms, Zapier or Make, and get notified when leads change.
section: Settings
order: 90
---

Admins can connect other systems to Masaar. The full technical reference is in
[DEVELOPER.md](https://github.com/maidulcu/masaar-crm-community/blob/main/DEVELOPER.md).

## API keys

1. Go to **Settings → API keys** (`/settings/api-keys`).
2. Create a key. Give it only the permissions (scopes) it needs, and an expiry: 30 days, 90
   days or one year.
3. Copy the key straight away. It is shown only once.

| Scope | Lets the key |
|---|---|
| `lead:create` | Send new leads, for example from your website form |
| `leads:read` / `leads:write` | Read leads / create leads and change their stage and notes |
| `contacts:read` / `contacts:write` | Read / create and update contacts |
| `listings:read` | Read your listings |
| `webhooks:manage` | Manage webhook subscriptions |

A key only ever sees your company's data. Revoke a key you no longer use, or one that may have
leaked.

## Webhooks

Webhooks tell another system when something happens in Masaar.

1. Go to **Settings → Webhooks** (`/settings/webhooks`).
2. Add the URL that should receive the events and choose them: `lead.created`,
   `lead.stage_changed`, `lead.won`, `lead.lost`.
3. Keep the secret. The receiver uses it to check that a message really came from Masaar.
   Messages are signed the Standard Webhooks way, which most tools support.

## Leads from portals and forms

Website forms and lead portals can send leads to Masaar with an API key that has the
`lead:create` scope. Each lead can carry its own reference, so a lead sent twice is not
created twice.
