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

type ViewingRepo struct {
	db *pgxpool.Pool
}

func NewViewingRepo(db *pgxpool.Pool) *ViewingRepo {
	return &ViewingRepo{db: db}
}

const viewingCols = `
	v.id, v.listing_id, v.contact_id, v.agent_id, v.lead_id,
	v.scheduled_at, v.duration_min, v.status, v.address, v.notes,
	v.checked_in_at, v.checked_out_at, v.reminder_sent,
	v.created_at, v.updated_at`

func scanViewing(row interface{ Scan(...any) error }, v *domain.Viewing) error {
	return row.Scan(
		&v.ID, &v.ListingID, &v.ContactID, &v.AgentID, &v.LeadID,
		&v.ScheduledAt, &v.DurationMin, &v.Status, &v.Address, &v.Notes,
		&v.CheckedInAt, &v.CheckedOutAt, &v.ReminderSent,
		&v.CreatedAt, &v.UpdatedAt,
	)
}

// Create inserts a new viewing.
func (r *ViewingRepo) Create(ctx context.Context, v *domain.Viewing) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	v.ID = uuid.New()
	if v.DurationMin <= 0 {
		v.DurationMin = 30
	}
	if v.Status == "" {
		v.Status = domain.ViewingScheduled
	}
	// Every referenced entity must belong to the caller's company.
	const q = `
		INSERT INTO viewings
			(id, company_id, listing_id, contact_id, agent_id, lead_id,
			 scheduled_at, duration_min, status, address, notes)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11
		WHERE EXISTS (SELECT 1 FROM contacts WHERE id = $4 AND company_id = $2)
		  AND ($3::uuid IS NULL OR EXISTS (SELECT 1 FROM listings WHERE id = $3 AND company_id = $2))
		  AND ($5::uuid IS NULL OR EXISTS (SELECT 1 FROM users WHERE id = $5 AND company_id = $2))
		  AND ($6::uuid IS NULL OR EXISTS (SELECT 1 FROM leads WHERE id = $6 AND company_id = $2))
		RETURNING created_at, updated_at
	`
	return r.db.QueryRow(ctx, q,
		v.ID, cid, v.ListingID, v.ContactID, v.AgentID, v.LeadID,
		v.ScheduledAt, v.DurationMin, v.Status, v.Address, v.Notes,
	).Scan(&v.CreatedAt, &v.UpdatedAt)
}

// GetByID returns a single viewing with joined contact, listing title, agent name.
func (r *ViewingRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.Viewing, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	const q = `
		SELECT ` + viewingCols + `,
		       c.id, c.phone_wa, c.full_name, COALESCE(c.email,''), c.language, c.lead_score,
		       COALESCE(l.title,''), COALESCE(u.name,'')
		FROM viewings v
		JOIN contacts c ON c.id = v.contact_id AND c.company_id = v.company_id
		LEFT JOIN listings l ON l.id = v.listing_id AND l.company_id = v.company_id
		LEFT JOIN users    u ON u.id = v.agent_id AND u.company_id = v.company_id
		WHERE v.id = $1 AND v.company_id = $2
	`
	var vw domain.Viewing
	var c domain.Contact
	err = r.db.QueryRow(ctx, q, id, cid).Scan(
		&vw.ID, &vw.ListingID, &vw.ContactID, &vw.AgentID, &vw.LeadID,
		&vw.ScheduledAt, &vw.DurationMin, &vw.Status, &vw.Address, &vw.Notes,
		&vw.CheckedInAt, &vw.CheckedOutAt, &vw.ReminderSent,
		&vw.CreatedAt, &vw.UpdatedAt,
		&c.ID, &c.PhoneWA, &c.FullName, &c.Email, &c.Language, &c.LeadScore,
		&vw.ListingTitle, &vw.AgentName,
	)
	if err != nil {
		return nil, fmt.Errorf("viewing not found: %w", err)
	}
	vw.Contact = &c
	return &vw, nil
}

// ViewingFilter for list queries.
type ViewingFilter struct {
	AgentID   *uuid.UUID
	ContactID *uuid.UUID
	ListingID *uuid.UUID
	Status    string
	From      *time.Time // scheduled_at >= From
	To        *time.Time // scheduled_at <= To
	Page      int
	Limit     int
}

