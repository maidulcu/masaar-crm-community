-- +goose Up
-- Every company needs a company_settings row: the company settings page, invoices, 2FA,
-- e-invoicing and other settings read or update it. Sign-up creates one, but companies
-- added another way (e.g. by hand in SQL) can lack it. Same defaults as sign-up.
INSERT INTO company_settings (company_id, name, vat_number, business_address)
SELECT c.id, LEFT(c.name, 255), '', ''
  FROM companies c
 WHERE NOT EXISTS (SELECT 1 FROM company_settings s WHERE s.company_id = c.id)
ON CONFLICT (company_id) DO NOTHING;

-- +goose Down
-- Nothing to undo: the rows may hold details a company has entered since.
SELECT 1;
