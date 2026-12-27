package repo

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/maidulcu/masaar-crm/internal/domain"
)

// blankNullable sets every nullable column of one row to NULL, whatever the columns are, so a
// nullable column added later is covered too. Row timestamps are left alone: they always have a value.
func (e *testEnv) blankNullable(t *testing.T, table string, id uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	var set string
	if err := e.pool.QueryRow(ctx, `
		SELECT COALESCE(string_agg(quote_ident(column_name) || ' = NULL', ', '), '')
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND is_nullable = 'YES'
		  AND column_name NOT IN ('created_at', 'updated_at', 'uploaded_at')`, table).Scan(&set); err != nil {
		t.Fatal(err)
	}
	if set == "" {
		t.Fatalf("%s: no nullable columns found", table)
	}
	must(t, e.pool, fmt.Sprintf(`UPDATE %s SET %s WHERE id = $1`, pgx.Identifier{table}.Sanitize(), set), id)
}

// Reading a NULL into a plain Go string or number fails the whole query, so one row with an empty
// field made its list answer 500.
func TestReadsAcceptEmptyFields(t *testing.T) {
	e := setup(t)
	c := e.a
	ctx := c.ctx

	ids := map[string]uuid.UUID{}
	add := func(table, cols, vals string, args ...any) uuid.UUID {
		t.Helper()
		id := uuid.New()
		must(t, e.pool, fmt.Sprintf(`INSERT INTO %s (id, %s) VALUES ($1, %s)`, table, cols, vals), append([]any{id}, args...)...)
		ids[table] = id
		return id
	}
	t.Cleanup(func() { // tables setup's cleanup does not know; children first
		for _, q := range []string{
			`DELETE FROM renewal_communication_log WHERE renewal_id IN (SELECT id FROM lease_renewal_workflows WHERE company_id = $1)`,
			`DELETE FROM lease_renewal_workflows WHERE company_id = $1`,
			`DELETE FROM renewal_communication_templates WHERE company_id = $1`,
			`DELETE FROM maintenance_photos WHERE task_id IN (SELECT id FROM maintenance_tasks WHERE company_id = $1)`,
			`DELETE FROM maintenance_tasks WHERE company_id = $1`,
			`DELETE FROM inspections WHERE company_id = $1`,
			`DELETE FROM inspection_templates WHERE company_id = $1`,
			`DELETE FROM expense_approvals WHERE expense_id IN (SELECT id FROM expenses WHERE company_id = $1)`,
			`DELETE FROM expenses WHERE company_id = $1`,
			`DELETE FROM expense_categories WHERE company_id = $1`,
			`DELETE FROM document_templates WHERE company_id = $1`,
			`DELETE FROM leases WHERE company_id = $1`,
			`DELETE FROM lease_templates WHERE company_id = $1`,
		} {
			_, _ = e.pool.Exec(context.Background(), q, c.id)
		}
	})

	add("notifications", "company_id, user_id, type, title, body", "$2, $3, 'info', 'T', 'B'", c.id, c.user)
	docTpl := add("document_templates", "company_id, template_name, created_by", "$2, 'T', $3", c.id, c.user)
	listing := add("listings", "company_id, title, property_type, price", "$2, 'T', 'apartment', 1", c.id)
	property := add("rental_properties", "company_id, name, property_type", "$2, 'P', 'apartment'", c.id)
	ten := add("tenants", "company_id, full_name_en, id_type", "$2, 'T', 'passport'", c.id)
	leaseTpl := add("lease_templates", "company_id, name, payment_frequency", "$2, 'T', 'monthly'", c.id)
	lease := add("leases", "company_id, property_id, tenant_id, start_date, end_date, monthly_rent, payment_frequency",
		"$2, $3, $4, CURRENT_DATE, CURRENT_DATE + 365, 1, 'monthly'", c.id, property, ten)
	inspTpl := add("inspection_templates", "company_id, template_name, inspection_type", "$2, 'T', 'routine'", c.id)
	insp := add("inspections", "company_id, property_id, scheduled_date, created_by", "$2, $3, NOW(), $4", c.id, property, c.user)
	task := add("maintenance_tasks", "company_id, property_id, maintenance_type, description, priority, status, created_by",
		"$2, $3, 'repair', 'D', 'low', 'pending', $4", c.id, property, c.user)
	add("maintenance_photos", "task_id, photo_url", "$2, 'u'", task)
	cat := add("expense_categories", "company_id, category_name, category_type", "$2, 'C', 'maintenance'", c.id)
	expense := add("expenses", "company_id, category_id, amount, expense_date, created_by", "$2, $3, 1, CURRENT_DATE, $4", c.id, cat, c.user)
	add("expense_approvals", "expense_id, approval_status", "$2, 'pending'", expense)
	renewal := add("lease_renewal_workflows", "company_id, lease_id, renewal_date", "$2, $3, CURRENT_DATE", c.id, lease)
	renewalTpl := add("renewal_communication_templates", "company_id, template_name", "$2, 'T'", c.id)
	add("renewal_communication_log", "renewal_id", "$2", renewal)
	for table, id := range ids {
		e.blankNullable(t, table, id)
	}

	docs, props, tenants := NewDocumentRepo(e.pool), NewRentalPropertyRepo(e.pool), NewTenantRepo(e.pool)
	listings, leases, leaseTpls := NewListingRepo(e.pool), NewLeaseRepo(e.pool), NewLeaseTemplateRepo(e.pool)
	insps, inspTpls := NewInspectionRepo(e.pool), NewInspectionTemplateRepo(e.pool)
	tasks, expenses := NewMaintenanceTaskRepo(e.pool), NewExpenseRepository(e.pool)
	renewals, renewalTpls := NewLeaseRenewalRepo(e.pool), NewRenewalTemplateRepo(e.pool)
	analytics := NewAnalyticsRepository(e.pool, nil)

	one := func(n int, err error) error {
		if err == nil && n != 1 {
			return fmt.Errorf("got %d rows, want 1", n)
		}
		return err
	}
	reads := map[string]func() error{
		"notifications": func() error {
			r, err := NewNotificationRepo(e.pool).ListByUser(ctx, c.user, 1, 10)
			return one(count(r), err)
		},
		"document templates":      func() error { r, err := docs.ListTemplates(ctx, c.id, 1, 10); return one(count(r), err) },
		"document template":       func() error { _, err := docs.GetTemplate(ctx, docTpl); return err },
		"listings":                func() error { r, err := listings.List(ctx, c.id, 1, 10); return one(count(r), err) },
		"listing":                 func() error { _, err := listings.GetByID(ctx, listing); return err },
		"properties":              func() error { r, err := props.List(ctx, c.id, 1, 10); return one(count(r), err) },
		"property":                func() error { _, err := props.GetByID(ctx, property); return err },
		"tenants":                 func() error { r, err := tenants.List(ctx, c.id, 1, 10); return one(count(r), err) },
		"tenant":                  func() error { _, err := tenants.GetByID(ctx, ten); return err },
		"lease templates":         func() error { r, err := leaseTpls.List(ctx, c.id, 1, 10); return one(count(r), err) },
		"lease template":          func() error { _, err := leaseTpls.GetByID(ctx, leaseTpl); return err },
		"leases":                  func() error { r, err := leases.List(ctx, c.id, 1, 10); return one(count(r), err) },
		"lease":                   func() error { _, err := leases.GetByID(ctx, lease); return err },
		"leases by tenant":        func() error { r, err := leases.GetByTenant(ctx, ten); return one(len(r), err) },
		"inspections":             func() error { r, _, err := insps.List(ctx, c.id, 10, 0); return one(len(r), err) },
		"inspections by property": func() error { r, _, err := insps.ListByProperty(ctx, property, 10, 0); return one(len(r), err) },
		"inspection":              func() error { _, err := insps.Get(ctx, insp); return err },
		"inspection templates":    func() error { r, err := inspTpls.List(ctx, c.id); return one(len(r), err) },
		"inspection template":     func() error { _, err := inspTpls.Get(ctx, inspTpl); return err },
		"maintenance":             func() error { r, _, err := tasks.List(ctx, c.id, 10, 0); return one(len(r), err) },
		"maintenance by property": func() error { r, _, err := tasks.ListByProperty(ctx, property, 10, 0); return one(len(r), err) },
		"maintenance by status":   func() error { r, _, err := tasks.ListByStatus(ctx, c.id, "pending", 10, 0); return one(len(r), err) },
		"maintenance task":        func() error { _, err := tasks.Get(ctx, task); return err },
		"maintenance photos":      func() error { r, err := tasks.GetPhotos(ctx, task); return one(len(r), err) },
		"expense categories":      func() error { r, err := expenses.ListCategories(ctx, c.id); return one(len(r), err) },
		"expenses":                func() error { r, _, err := expenses.ListExpenses(ctx, c.id, 10, 0); return one(len(r), err) },
		"expense":                 func() error { _, err := expenses.GetExpense(ctx, expense); return err },
		"expense approval":        func() error { _, err := expenses.GetApprovalByExpense(ctx, expense); return err },
		"renewals":                func() error { r, _, err := renewals.List(ctx, c.id, 10, 0); return one(len(r), err) },
		"renewal":                 func() error { _, err := renewals.Get(ctx, renewal); return err },
		"renewal by lease":        func() error { _, err := renewals.GetByLeaseID(ctx, lease); return err },
		"renewal templates":       func() error { r, err := renewalTpls.List(ctx, c.id); return one(len(r), err) },
		"renewal template":        func() error { _, err := renewalTpls.Get(ctx, renewalTpl); return err },
		"renewal messages": func() error {
			r, err := NewRenewalCommunicationLogRepo(e.pool).GetByRenewalID(ctx, renewal)
			return one(len(r), err)
		},
		"property analytics": func() error {
			r, _, err := analytics.ListPropertiesAnalytics(ctx, c.id, 10, 0)
			return one(len(r), err)
		},
		"one property analytics": func() error { _, err := analytics.GetPropertyAnalytics(ctx, c.id, property); return err },
		"tenant performance":     func() error { r, _, err := analytics.ListTenantsPerformance(ctx, c.id, 10, 0); return one(len(r), err) },
		"one tenant performance": func() error { _, err := analytics.GetTenantPerformance(ctx, c.id, ten); return err },
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			if err := read(); err != nil {
				t.Error(err)
			}
		})
	}

	// Empty amounts of money still have a currency, and rows of another company stay invisible.
	if l, err := listings.GetByID(ctx, listing); err != nil || l.Currency != "AED" || l.RentPeriod != nil {
		t.Errorf("listing = %+v, %v; want currency AED and no rent period", l, err)
	}
	if _, err := tenants.GetByID(e.b.ctx, ten); err == nil {
		t.Error("company B read company A's tenant")
	}
}