// List returns viewings matching the filter, ordered by scheduled_at ASC.
func (r *ViewingRepo) List(ctx context.Context, f ViewingFilter) ([]domain.Viewing, int, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	if f.Limit == 0 {
		f.Limit = 100
	}
	if f.Page < 1 {
		f.Page = 1
	}
	offset := (f.Page - 1) * f.Limit

	args := []any{cid}
	conds := []string{"v.company_id = $1"}
	n := 2

	if f.AgentID != nil {
		conds = append(conds, fmt.Sprintf("v.agent_id = $%d", n))
		args = append(args, *f.AgentID)
		n++
	}
	if f.ContactID != nil {
		conds = append(conds, fmt.Sprintf("v.contact_id = $%d", n))
		args = append(args, *f.ContactID)
		n++
	}
	if f.ListingID != nil {
		conds = append(conds, fmt.Sprintf("v.listing_id = $%d", n))
		args = append(args, *f.ListingID)
		n++
	}
	if f.Status != "" {
		conds = append(conds, fmt.Sprintf("v.status = $%d", n))
		args = append(args, f.Status)
		n++
	}
	if f.From != nil {
		conds = append(conds, fmt.Sprintf("v.scheduled_at >= $%d", n))
		args = append(args, *f.From)
		n++
	}
	if f.To != nil {
		conds = append(conds, fmt.Sprintf("v.scheduled_at <= $%d", n))
		args = append(args, *f.To)
		n++
	}

	where := "WHERE " + joinAnd(conds)

	var total int
	countArgs := make([]any, len(args))
	copy(countArgs, args)
	if err := r.db.QueryRow(ctx, "SELECT COUNT(*) FROM viewings v "+where, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, f.Limit, offset)
	q := fmt.Sprintf(`
		SELECT `+viewingCols+`,
		       c.id, c.phone_wa, c.full_name, COALESCE(c.email,''), c.language, c.lead_score,
		       COALESCE(l.title,''), COALESCE(u.name,'')
		FROM viewings v
		JOIN contacts  c ON c.id = v.contact_id AND c.company_id = v.company_id
		LEFT JOIN listings l ON l.id = v.listing_id AND l.company_id = v.company_id
		LEFT JOIN users    u ON u.id = v.agent_id AND u.company_id = v.company_id
		%s
		ORDER BY v.scheduled_at ASC
		LIMIT $%d OFFSET $%d
	`, where, n, n+1)

	rows, err := r.db.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var viewings []domain.Viewing
	for rows.Next() {
		var vw domain.Viewing
		var c domain.Contact
		if err := rows.Scan(
			&vw.ID, &vw.ListingID, &vw.ContactID, &vw.AgentID, &vw.LeadID,
			&vw.ScheduledAt, &vw.DurationMin, &vw.Status, &vw.Address, &vw.Notes,
			&vw.CheckedInAt, &vw.CheckedOutAt, &vw.ReminderSent,
			&vw.CreatedAt, &vw.UpdatedAt,
			&c.ID, &c.PhoneWA, &c.FullName, &c.Email, &c.Language, &c.LeadScore,
			&vw.ListingTitle, &vw.AgentName,
		); err != nil {
			return nil, 0, err
		}
		vw.Contact = &c
		viewings = append(viewings, vw)
	}
	return viewings, total, nil
}

// Update replaces mutable fields on a viewing.
func (r *ViewingRepo) Update(ctx context.Context, v *domain.Viewing) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	const q = `
		UPDATE viewings
		SET listing_id=$1, agent_id=$2, lead_id=$3,
		    scheduled_at=$4, duration_min=$5, address=$6, notes=$7,
		    -- a rescheduled viewing gets a fresh reminder
		    reminder_sent = reminder_sent AND scheduled_at = $4,
		    updated_at=NOW()
		WHERE id=$8 AND company_id=$9
		  AND ($1::uuid IS NULL OR EXISTS (SELECT 1 FROM listings WHERE id = $1 AND company_id = $9))
		  AND ($2::uuid IS NULL OR EXISTS (SELECT 1 FROM users WHERE id = $2 AND company_id = $9))
		  AND ($3::uuid IS NULL OR EXISTS (SELECT 1 FROM leads WHERE id = $3 AND company_id = $9))
		RETURNING updated_at
	`
	return r.db.QueryRow(ctx, q,
		v.ListingID, v.AgentID, v.LeadID,
		v.ScheduledAt, v.DurationMin, v.Address, v.Notes,
		v.ID, cid,
	).Scan(&v.UpdatedAt)
}

