-- +goose Up
-- Safety for open sign-up on a shared, hosted deployment.

-- When the user proved they own their email address. Every existing user, and every user
-- created by an admin, an invitation or a partner, counts as verified (the default). Only a
-- public sign-up on a deployment with REQUIRE_EMAIL_VERIFICATION=true inserts NULL.
ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified_at TIMESTAMPTZ DEFAULT NOW();

-- When the user accepted the terms of service and privacy policy at sign-up.
ALTER TABLE users ADD COLUMN IF NOT EXISTS terms_accepted_at TIMESTAMPTZ;

-- Record caps per company. NULL means no limit (every existing company, self-hosted installs,
-- partner-provisioned companies). Set at public sign-up from SIGNUP_MAX_* settings.
ALTER TABLE companies ADD COLUMN IF NOT EXISTS max_leads INT CHECK (max_leads IS NULL OR max_leads > 0);
ALTER TABLE companies ADD COLUMN IF NOT EXISTS max_listings INT CHECK (max_listings IS NULL OR max_listings > 0);
ALTER TABLE companies ADD COLUMN IF NOT EXISTS max_properties INT CHECK (max_properties IS NULL OR max_properties > 0);

-- Enforce the caps on every insert path (UI, API keys, webhooks, imports, WhatsApp). The
-- company row is locked so two concurrent inserts cannot both take the last slot.
-- TG_ARGV[0] is the companies column holding the cap; TG_ARGV[1] an extra WHERE clause.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION enforce_company_record_limit() RETURNS trigger AS $$
DECLARE
  cap INT;
  used INT;
BEGIN
  EXECUTE format('SELECT %I FROM companies WHERE id = $1 FOR UPDATE', TG_ARGV[0])
     INTO cap USING NEW.company_id;
  IF cap IS NULL THEN
    RETURN NEW;
  END IF;
  EXECUTE format('SELECT COUNT(*) FROM %I WHERE company_id = $1 %s', TG_TABLE_NAME, COALESCE(TG_ARGV[1], ''))
     INTO used USING NEW.company_id;
  IF used >= cap THEN
    RAISE EXCEPTION 'record_limit:%', TG_TABLE_NAME USING ERRCODE = 'P0001', HINT = 'company plan limit reached';
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER leads_enforce_company_limit
  BEFORE INSERT ON leads
  FOR EACH ROW EXECUTE FUNCTION enforce_company_record_limit('max_leads', 'AND deleted_at IS NULL');
CREATE TRIGGER listings_enforce_company_limit
  BEFORE INSERT ON listings
  FOR EACH ROW EXECUTE FUNCTION enforce_company_record_limit('max_listings');
CREATE TRIGGER rental_properties_enforce_company_limit
  BEFORE INSERT ON rental_properties
  FOR EACH ROW EXECUTE FUNCTION enforce_company_record_limit('max_properties');

-- +goose Down
-- Only the limits and the verification flag are removed. terms_accepted_at stays: it is the
-- record of each user's consent.
DROP TRIGGER IF EXISTS rental_properties_enforce_company_limit ON rental_properties;
DROP TRIGGER IF EXISTS listings_enforce_company_limit ON listings;
DROP TRIGGER IF EXISTS leads_enforce_company_limit ON leads;
DROP FUNCTION IF EXISTS enforce_company_record_limit();
ALTER TABLE companies DROP COLUMN IF EXISTS max_properties;
ALTER TABLE companies DROP COLUMN IF EXISTS max_listings;
ALTER TABLE companies DROP COLUMN IF EXISTS max_leads;
ALTER TABLE users DROP COLUMN IF EXISTS email_verified_at;
