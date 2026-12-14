---
title: Contacts, organisations and import
summary: Add contacts, record their consent, merge duplicates, and import or export spreadsheets.
section: Sales
order: 12
---

A **contact** is a person: a buyer, seller, tenant or landlord. Leads, deals, conversations
and tasks all hang off a contact.

## Add a contact

In **Contacts** (`/contacts`), click **Add Contact**.

- **WhatsApp Number** and **Full Name** are required. Email and language are optional.
- Tick the consent boxes if the person agreed to **WhatsApp messages** or **emails**.
  Broadcasts only reach contacts who agreed.

> Enter numbers in full international form, such as +971501234567. Spaces, 00 and brackets are
> fine. A local number like 0501234567 is refused, because the country cannot be guessed.

## Find and merge duplicates (admins)

Click **Find duplicates** on the Contacts page. Contacts are grouped when they share an email
or a full name, or when one's second phone is another's WhatsApp number.

1. In a group, choose **Keep this one**.
2. Click **Merge into selected**.

The kept contact gets the others' leads, offers, viewings, conversations, consent and tasks,
and its empty fields are filled from theirs. The others are deleted. This cannot be undone.

## Organisations

**Organisations** (`/organisations`) groups contacts by company, for example a developer or a
corporate tenant. Click **New organisation** to add one.

## Import

**Import / Export** (`/import-export`) is for agents and admins.

1. Click **Download template** for the kind of data you are importing.
2. Fill it in and save it as **.csv**. At most 500 rows per file.
3. Upload it. You see how many rows were **Imported**, **Skipped** and had **Errors**, with the
   reason for each error.

| File | Columns |
|---|---|
| Contacts | `phone_wa` and `full_name` (required), `email`, `language` (en/ar), `consent_whatsapp` and `consent_email` (yes/no) |
| Leads | `contact_phone` (required, the contact must exist), `stage`, `source`, `deal_value`, `currency` (default AED), `notes` |

Import contacts before their leads.

## Export

On the same page, **Download CSV** exports your contacts, leads or listings.
