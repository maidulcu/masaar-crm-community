package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/maidulcu/masaar-crm/internal/domain"
	"github.com/maidulcu/masaar-crm/internal/tenant"
)

type LeaseRepo struct {
	db *pgxpool.Pool
}

func NewLeaseRepo(db *pgxpool.Pool) *LeaseRepo {
	return &LeaseRepo{db: db}
}

func (r *LeaseRepo) List(ctx context.Context, companyID uuid.UUID, page, limit int) (*domain.PaginatedResult[domain.Lease], error) {
	offset := (page - 1) * limit

	const countQ = `SELECT COUNT(*) FROM leases WHERE company_id = $1`
	var total int
	if err := r.db.QueryRow(ctx, countQ, companyID).Scan(&total); err != nil {
		return nil, fmt.Errorf("count leases: %w", err)
	}

	const q = `
		SELECT id, company_id, property_id, tenant_id, template_id, start_date, end_date,
		       renewal_start_date, renewal_end_date, monthly_rent, COALESCE(currency, 'AED'), COALESCE(security_deposit, 0),
		       COALESCE(utility_charges, 0), COALESCE(late_fee_percent, 0), payment_frequency, COALESCE(payment_day_of_month, 0),
		       COALESCE(auto_generate_payments, TRUE), last_generated_payment_date, COALESCE(notice_period_days, 0),
		       move_out_date, move_out_inspection_date, COALESCE(lease_document_url,''),
		       signed_by_landlord_date, signed_by_tenant_date, COALESCE(ejari_number,''), COALESCE(ejari_url,''),
		       COALESCE(status, 'active'), COALESCE(termination_reason, ''), termination_date, COALESCE(notes, ''),
		       created_at, updated_at, created_by, updated_by
		FROM leases
		WHERE company_id = $1
		ORDER BY start_date DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.db.Query(ctx, q, companyID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list leases: %w", err)
	}
	defer rows.Close()

	var leases []domain.Lease
	for rows.Next() {
		var l domain.Lease
		if err := rows.Scan(
			&l.ID, &l.CompanyID, &l.PropertyID, &l.TenantID, &l.TemplateID, &l.StartDate, &l.EndDate,
			&l.RenewalStartDate, &l.RenewalEndDate, &l.MonthlyRent, &l.Currency, &l.SecurityDeposit,
			&l.UtilityCharges, &l.LateFeePct, &l.PaymentFrequency, &l.PaymentDayOfMonth,
			&l.AutoGeneratePayments, &l.LastGeneratedPaymentDt, &l.NoticePeriodDays,
			&l.MoveOutDate, &l.MoveOutInspectionDate, &l.LeaseDocumentURL,
			&l.SignedByLandlordDate, &l.SignedByTenantDate, &l.EjariNumber, &l.EjariURL,
			&l.Status, &l.TerminationReason, &l.TerminationDate, &l.Notes,
			&l.CreatedAt, &l.UpdatedAt, &l.CreatedBy, &l.UpdatedBy,
		); err != nil {
			return nil, fmt.Errorf("scan lease: %w", err)
		}
		leases = append(leases, l)
	}

	return &domain.PaginatedResult[domain.Lease]{
		Data:  leases,
		Total: total,
		Page:  page,
		Limit: limit,
	}, nil
}

func (r *LeaseRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.Lease, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	const q = `
		SELECT id, company_id, property_id, tenant_id, template_id, start_date, end_date,
		       renewal_start_date, renewal_end_date, monthly_rent, COALESCE(currency, 'AED'), COALESCE(security_deposit, 0),
		       COALESCE(utility_charges, 0), COALESCE(late_fee_percent, 0), payment_frequency, COALESCE(payment_day_of_month, 0),
		       COALESCE(auto_generate_payments, TRUE), last_generated_payment_date, COALESCE(notice_period_days, 0),
		       move_out_date, move_out_inspection_date, COALESCE(lease_document_url,''),
		       signed_by_landlord_date, signed_by_tenant_date, COALESCE(ejari_number,''), COALESCE(ejari_url,''),
		       COALESCE(status, 'active'), COALESCE(termination_reason, ''), termination_date, COALESCE(notes, ''),
		       created_at, updated_at, created_by, updated_by
		FROM leases WHERE id = $1 AND company_id = $2
	`
	l := &domain.Lease{}
	err = r.db.QueryRow(ctx, q, id, cid).Scan(
		&l.ID, &l.CompanyID, &l.PropertyID, &l.TenantID, &l.TemplateID, &l.StartDate, &l.EndDate,
		&l.RenewalStartDate, &l.RenewalEndDate, &l.MonthlyRent, &l.Currency, &l.SecurityDeposit,
		&l.UtilityCharges, &l.LateFeePct, &l.PaymentFrequency, &l.PaymentDayOfMonth,
		&l.AutoGeneratePayments, &l.LastGeneratedPaymentDt, &l.NoticePeriodDays,
		&l.MoveOutDate, &l.MoveOutInspectionDate, &l.LeaseDocumentURL,
		&l.SignedByLandlordDate, &l.SignedByTenantDate, &l.EjariNumber, &l.EjariURL,
		&l.Status, &l.TerminationReason, &l.TerminationDate, &l.Notes,
		&l.CreatedAt, &l.UpdatedAt, &l.CreatedBy, &l.UpdatedBy,
	)
	if err != nil {
		return nil, fmt.Errorf("get lease by id: %w", err)
	}
	return l, nil
}

// ErrLeaseOverlap is returned by Create when the property already has an active lease covering
// part of the requested period.
var ErrLeaseOverlap = errors.New("property has an overlapping active lease")

// ErrLeaseNotFound is returned when a lease does not exist in the caller's company; it wraps
// pgx.ErrNoRows so handlers answer 404.
var ErrLeaseNotFound = fmt.Errorf("lease not found: %w", pgx.ErrNoRows)

// HasActiveOverlap reports whether the property has another active lease whose dates overlap
// [start, end]. It only applies to single-unit properties: a building with several units can
// legitimately have concurrent leases and a lease does not say which unit it is for.
func (r *LeaseRepo) HasActiveOverlap(ctx context.Context, propertyID uuid.UUID, start, end time.Time, excludeID uuid.UUID) (bool, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return false, err
	}
	var clash bool
	err = r.db.QueryRow(ctx, `
		SELECT COALESCE((SELECT COALESCE(units_count, 1) FROM rental_properties WHERE id = $1 AND company_id = $2), 1) <= 1
		   AND EXISTS (
		        SELECT 1 FROM leases
		        WHERE property_id = $1 AND company_id = $2 AND status = 'active' AND id <> $5
		          AND start_date <= $4 AND end_date >= $3)`,
		propertyID, cid, start, end, excludeID).Scan(&clash)
	return clash, err
}

func (r *LeaseRepo) Create(ctx context.Context, l *domain.Lease) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	l.CompanyID = cid // never trust a company id supplied by the client
	if err := r.assertOwned(ctx, cid, l.PropertyID, l.TenantID, l.TemplateID); err != nil {
		return err
	}
	if l.Status == domain.LeaseStatusActive {
		if clash, err := r.HasActiveOverlap(ctx, l.PropertyID, l.StartDate, l.EndDate, uuid.Nil); err != nil {
			return err
		} else if clash {
			return ErrLeaseOverlap
		}
	}
	const q = `
		INSERT INTO leases (
			id, company_id, property_id, tenant_id, template_id, start_date, end_date,
			renewal_start_date, renewal_end_date, monthly_rent, currency, security_deposit,
			utility_charges, late_fee_percent, payment_frequency, payment_day_of_month,
			auto_generate_payments, notice_period_days, lease_document_url,
			signed_by_landlord_date, signed_by_tenant_date, ejari_number, ejari_url,
			status, notes, created_by, updated_by
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19,
			$20, $21, $22, $23, $24, $25, $26, $27
		)
		RETURNING created_at, updated_at
	`
	l.ID = uuid.New()
	return r.db.QueryRow(ctx, q,
		l.ID, l.CompanyID, l.PropertyID, l.TenantID, l.TemplateID, l.StartDate, l.EndDate,
		l.RenewalStartDate, l.RenewalEndDate, l.MonthlyRent, l.Currency, l.SecurityDeposit,
		l.UtilityCharges, l.LateFeePct, l.PaymentFrequency, l.PaymentDayOfMonth,
		l.AutoGeneratePayments, l.NoticePeriodDays, l.LeaseDocumentURL,
		l.SignedByLandlordDate, l.SignedByTenantDate, l.EjariNumber, l.EjariURL,
		l.Status, l.Notes, l.CreatedBy, l.UpdatedBy,
	).Scan(&l.CreatedAt, &l.UpdatedAt)
}

func (r *LeaseRepo) Update(ctx context.Context, l *domain.Lease) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	const q = `
		UPDATE leases
		SET monthly_rent=$1, security_deposit=$2, utility_charges=$3, late_fee_percent=$4,
		    payment_frequency=$5, payment_day_of_month=$6, auto_generate_payments=$7,
		    last_generated_payment_date=$8, notice_period_days=$9, move_out_date=$10,
		    move_out_inspection_date=$11, lease_document_url=$12,
		    signed_by_landlord_date=$13, signed_by_tenant_date=$14, ejari_number=$15, ejari_url=$16,
		    status=$17, termination_reason=$18, termination_date=$19, notes=$20,
		    renewal_start_date=$21, renewal_end_date=$22, updated_by=$23, updated_at=NOW()
		WHERE id=$24 AND company_id=$25
		RETURNING updated_at
	`
	return r.db.QueryRow(ctx, q,
		l.MonthlyRent, l.SecurityDeposit, l.UtilityCharges, l.LateFeePct,
		l.PaymentFrequency, l.PaymentDayOfMonth, l.AutoGeneratePayments,
		l.LastGeneratedPaymentDt, l.NoticePeriodDays, l.MoveOutDate,
		l.MoveOutInspectionDate, l.LeaseDocumentURL,
		l.SignedByLandlordDate, l.SignedByTenantDate, l.EjariNumber, l.EjariURL,
		l.Status, l.TerminationReason, l.TerminationDate, l.Notes,
		l.RenewalStartDate, l.RenewalEndDate, l.UpdatedBy, l.ID, cid,
	).Scan(&l.UpdatedAt)
}

func (r *LeaseRepo) Delete(ctx context.Context, id uuid.UUID) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `DELETE FROM leases WHERE id=$1 AND company_id=$2`, id, cid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrLeaseNotFound
	}
	return nil
}

func (r *LeaseRepo) GetActiveByProperty(ctx context.Context, propertyID uuid.UUID) ([]domain.Lease, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	const q = `
		SELECT id, company_id, property_id, tenant_id, template_id, start_date, end_date,
		       renewal_start_date, renewal_end_date, monthly_rent, COALESCE(currency, 'AED'), COALESCE(security_deposit, 0),
		       COALESCE(utility_charges, 0), COALESCE(late_fee_percent, 0), payment_frequency, COALESCE(payment_day_of_month, 0),
		       COALESCE(auto_generate_payments, TRUE), last_generated_payment_date, COALESCE(notice_period_days, 0),
		       move_out_date, move_out_inspection_date, COALESCE(lease_document_url,''),
		       signed_by_landlord_date, signed_by_tenant_date, COALESCE(ejari_number,''), COALESCE(ejari_url,''),
		       COALESCE(status, 'active'), COALESCE(termination_reason, ''), termination_date, COALESCE(notes, ''),
		       created_at, updated_at, created_by, updated_by
		FROM leases
		WHERE property_id = $1 AND company_id = $2 AND status = 'active'
		ORDER BY start_date DESC
	`
	rows, err := r.db.Query(ctx, q, propertyID, cid)
	if err != nil {
		return nil, fmt.Errorf("get active leases by property: %w", err)
	}
	defer rows.Close()

	var leases []domain.Lease
	for rows.Next() {
		var l domain.Lease
		if err := rows.Scan(
			&l.ID, &l.CompanyID, &l.PropertyID, &l.TenantID, &l.TemplateID, &l.StartDate, &l.EndDate,
			&l.RenewalStartDate, &l.RenewalEndDate, &l.MonthlyRent, &l.Currency, &l.SecurityDeposit,
			&l.UtilityCharges, &l.LateFeePct, &l.PaymentFrequency, &l.PaymentDayOfMonth,
			&l.AutoGeneratePayments, &l.LastGeneratedPaymentDt, &l.NoticePeriodDays,
			&l.MoveOutDate, &l.MoveOutInspectionDate, &l.LeaseDocumentURL,
			&l.SignedByLandlordDate, &l.SignedByTenantDate, &l.EjariNumber, &l.EjariURL,
			&l.Status, &l.TerminationReason, &l.TerminationDate, &l.Notes,
			&l.CreatedAt, &l.UpdatedAt, &l.CreatedBy, &l.UpdatedBy,
		); err != nil {
			return nil, fmt.Errorf("scan lease: %w", err)
		}
		leases = append(leases, l)
	}
	return leases, nil
}

func (r *LeaseRepo) GetByTenant(ctx context.Context, tenantID uuid.UUID) ([]domain.Lease, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	const q = `
		SELECT id, company_id, property_id, tenant_id, template_id, start_date, end_date,
		       renewal_start_date, renewal_end_date, monthly_rent, COALESCE(currency, 'AED'), COALESCE(security_deposit, 0),
		       COALESCE(utility_charges, 0), COALESCE(late_fee_percent, 0), payment_frequency, COALESCE(payment_day_of_month, 0),
		       COALESCE(auto_generate_payments, TRUE), last_generated_payment_date, COALESCE(notice_period_days, 0),
		       move_out_date, move_out_inspection_date, COALESCE(lease_document_url,''),
		       signed_by_landlord_date, signed_by_tenant_date, COALESCE(ejari_number,''), COALESCE(ejari_url,''),
		       COALESCE(status, 'active'), COALESCE(termination_reason, ''), termination_date, COALESCE(notes, ''),
		       created_at, updated_at, created_by, updated_by
		FROM leases
		WHERE tenant_id = $1 AND company_id = $2
		ORDER BY start_date DESC
	`
	rows, err := r.db.Query(ctx, q, tenantID, cid)
	if err != nil {
		return nil, fmt.Errorf("get leases by tenant: %w", err)
	}
	defer rows.Close()

	var leases []domain.Lease
	for rows.Next() {
		var l domain.Lease
		if err := rows.Scan(
			&l.ID, &l.CompanyID, &l.PropertyID, &l.TenantID, &l.TemplateID, &l.StartDate, &l.EndDate,
			&l.RenewalStartDate, &l.RenewalEndDate, &l.MonthlyRent, &l.Currency, &l.SecurityDeposit,
			&l.UtilityCharges, &l.LateFeePct, &l.PaymentFrequency, &l.PaymentDayOfMonth,
			&l.AutoGeneratePayments, &l.LastGeneratedPaymentDt, &l.NoticePeriodDays,
			&l.MoveOutDate, &l.MoveOutInspectionDate, &l.LeaseDocumentURL,
			&l.SignedByLandlordDate, &l.SignedByTenantDate, &l.EjariNumber, &l.EjariURL,
			&l.Status, &l.TerminationReason, &l.TerminationDate, &l.Notes,
			&l.CreatedAt, &l.UpdatedAt, &l.CreatedBy, &l.UpdatedBy,
		); err != nil {
			return nil, fmt.Errorf("scan lease: %w", err)
		}
		leases = append(leases, l)
	}
	return leases, nil
}

func (r *LeaseRepo) UpdateLastGeneratedPaymentDate(ctx context.Context, leaseID uuid.UUID, date *time.Time) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx,
		`UPDATE leases SET last_generated_payment_date=$1, updated_at=NOW() WHERE id=$2 AND company_id=$3`,
		date, leaseID, cid,
	)
	return err
}

// assertOwned verifies that the property, tenant and (optional) template a lease points at
// all belong to the given company, so a lease can never reference another company's data.
func (r *LeaseRepo) assertOwned(ctx context.Context, cid, propertyID, tenantID uuid.UUID, templateID *uuid.UUID) error {
	var ok bool
	err := r.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM rental_properties WHERE id = $1 AND company_id = $4)
		   AND EXISTS (SELECT 1 FROM tenants WHERE id = $2 AND company_id = $4)
		   AND ($3::uuid IS NULL OR EXISTS (SELECT 1 FROM lease_templates WHERE id = $3 AND company_id = $4))`,
		propertyID, tenantID, templateID, cid).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrForeignReference
	}
	return nil
}