// UpdateStatus changes the viewing status (confirm, check-in, complete, cancel, no-show).
// A completed viewing marks its lead as contacted.
func (r *ViewingRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status domain.ViewingStatus) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	var q string
	switch status {
	case domain.ViewingCheckedIn:
		q = `UPDATE viewings SET status=$1, checked_in_at=NOW(), updated_at=NOW() WHERE id=$2 AND company_id=$3`
	case domain.ViewingCompleted:
		q = `UPDATE viewings SET status=$1, checked_out_at=NOW(), updated_at=NOW() WHERE id=$2 AND company_id=$3`
	default:
		q = `UPDATE viewings SET status=$1, updated_at=NOW() WHERE id=$2 AND company_id=$3`
	}
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var contactID uuid.UUID
		var leadID *uuid.UUID
		err := tx.QueryRow(ctx, q+` RETURNING contact_id, lead_id`, status, id, cid).Scan(&contactID, &leadID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // no such viewing in this company: nothing to do
		}
		if err != nil || status != domain.ViewingCompleted {
			return err
		}
		if leadID != nil {
			return touchLead(ctx, tx, cid, *leadID)
		}
		return touchContactLead(ctx, tx, cid, contactID)
	})
}

// Delete hard-deletes a viewing.
func (r *ViewingRepo) Delete(ctx context.Context, id uuid.UUID) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `DELETE FROM viewings WHERE id=$1 AND company_id=$2`, id, cid)
	return err
}

// CheckConflict returns true if the agent already has a viewing that overlaps
// the proposed time window [start, start+durationMin). Excludes cancelledviewing.
func (r *ViewingRepo) CheckConflict(ctx context.Context, agentID uuid.UUID, start time.Time, durationMin int, excludeID *uuid.UUID) (bool, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return false, err
	}
	end := start.Add(time.Duration(durationMin) * time.Minute)
	q := `
		SELECT EXISTS (
			SELECT 1 FROM viewings
			WHERE agent_id = $1 AND company_id = $4
			  AND status NOT IN ('cancelled','no_show','completed')
			  AND scheduled_at < $3
			  AND (scheduled_at + duration_min * interval '1 minute') > $2
	`
	args := []any{agentID, start, end, cid}
	if excludeID != nil {
		q += " AND id <> $5"
		args = append(args, *excludeID)
	}
	q += ")"

	var conflict bool
	err = r.db.QueryRow(ctx, q, args...).Scan(&conflict)
	return conflict, err
}

// DueForReminder returns viewings scheduled within the next `withinMinutes` minutes
// that haven't had a reminder sent yet.
func (r *ViewingRepo) DueForReminder(ctx context.Context, withinMinutes int) ([]domain.Viewing, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	cutoff := time.Now().UTC().Add(time.Duration(withinMinutes) * time.Minute)
	const q = `
		SELECT ` + viewingCols + `,
		       c.id, c.phone_wa, c.full_name, COALESCE(c.email,''), c.language, c.lead_score,
		       COALESCE(l.title,''), COALESCE(u.name,'')
		FROM viewings v
		JOIN contacts  c ON c.id = v.contact_id AND c.company_id = v.company_id
		LEFT JOIN listings l ON l.id = v.listing_id AND l.company_id = v.company_id
		LEFT JOIN users    u ON u.id = v.agent_id AND u.company_id = v.company_id
		WHERE v.company_id = $2 AND v.reminder_sent = false
		  AND v.status IN ('scheduled','confirmed')
		  AND v.scheduled_at BETWEEN NOW() AND $1
		ORDER BY v.scheduled_at ASC
	`
	rows, err := r.db.Query(ctx, q, cutoff, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var viewings []domain.Viewing
	for rows.Next() {
		var vw domain.Viewing
		var c domain.Contact
		if err := rows.Scan(
			&vw.ID, &vw.ListingID, &vw.ContactID, &vw.AgentID, &vw.LeadID,
			&vw.ScheduledAt, &vw.DurationMin, &vw.Status, &vw.Address, &vw.Notes,
			&vw.CheckedInAt, &vw.CheckedOutAt, &vw.ReminderSent,
			&vw.CreatedAt, &vw.UpdatedAt,
			&c.ID, &c.PhoneWA, &c.FullName, &c.Email, &c.Language, &c.LeadScore,
			&vw.ListingTitle, &vw.AgentName,
		); err != nil {
			return nil, err
		}
		vw.Contact = &c
		viewings = append(viewings, vw)
	}
	return viewings, nil
}

// ClaimReminder marks a viewing's reminder as sent and reports whether this call was the
// one that did it. Only the claimant sends the reminder, so it goes out once even when
// several workers see the same due viewing.
func (r *ViewingRepo) ClaimReminder(ctx context.Context, id uuid.UUID) (bool, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return false, err
	}
	tag, err := r.db.Exec(ctx,
		`UPDATE viewings SET reminder_sent=true WHERE id=$1 AND company_id=$2 AND reminder_sent=false`, id, cid)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// MarkReminderSent sets reminder_sent = true for a viewing.
func (r *ViewingRepo) MarkReminderSent(ctx context.Context, id uuid.UUID) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `UPDATE viewings SET reminder_sent=true WHERE id=$1 AND company_id=$2`, id, cid)
	return err
}
