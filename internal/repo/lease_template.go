package repo

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/maidulcu/masaar-crm/internal/domain"
	"github.com/maidulcu/masaar-crm/internal/tenant"
)

type LeaseTemplateRepo struct {
	db *pgxpool.Pool
}

func NewLeaseTemplateRepo(db *pgxpool.Pool) *LeaseTemplateRepo {
	return &LeaseTemplateRepo{db: db}
}

func (r *LeaseTemplateRepo) List(ctx context.Context, companyID uuid.UUID, page, limit int) (*domain.PaginatedResult[domain.LeaseTemplate], error) {
	offset := (page - 1) * limit

	const countQ = `SELECT COUNT(*) FROM lease_templates WHERE company_id = $1`
	var total int
	if err := r.db.QueryRow(ctx, countQ, companyID).Scan(&total); err != nil {
		return nil, fmt.Errorf("count templates: %w", err)
	}

	const q = `
		SELECT id, company_id, name, COALESCE(description, ''), COALESCE(is_default, FALSE), payment_frequency, COALESCE(payment_day_of_month, 0),
		       COALESCE(auto_generate_payments, TRUE), COALESCE(default_security_deposit_percent, 0), COALESCE(default_utility_charges, 0),
		       COALESCE(default_late_fee_percent, 0), COALESCE(default_lease_duration_months, 0), COALESCE(default_notice_period_days, 0),
		       COALESCE(default_renewal_duration_months, 0), COALESCE(template_document_url, ''), COALESCE(terms_conditions, ''), COALESCE(status, 'active'),
		       created_at, updated_at, created_by, updated_by
		FROM lease_templates
		WHERE company_id = $1
		ORDER BY is_default DESC, created_at DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.db.Query(ctx, q, companyID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	defer rows.Close()

	var templates []domain.LeaseTemplate
	for rows.Next() {
		var t domain.LeaseTemplate
		if err := rows.Scan(
			&t.ID, &t.CompanyID, &t.Name, &t.Description, &t.IsDefault, &t.PaymentFrequency, &t.PaymentDayOfMonth,
			&t.AutoGeneratePayments, &t.DefaultSecurityDepositPct, &t.DefaultUtilityCharges,
			&t.DefaultLateFeePercent, &t.DefaultLeaseDurationMonths, &t.DefaultNoticePeriodDays,
			&t.DefaultRenewalDurationMonths, &t.TemplateDocumentURL, &t.TermsConditions, &t.Status,
			&t.CreatedAt, &t.UpdatedAt, &t.CreatedBy, &t.UpdatedBy,
		); err != nil {
			return nil, fmt.Errorf("scan template: %w", err)
		}
		templates = append(templates, t)
	}

	return &domain.PaginatedResult[domain.LeaseTemplate]{
		Data:  templates,
		Total: total,
		Page:  page,
		Limit: limit,
	}, nil
}

func (r *LeaseTemplateRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.LeaseTemplate, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	const q = `
		SELECT id, company_id, name, COALESCE(description, ''), COALESCE(is_default, FALSE), payment_frequency, COALESCE(payment_day_of_month, 0),
		       COALESCE(auto_generate_payments, TRUE), COALESCE(default_security_deposit_percent, 0), COALESCE(default_utility_charges, 0),
		       COALESCE(default_late_fee_percent, 0), COALESCE(default_lease_duration_months, 0), COALESCE(default_notice_period_days, 0),
		       COALESCE(default_renewal_duration_months, 0), COALESCE(template_document_url, ''), COALESCE(terms_conditions, ''), COALESCE(status, 'active'),
		       created_at, updated_at, created_by, updated_by
		FROM lease_templates WHERE id = $1 AND company_id = $2
	`
	t := &domain.LeaseTemplate{}
	err = r.db.QueryRow(ctx, q, id, cid).Scan(
		&t.ID, &t.CompanyID, &t.Name, &t.Description, &t.IsDefault, &t.PaymentFrequency, &t.PaymentDayOfMonth,
		&t.AutoGeneratePayments, &t.DefaultSecurityDepositPct, &t.DefaultUtilityCharges,
		&t.DefaultLateFeePercent, &t.DefaultLeaseDurationMonths, &t.DefaultNoticePeriodDays,
		&t.DefaultRenewalDurationMonths, &t.TemplateDocumentURL, &t.TermsConditions, &t.Status,
		&t.CreatedAt, &t.UpdatedAt, &t.CreatedBy, &t.UpdatedBy,
	)
	if err != nil {
		return nil, fmt.Errorf("get template by id: %w", err)
	}
	return t, nil
}

func (r *LeaseTemplateRepo) Create(ctx context.Context, t *domain.LeaseTemplate) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	t.CompanyID = cid // never trust a company id supplied by the client
	const q = `
		INSERT INTO lease_templates (
			id, company_id, name, description, is_default, payment_frequency, payment_day_of_month,
			auto_generate_payments, default_security_deposit_percent, default_utility_charges,
			default_late_fee_percent, default_lease_duration_months, default_notice_period_days,
			default_renewal_duration_months, template_document_url, terms_conditions, status,
			created_by, updated_by
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19
		)
		RETURNING created_at, updated_at
	`
	t.ID = uuid.New()
	err = r.db.QueryRow(ctx, q,
		t.ID, t.CompanyID, t.Name, t.Description, t.IsDefault, t.PaymentFrequency, t.PaymentDayOfMonth,
		t.AutoGeneratePayments, t.DefaultSecurityDepositPct, t.DefaultUtilityCharges,
		t.DefaultLateFeePercent, t.DefaultLeaseDurationMonths, t.DefaultNoticePeriodDays,
		t.DefaultRenewalDurationMonths, t.TemplateDocumentURL, t.TermsConditions, t.Status,
		t.CreatedBy, t.UpdatedBy,
	).Scan(&t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return err
	}
	return r.makeOnlyDefault(ctx, cid, t)
}

// makeOnlyDefault clears is_default on the company's other templates when t is the default.
// Nothing enforced a single default, so several could be set and GetDefault returned an arbitrary one.
func (r *LeaseTemplateRepo) makeOnlyDefault(ctx context.Context, cid uuid.UUID, t *domain.LeaseTemplate) error {
	if !t.IsDefault {
		return nil
	}
	_, err := r.db.Exec(ctx, `UPDATE lease_templates SET is_default = FALSE WHERE company_id = $1 AND id <> $2 AND is_default`, cid, t.ID)
	return err
}

// ErrLeaseTemplateNotFound is returned when a template does not exist in the caller's company; it
// wraps pgx.ErrNoRows so handlers answer 404.
var ErrLeaseTemplateNotFound = fmt.Errorf("lease template not found: %w", pgx.ErrNoRows)

func (r *LeaseTemplateRepo) Update(ctx context.Context, t *domain.LeaseTemplate) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	const q = `
		UPDATE lease_templates
		SET name=$1, description=$2, is_default=$3, payment_frequency=$4, payment_day_of_month=$5,
		    auto_generate_payments=$6, default_security_deposit_percent=$7, default_utility_charges=$8,
		    default_late_fee_percent=$9, default_lease_duration_months=$10, default_notice_period_days=$11,
		    default_renewal_duration_months=$12, template_document_url=$13, terms_conditions=$14,
		    status=$15, updated_by=$16, updated_at=NOW()
		WHERE id=$17 AND company_id=$18
		RETURNING updated_at
	`
	err = r.db.QueryRow(ctx, q,
		t.Name, t.Description, t.IsDefault, t.PaymentFrequency, t.PaymentDayOfMonth,
		t.AutoGeneratePayments, t.DefaultSecurityDepositPct, t.DefaultUtilityCharges,
		t.DefaultLateFeePercent, t.DefaultLeaseDurationMonths, t.DefaultNoticePeriodDays,
		t.DefaultRenewalDurationMonths, t.TemplateDocumentURL, t.TermsConditions,
		t.Status, t.UpdatedBy, t.ID, cid,
	).Scan(&t.UpdatedAt)
	if err != nil {
		return err
	}
	return r.makeOnlyDefault(ctx, cid, t)
}

func (r *LeaseTemplateRepo) Delete(ctx context.Context, id uuid.UUID) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `DELETE FROM lease_templates WHERE id=$1 AND company_id=$2`, id, cid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrLeaseTemplateNotFound
	}
	return nil
}

func (r *LeaseTemplateRepo) GetDefault(ctx context.Context, companyID uuid.UUID) (*domain.LeaseTemplate, error) {
	const q = `
		SELECT id, company_id, name, COALESCE(description, ''), COALESCE(is_default, FALSE), payment_frequency, COALESCE(payment_day_of_month, 0),
		       COALESCE(auto_generate_payments, TRUE), COALESCE(default_security_deposit_percent, 0), COALESCE(default_utility_charges, 0),
		       COALESCE(default_late_fee_percent, 0), COALESCE(default_lease_duration_months, 0), COALESCE(default_notice_period_days, 0),
		       COALESCE(default_renewal_duration_months, 0), COALESCE(template_document_url, ''), COALESCE(terms_conditions, ''), COALESCE(status, 'active'),
		       created_at, updated_at, created_by, updated_by
		FROM lease_templates
		WHERE company_id = $1 AND is_default = TRUE
		ORDER BY updated_at DESC
		LIMIT 1
	`
	t := &domain.LeaseTemplate{}
	err := r.db.QueryRow(ctx, q, companyID).Scan(
		&t.ID, &t.CompanyID, &t.Name, &t.Description, &t.IsDefault, &t.PaymentFrequency, &t.PaymentDayOfMonth,
		&t.AutoGeneratePayments, &t.DefaultSecurityDepositPct, &t.DefaultUtilityCharges,
		&t.DefaultLateFeePercent, &t.DefaultLeaseDurationMonths, &t.DefaultNoticePeriodDays,
		&t.DefaultRenewalDurationMonths, &t.TemplateDocumentURL, &t.TermsConditions, &t.Status,
		&t.CreatedAt, &t.UpdatedAt, &t.CreatedBy, &t.UpdatedBy,
	)
	if err != nil {
		return nil, fmt.Errorf("get default template: %w", err)
	}
	return t, nil
}
