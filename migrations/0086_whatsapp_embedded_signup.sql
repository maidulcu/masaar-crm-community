-- +goose Up

-- Companies connect their own WhatsApp number through Meta's Embedded Signup. Each such account
-- holds its own business token (sealed with WA_TOKEN_KEY), so the deployment can send and receive
-- for many companies through one Meta app while each company pays Meta directly.
ALTER TABLE wa_accounts
    ADD COLUMN IF NOT EXISTS access_token_enc TEXT,
    ADD COLUMN IF NOT EXISTS two_step_pin_enc TEXT,
    ADD COLUMN IF NOT EXISTS business_id      TEXT,
    ADD COLUMN IF NOT EXISTS coexistence      BOOLEAN NOT NULL DEFAULT FALSE;

-- A number with its own token is the company's, and inbound webhooks are routed by it, so it can
-- be connected to only one company at a time. Disconnecting clears the token and frees it.
CREATE UNIQUE INDEX IF NOT EXISTS idx_wa_accounts_own_number
    ON wa_accounts(phone_number_id) WHERE access_token_enc IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_wa_accounts_waba ON wa_accounts(waba_id) WHERE waba_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_wa_accounts_waba;
DROP INDEX IF EXISTS idx_wa_accounts_own_number;
-- The columns are kept: they hold connected accounts' credentials, which cannot be rebuilt.
