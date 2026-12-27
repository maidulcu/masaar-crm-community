package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/maidulcu/masaar-crm/internal/tenant"
)

// A lead counts as contacted when someone at the company reaches the person: a WhatsApp
// message or email sent by a user, a completed call or meeting, a completed viewing.
// Inbound messages, out-of-hours auto-replies and broadcasts do not count, so
// first_contacted_at stays an honest response time and last_contacted_at finds leads that
// nobody is working on.
//
// updated_at is left alone on purpose: reports date a conversion by a won lead's updated_at,
// and writing to a past client must not move that sale into the current month.
const setContacted = `UPDATE leads SET last_contacted_at = NOW(), first_contacted_at = COALESCE(first_contacted_at, NOW())`

// execer is a pool or a transaction.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// touchLead records a contact on one lead.
func touchLead(ctx context.Context, db execer, companyID, leadID uuid.UUID) error {
	_, err := db.Exec(ctx, setContacted+` WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL`, leadID, companyID)
	return err
}

// touchContactLead records a contact on a person's newest lead, the one their WhatsApp
// timeline belongs to. A person without a lead is not an error.
func touchContactLead(ctx context.Context, db execer, companyID, contactID uuid.UUID) error {
	_, err := db.Exec(ctx, setContacted+` WHERE id = (
		SELECT id FROM leads WHERE contact_id = $1 AND company_id = $2 AND deleted_at IS NULL
		ORDER BY created_at DESC, id DESC LIMIT 1)`, contactID, companyID)
	return err
}

// touchEmailLead records a contact on the newest lead of whoever has this email address.
func touchEmailLead(ctx context.Context, db execer, companyID uuid.UUID, email string) error {
	_, err := db.Exec(ctx, setContacted+` WHERE id = (
		SELECT l.id FROM leads l JOIN contacts c ON c.id = l.contact_id AND c.company_id = l.company_id
		WHERE l.company_id = $2 AND l.deleted_at IS NULL AND $1 <> '' AND LOWER(c.email) = LOWER($1)
		ORDER BY l.created_at DESC, l.id DESC LIMIT 1)`, email, companyID)
	return err
}

// TouchLastContacted records that the company contacted this lead now.
func (r *LeadRepo) TouchLastContacted(ctx context.Context, id uuid.UUID) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	return touchLead(ctx, r.db, cid, id)
}
