-- +goose Up
-- webhook_deliveries becomes the queue outbound webhooks are sent from, so events survive a
-- restart and are retried for about a day. One row per event and subscription.
--   next_attempt_at  when a pending row is due. Rows from before this migration keep NULL,
--                    which is never due: old history is not sent again.
--   locked_until     the row is being sent; past it, the sender is presumed dead.
ALTER TABLE webhook_deliveries
    ADD COLUMN company_id      UUID REFERENCES companies(id) ON DELETE CASCADE,
    ADD COLUMN message_id      TEXT NOT NULL DEFAULT '',
    ADD COLUMN next_attempt_at TIMESTAMPTZ,
    ADD COLUMN locked_until    TIMESTAMPTZ,
    ADD COLUMN last_error      TEXT NOT NULL DEFAULT '';

UPDATE webhook_deliveries d SET company_id = s.company_id
  FROM webhook_subscriptions s WHERE s.id = d.subscription_id;
ALTER TABLE webhook_deliveries ALTER COLUMN company_id SET NOT NULL;

CREATE INDEX idx_webhook_deliveries_company ON webhook_deliveries(company_id, created_at DESC);
CREATE INDEX idx_webhook_deliveries_created ON webhook_deliveries(created_at);
CREATE INDEX idx_webhook_deliveries_pending ON webhook_deliveries(subscription_id, next_attempt_at) WHERE status = 'pending';

-- +goose Down
DROP INDEX IF EXISTS idx_webhook_deliveries_pending;
DROP INDEX IF EXISTS idx_webhook_deliveries_created;
DROP INDEX IF EXISTS idx_webhook_deliveries_company;
ALTER TABLE webhook_deliveries
    DROP COLUMN IF EXISTS last_error,
    DROP COLUMN IF EXISTS locked_until,
    DROP COLUMN IF EXISTS next_attempt_at,
    DROP COLUMN IF EXISTS message_id,
    DROP COLUMN IF EXISTS company_id;
