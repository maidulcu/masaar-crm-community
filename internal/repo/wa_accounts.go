package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/maidulcu/masaar-crm/internal/domain"
	"github.com/maidulcu/masaar-crm/internal/tenant"
)

// WAAccountRepo stores per-company WhatsApp accounts. A company may have more than one
// (a Cloud API number and a BSP number, for example), and each thread belongs to one account.
type WAAccountRepo struct {
	db *pgxpool.Pool
}

func NewWAAccountRepo(db *pgxpool.Pool) *WAAccountRepo {
	return &WAAccountRepo{db: db}
}

// waAccountColumns is the read order shared by scanWAAccount callers.
const waAccountColumns = `
	id, company_id, provider, status,
	COALESCE(bsp_slug, ''), COALESCE(bsp_client_ref, ''),
	COALESCE(phone_e164, ''), COALESCE(display_name, ''),
	COALESCE(waba_id, ''), COALESCE(messaging_account_id, ''), COALESCE(waac_id, ''),
	COALESCE(phone_number_id, ''), COALESCE(external_id, ''), COALESCE(session_ref, ''),
	COALESCE(billing_mode, ''), linked_by, linked_at, last_seen_at,
	last_error, risk_flags, created_at, updated_at,
	COALESCE(business_id, ''), access_token_enc IS NOT NULL, coexistence
`

type waAccountScanner interface {
	Scan(dest ...any) error
}

func scanWAAccount(s waAccountScanner) (*domain.WAAccount, error) {
	a := &domain.WAAccount{}
	if err := s.Scan(
		&a.ID, &a.CompanyID, &a.Provider, &a.Status,
		&a.BSPSlug, &a.BSPClientRef,
		&a.PhoneE164, &a.DisplayName,
		&a.WABAID, &a.MessagingAccountID, &a.WAACID,
		&a.PhoneNumberID, &a.ExternalID, &a.SessionRef,
		&a.BillingMode, &a.LinkedBy, &a.LinkedAt, &a.LastSeenAt,
		&a.LastError, &a.RiskFlags, &a.CreatedAt, &a.UpdatedAt,
		&a.BusinessID, &a.OwnToken, &a.Coexistence,
	); err != nil {
		return nil, err
	}
	return a, nil
}

// Create stores a new account for the caller's company. Provider and status must already be set;
// an empty status defaults to pending so a row can be created before the provider is contacted.
func (r *WAAccountRepo) Create(ctx context.Context, a *domain.WAAccount) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	if a.Provider == "" {
		return fmt.Errorf("create whatsapp account: provider is required")
	}
	if a.Status == "" {
		a.Status = domain.WAAccountPending
	}
	riskFlags := string(a.RiskFlags)
	if riskFlags == "" {
		riskFlags = "{}"
	}
	const q = `
		INSERT INTO wa_accounts (
			company_id, provider, bsp_slug, bsp_client_ref, status, phone_e164, display_name,
			waba_id, messaging_account_id, waac_id, phone_number_id, external_id, session_ref,
			billing_mode, linked_by, linked_at, risk_flags
		) VALUES (
			$1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, NULLIF($6, ''), NULLIF($7, ''),
			NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''), NULLIF($11, ''), NULLIF($12, ''), NULLIF($13, ''),
			NULLIF($14, ''), $15, $16, $17::jsonb
		)
		RETURNING id, company_id, created_at, updated_at
	`
	err = r.db.QueryRow(ctx, q,
		cid, a.Provider, a.BSPSlug, a.BSPClientRef, a.Status, a.PhoneE164, a.DisplayName,
		a.WABAID, a.MessagingAccountID, a.WAACID, a.PhoneNumberID, a.ExternalID, a.SessionRef,
		a.BillingMode, a.LinkedBy, a.LinkedAt, riskFlags,
	).Scan(&a.ID, &a.CompanyID, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create whatsapp account: %w", err)
	}
	return nil
}

