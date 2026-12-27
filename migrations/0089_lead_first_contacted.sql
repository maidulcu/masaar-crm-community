-- +goose Up
-- last_contacted_at existed but nothing ever set it, and the "average response time" KPI
-- read it as if it were the first contact. The two are now separate: first_contacted_at is
-- set once, last_contacted_at moves with every contact.
ALTER TABLE leads ADD COLUMN first_contacted_at TIMESTAMPTZ;

-- Fill both from the history already recorded: WhatsApp messages sent by a person, emails
-- sent to the contact, completed call/meeting tasks and completed viewings. Records that
-- name only a contact belong to the contact's newest lead at that time.
WITH contact_events AS (
    SELECT c.id AS contact_id, c.company_id, e.created_at::timestamptz AS at
      FROM email_history e
      JOIN contacts c ON c.company_id = e.company_id AND c.email <> '' AND LOWER(c.email) = LOWER(e.to_email)
     WHERE e.status = 'sent'
    UNION ALL
    SELECT t.related_id, t.company_id, t.completed_at
      FROM tasks t
     WHERE t.status = 'done' AND t.type IN ('call','meeting') AND t.related_type = 'contact' AND t.completed_at IS NOT NULL
    UNION ALL
    SELECT v.contact_id, v.company_id, v.checked_out_at
      FROM viewings v
     WHERE v.status = 'completed' AND v.lead_id IS NULL AND v.checked_out_at IS NOT NULL
), events AS (
    SELECT h.lead_id, h.company_id, h.created_at::timestamptz AS at
      FROM communication_history h
     WHERE h.direction = 'outbound'
    UNION ALL
    SELECT t.related_id, t.company_id, t.completed_at
      FROM tasks t
     WHERE t.status = 'done' AND t.type IN ('call','meeting') AND t.related_type = 'lead' AND t.completed_at IS NOT NULL
    UNION ALL
    SELECT v.lead_id, v.company_id, v.checked_out_at
      FROM viewings v
     WHERE v.status = 'completed' AND v.lead_id IS NOT NULL AND v.checked_out_at IS NOT NULL
    UNION ALL
    SELECT l.id, ce.company_id, ce.at
      FROM contact_events ce
      JOIN LATERAL (
          SELECT id FROM leads
           WHERE contact_id = ce.contact_id AND company_id = ce.company_id AND created_at <= ce.at AND deleted_at IS NULL
           ORDER BY created_at DESC, id DESC LIMIT 1
      ) l ON TRUE
), bounds AS (
    SELECT l.id,
           LEAST(MIN(e.at), l.last_contacted_at)    AS first_at,
           GREATEST(MAX(e.at), l.last_contacted_at) AS last_at
      FROM leads l
      LEFT JOIN events e ON e.lead_id = l.id AND e.company_id = l.company_id AND e.at >= l.created_at
     GROUP BY l.id, l.last_contacted_at
)
UPDATE leads l
   SET first_contacted_at = b.first_at, last_contacted_at = b.last_at
  FROM bounds b
 WHERE b.id = l.id AND b.first_at IS NOT NULL;

-- +goose Down
ALTER TABLE leads DROP COLUMN IF EXISTS first_contacted_at;