func count[T any](r *domain.PaginatedResult[T]) int {
	if r == nil {
		return 0
	}
	return len(r.Data)
}

// The one-tenant report failed for every tenant: its average-stay and on-time queries were invalid SQL.
func TestTenantPerformanceAverages(t *testing.T) {
	e := setup(t)
	c := e.a
	property, ten, lease := uuid.New(), uuid.New(), uuid.New()
	must(t, e.pool, `INSERT INTO rental_properties (id, company_id, name, property_type) VALUES ($1, $2, 'P', 'apartment')`, property, c.id)
	must(t, e.pool, `INSERT INTO tenants (id, company_id, full_name_en, id_type) VALUES ($1, $2, 'T', 'passport')`, ten, c.id)
	must(t, e.pool, `INSERT INTO leases (id, company_id, property_id, tenant_id, start_date, end_date, monthly_rent, payment_frequency, status)
		VALUES ($1, $2, $3, $4, '2025-01-01', '2025-04-11', 1, 'monthly', 'expired')`, lease, c.id, property, ten)
	for i, paid := range []string{"2025-02-01", "2025-03-05"} { // on time, then late
		must(t, e.pool, `INSERT INTO payments (id, company_id, lease_id, amount, due_date, paid_date, status, payment_method)
			VALUES ($1, $2, $3, 1, $4::date, $5::date, 'received', 'cash')`, uuid.New(), c.id, lease, []string{"2025-02-01", "2025-03-01"}[i], paid)
	}
	m, err := NewAnalyticsRepository(e.pool, nil).GetTenantPerformance(c.ctx, c.id, ten)
	if err != nil {
		t.Fatal(err)
	}
	if m.AverageStay != 100 || m.PaymentOnTimeRate != 50 {
		t.Errorf("average stay %v, on time %v; want 100 days and 50%%", m.AverageStay, m.PaymentOnTimeRate)
	}
}