// List returns the caller's accounts, newest first.
func (r *WAAccountRepo) List(ctx context.Context) ([]domain.WAAccount, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `SELECT `+waAccountColumns+`
		FROM wa_accounts WHERE company_id = $1 ORDER BY created_at DESC`, cid)
	if err != nil {
		return nil, fmt.Errorf("list whatsapp accounts: %w", err)
	}
	defer rows.Close()

	var accounts []domain.WAAccount
	for rows.Next() {
		a, err := scanWAAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("scan whatsapp account: %w", err)
		}
		accounts = append(accounts, *a)
	}
	return accounts, rows.Err()
}

// Get returns one account belonging to the caller's company.
func (r *WAAccountRepo) Get(ctx context.Context, id uuid.UUID) (*domain.WAAccount, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	a, err := scanWAAccount(r.db.QueryRow(ctx, `SELECT `+waAccountColumns+`
		FROM wa_accounts WHERE id = $1 AND company_id = $2`, id, cid))
	if err != nil {
		return nil, fmt.Errorf("get whatsapp account: %w", err)
	}
	return a, nil
}

// ResolveByPhoneNumberID looks an account up for one company, for signed inbound webhooks.
// Callers must verify the provider's signature first; the account row is the only source of
// the company, never the payload. The company is passed in because the legacy deployment-wide
// number can legitimately appear under more than one company.
func (r *WAAccountRepo) ResolveByPhoneNumberID(ctx context.Context, companyID uuid.UUID, phoneNumberID string) (*domain.WAAccount, error) {
	if phoneNumberID == "" {
		return nil, fmt.Errorf("resolve whatsapp account: phone number id is empty")
	}
	a, err := scanWAAccount(r.db.QueryRow(ctx, `SELECT `+waAccountColumns+`
		FROM wa_accounts WHERE company_id = $1 AND phone_number_id = $2`, companyID, phoneNumberID))
	if err != nil {
		return nil, fmt.Errorf("resolve whatsapp account by phone number id: %w", err)
	}
	return a, nil
}

// EnsureDeploymentAccount makes the environment-configured Cloud API number visible as an
// account row for its company. It is idempotent: startup can call it on every boot.
func (r *WAAccountRepo) EnsureDeploymentAccount(ctx context.Context, companyID uuid.UUID, phoneNumberID, displayName string) (*domain.WAAccount, error) {
	if phoneNumberID == "" {
		return nil, fmt.Errorf("ensure whatsapp account: phone number id is required")
	}
	const q = `
		INSERT INTO wa_accounts (company_id, provider, status, phone_number_id, display_name, linked_at)
		VALUES ($1, 'cloud_api', 'connected', $2, NULLIF($3, ''), NOW())
		ON CONFLICT (company_id, phone_number_id) WHERE phone_number_id IS NOT NULL DO NOTHING
		RETURNING ` + waAccountColumns
	a, err := scanWAAccount(r.db.QueryRow(ctx, q, companyID, phoneNumberID, displayName))
	if err == nil {
		return a, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("ensure whatsapp account: %w", err)
	}

	// The number exists already: this is a later startup.
	a, err = r.ResolveByPhoneNumberID(ctx, companyID, phoneNumberID)
	if err != nil {
		return nil, err
	}
	if displayName != "" && a.DisplayName == "" {
		if _, err := r.db.Exec(ctx,
			`UPDATE wa_accounts SET display_name = $2, updated_at = NOW() WHERE id = $1`,
			a.ID, displayName); err != nil {
			return nil, fmt.Errorf("ensure whatsapp account: set display name: %w", err)
		}
		a.DisplayName = displayName
	}
	return a, nil
}

