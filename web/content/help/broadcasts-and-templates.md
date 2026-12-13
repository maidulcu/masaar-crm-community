---
title: Broadcasts and templates
summary: Send an approved WhatsApp message to a group of contacts, and keep quick replies for the inbox.
section: WhatsApp
order: 24
---

## Two kinds of template

| | Meta templates | Message templates |
|---|---|---|
| What | Messages approved by Meta | Your own saved replies |
| Where you make them | Meta's WhatsApp Manager | **Msg Templates** in Masaar (`/message-templates`) |
| Used for | Broadcasts, reminders, messages outside the 24-hour window | **Quick Reply** in the inbox |

## Send a broadcast (admins)

A broadcast sends one Meta-approved template to many contacts. Go to **Broadcasts**
(`/broadcasts`) and click **New broadcast**.

1. Give it a **Name**.
2. Enter the **Approved template name** exactly as in WhatsApp Manager (lowercase letters,
   digits and underscores) and its **Template language**.
3. Enter the **Template variables**, one per line. `{{name}}` and `{{first_name}}` are replaced
   with each contact's name.
4. Choose who gets it by **Lead tag**, **Lead stage** and **Source**.
5. Check the preview line: how many contacts it reaches, and how many are skipped for having no
   consent or having opted out.
6. **Save as draft**, then **Send**.

A broadcast that is sending can be stopped with **Cancel**. Each one counts messages that are
queued, sent, delivered, read, failed and skipped.

> Broadcasts only reach contacts who agreed to WhatsApp messages. Anyone can reply STOP or
> «إيقاف» to opt out.

Sending speed is set in **Settings → WhatsApp Inbox** under **Messages per minute** (30 by
default).

## Message templates

In **Msg Templates**, add a **Name**, a **Category** and the **Message Body**. Use `{{1}}`,
`{{2}}` for the parts you fill in each time. Only **Active** templates appear under
**Quick Reply**.
