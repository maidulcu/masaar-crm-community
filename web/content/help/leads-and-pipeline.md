---
title: Leads and the pipeline
summary: Add leads, move them through your sales stages, and share them out across your agents.
section: Sales
order: 10
---

A **lead** is a person interested in buying or renting, linked to a contact. The **Pipeline**
(`/pipeline`) shows every lead as a card in the column of its stage.

## Where leads come from

- **By hand:** click **New Lead** on the Pipeline page.
- **WhatsApp:** in a conversation, click **Create Lead**. See [WhatsApp inbox](/help/whatsapp-inbox).
- **Portals and your website:** leads sent through the lead intake arrive by themselves. See
  [API keys and webhooks](/help/api-and-webhooks).
- **Import:** a CSV of leads. See [Contacts and import](/help/contacts-and-import).

## Add a lead

1. Click **New Lead**.
2. Pick the **Contact**. It must already exist; add it in **Contacts** first if it does not.
3. Choose the **Source**: WhatsApp, Website, Referral, Event, Property Finder, Bayut, Dubizzle
   or Other portal.
4. Optionally add the **Deal Value**, **Notes** and who it is **Assigned To**.

## Move a lead

Drag the card to another column. When you drop it on a won or lost stage, you can write a
**closing reason**, which then shows on the lead.

Click a card to open the lead panel. There you can:

- **Assign** it to an agent, or leave it unassigned.
- Add and remove **tags**.
- See its **History**, write **Notes**, **Log a Call** or **Send Email**.
- **Delete** it, which asks you to confirm.

## Change the stages (admins)

Go to **Settings → Pipeline Stages** (`/settings/pipeline`).

- **Add Stage**, rename it, give it a colour, and drag to reorder.
- Mark a stage as **Won Stage** or **Lost Stage** so reports and webhooks know the outcome.
- Deleting a stage leaves its leads unchanged.
- **Reset Defaults** brings back new, contacted, qualified, proposal, won and lost. Your own
  stages are lost.

## Share leads out automatically (admins)

**Settings → Lead Rotation** (`/settings/lead-rotation`) assigns new leads for you.

| Setting | What it does |
|---|---|
| **Enable Auto-Assignment** | Turns rotation on |
| **Round Robin** | Agents take turns |
| **Capacity-Based** | The lead goes to the agent with the fewest open leads |
| **Max Leads Per Agent** | A cap per agent. 0 means no limit |

Anyone can still reassign a lead by hand.

## Next step

When a lead is ready to buy, create a deal. See [Deals, offers and commissions](/help/deals-offers-commissions).