// UpdateStatus records a lifecycle transition and the last error, touching last_seen_at when
// the account becomes connected. Empty lastError clears the previous error.
func (r *WAAccountRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status domain.WAAccountStatus, lastError string) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE wa_accounts
		SET status = $3,
		    last_error = $4,
		    last_seen_at = CASE WHEN $3 = 'connected' THEN NOW() ELSE last_seen_at END,
		    updated_at = NOW()
		WHERE id = $1 AND company_id = $2`, id, cid, status, lastError)
	if err != nil {
		return fmt.Errorf("update whatsapp account status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// LinkThreads attaches the company's still-unlinked threads to an account. The migration does
// this for existing data; onboarding uses it when an account is created after threads exist.
func (r *WAAccountRepo) LinkThreads(ctx context.Context, accountID uuid.UUID) (int64, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return 0, err
	}
	a, err := r.Get(ctx, accountID)
	if err != nil {
		return 0, err
	}
	if a.PhoneNumberID == "" {
		return 0, nil
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE whatsapp_threads
		SET account_id = $1
		WHERE company_id = $2 AND account_id IS NULL AND wa_account_id = $3`,
		accountID, cid, a.PhoneNumberID)
	if err != nil {
		return 0, fmt.Errorf("link whatsapp threads: %w", err)
	}
	return tag.RowsAffected(), nil
}

// UpdateLastSeen marks an account as seen now, for health reporting.
func (r *WAAccountRepo) UpdateLastSeen(ctx context.Context, id uuid.UUID) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx,
		`UPDATE wa_accounts SET last_seen_at = $3, updated_at = NOW() WHERE id = $1 AND company_id = $2`,
		id, cid, time.Now())
	return err
}

// ErrWANumberTaken means the number is already connected, with its own token, to another company.
var ErrWANumberTaken = errors.New("this WhatsApp number is connected to another company")

// SaveConnected stores a number the company connected itself (Embedded Signup), with its sealed
// business token and two-step PIN. Connecting the same number again updates the existing row,
// so threads stay attached to it. a must carry PhoneNumberID; the rest is copied as given.
func (r *WAAccountRepo) SaveConnected(ctx context.Context, a *domain.WAAccount, tokenEnc, pinEnc string) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	if a.PhoneNumberID == "" || tokenEnc == "" {
		return fmt.Errorf("save whatsapp account: phone number id and token are required")
	}
	const q = `
		INSERT INTO wa_accounts (
			company_id, provider, status, phone_number_id, waba_id, business_id, phone_e164,
			display_name, coexistence, billing_mode, linked_by, linked_at, last_seen_at,
			access_token_enc, two_step_pin_enc
		) VALUES (
			$1, 'cloud_api', 'connected', $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''),
			NULLIF($6, ''), $7, 'client_card', $8, NOW(), NOW(), $9, NULLIF($10, '')
		)
		ON CONFLICT (company_id, phone_number_id) WHERE phone_number_id IS NOT NULL DO UPDATE SET
			provider = 'cloud_api', status = 'connected',
			waba_id = EXCLUDED.waba_id, business_id = EXCLUDED.business_id,
			phone_e164 = COALESCE(EXCLUDED.phone_e164, wa_accounts.phone_e164),
			display_name = COALESCE(EXCLUDED.display_name, wa_accounts.display_name),
			coexistence = EXCLUDED.coexistence, billing_mode = EXCLUDED.billing_mode,
			linked_by = EXCLUDED.linked_by, linked_at = NOW(), last_seen_at = NOW(),
			access_token_enc = EXCLUDED.access_token_enc,
			two_step_pin_enc = COALESCE(EXCLUDED.two_step_pin_enc, wa_accounts.two_step_pin_enc),
			last_error = '', updated_at = NOW()
		RETURNING ` + waAccountColumns
	got, err := scanWAAccount(r.db.QueryRow(ctx, q, cid, a.PhoneNumberID, a.WABAID, a.BusinessID,
		a.PhoneE164, a.DisplayName, a.Coexistence, a.LinkedBy, tokenEnc, pinEnc))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrWANumberTaken
	}
	if err != nil {
		return fmt.Errorf("save whatsapp account: %w", err)
	}
	*a = *got
	return nil
}

// SenderCredentials returns the phone number id and sealed token to send from, for the caller's
// company. phoneNumberID picks the number a thread is on; empty picks the company's first
// connected number. pgx.ErrNoRows means the company has no such number with its own token.
func (r *WAAccountRepo) SenderCredentials(ctx context.Context, phoneNumberID string) (string, string, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return "", "", err
	}
	var pnid, tok string
	err = r.db.QueryRow(ctx, `
		SELECT phone_number_id, access_token_enc FROM wa_accounts
		WHERE company_id = $1 AND access_token_enc IS NOT NULL AND status IN ('connected','degraded')
		  AND ($2 = '' OR phone_number_id = $2)
		ORDER BY linked_at NULLS LAST, created_at
		LIMIT 1`, cid, phoneNumberID).Scan(&pnid, &tok)
	if err != nil {
		return "", "", err
	}
	return pnid, tok, nil
}

// HasOwnNumber reports whether the caller's company has connected a number of its own (in any
// state), which means it must never fall back to the deployment-wide number.
func (r *WAAccountRepo) HasOwnNumber(ctx context.Context) (bool, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return false, err
	}
	var ok bool
	err = r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM wa_accounts
		WHERE company_id = $1 AND (access_token_enc IS NOT NULL OR coexistence OR business_id IS NOT NULL))`, cid).Scan(&ok)
	return ok, err
}

// ResolveOwnNumber finds the company that connected a number itself, for signed inbound
// webhooks. It deliberately reads across companies: the verified webhook names only the number,
// and a number with its own token belongs to exactly one company (idx_wa_accounts_own_number).
// pgx.ErrNoRows means no company connected it; the caller may then use the deployment company.
func (r *WAAccountRepo) ResolveOwnNumber(ctx context.Context, phoneNumberID string) (*domain.WAAccount, error) {
	if phoneNumberID == "" {
		return nil, pgx.ErrNoRows
	}
	return scanWAAccount(r.db.QueryRow(ctx, `SELECT `+waAccountColumns+`
		FROM wa_accounts WHERE phone_number_id = $1 AND access_token_enc IS NOT NULL`, phoneNumberID))
}

// Disconnect forgets the account's token and PIN and marks it logged out, returning the sealed
// token it had (empty if none) so the caller can unsubscribe from Meta. The row and its threads
// are kept, so the history stays readable and reconnecting the number reuses them.
func (r *WAAccountRepo) Disconnect(ctx context.Context, id uuid.UUID, reason string) (*domain.WAAccount, string, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, "", err
	}
	var tok string
	err = r.db.QueryRow(ctx, `SELECT COALESCE(access_token_enc, '') FROM wa_accounts WHERE id = $1 AND company_id = $2`,
		id, cid).Scan(&tok)
	if err != nil {
		return nil, "", err
	}
	a, err := scanWAAccount(r.db.QueryRow(ctx, `
		UPDATE wa_accounts SET status = 'logged_out', access_token_enc = NULL, two_step_pin_enc = NULL,
		       last_error = $3, updated_at = NOW()
		WHERE id = $1 AND company_id = $2
		RETURNING `+waAccountColumns, id, cid, reason))
	if err != nil {
		return nil, "", fmt.Errorf("disconnect whatsapp account: %w", err)
	}
	return a, tok, nil
}

// DisconnectByWABA handles Meta telling us (signed webhook) that a business removed our app from
// its Messaging account: every number on it with its own token is logged out. It reads across
// companies for the same reason as ResolveOwnNumber, and returns the affected accounts.
func (r *WAAccountRepo) DisconnectByWABA(ctx context.Context, wabaID, reason string) ([]domain.WAAccount, error) {
	if wabaID == "" {
		return nil, nil
	}
	rows, err := r.db.Query(ctx, `
		UPDATE wa_accounts SET status = 'logged_out', access_token_enc = NULL, two_step_pin_enc = NULL,
		       last_error = $2, updated_at = NOW()
		WHERE waba_id = $1 AND access_token_enc IS NOT NULL
		RETURNING `+waAccountColumns, wabaID, reason)
	if err != nil {
		return nil, fmt.Errorf("disconnect whatsapp accounts by messaging account: %w", err)
	}
	defer rows.Close()
	var out []domain.WAAccount
	for rows.Next() {
		a, err := scanWAAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}
