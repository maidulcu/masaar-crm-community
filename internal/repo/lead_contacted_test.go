package repo

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/maidulcu/masaar-crm/internal/domain"
)

type contactTimes struct {
	first, last *time.Time
	updated     time.Time
}

func (e *testEnv) contactTimes(t *testing.T, lead uuid.UUID) contactTimes {
	t.Helper()
	var ct contactTimes
	if err := e.pool.QueryRow(context.Background(),
		`SELECT first_contacted_at, last_contacted_at, updated_at FROM leads WHERE id = $1`, lead).Scan(&ct.first, &ct.last, &ct.updated); err != nil {
		t.Fatal(err)
	}
	return ct
}

// Every way of reaching a lead marks it contacted; everything else leaves it alone.
func TestLeadContactedByEachChannel(t *testing.T) {
	e := setup(t)
	comms, tasks, emails, viewings := NewCommunicationHistoryRepo(e.pool), NewTaskRepo(e.pool), NewEmailRepository(e.pool), NewViewingRepo(e.pool)

	whatsapp := func(direction string) func(*testing.T, *domain.Lead) {
		return func(t *testing.T, l *domain.Lead) {
			if _, err := comms.LogWhatsApp(e.a.ctx, l.ContactID, &domain.CommunicationHistory{
				CommunicationType: domain.CommWhatsAppOutbound, Direction: direction, Body: "hi", Status: "sent"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	task := func(typ, related, status string) func(*testing.T, *domain.Lead) {
		return func(t *testing.T, l *domain.Lead) {
			id := l.ID
			if related == "contact" {
				id = l.ContactID
			}
			tk := &domain.Task{Title: "x", Type: typ, Priority: "normal", RelatedType: &related, RelatedID: &id}
			if err := tasks.Create(e.a.ctx, tk); err != nil {
				t.Fatal(err)
			}
			if err := tasks.SetStatus(e.a.ctx, tk.ID, status); err != nil {
				t.Fatal(err)
			}
		}
	}
	mail := func(status domain.EmailStatus) func(*testing.T, *domain.Lead) {
		return func(t *testing.T, l *domain.Lead) {
			addr := l.ContactID.String() + "@test.local"
			must(t, e.pool, `UPDATE contacts SET email = $1 WHERE id = $2`, addr, l.ContactID)
			m := &domain.EmailHistory{ToEmail: strings.ToUpper(addr), Subject: "s", Status: domain.EmailPending}
			if err := emails.Create(e.a.ctx, m); err != nil {
				t.Fatal(err)
			}
			if err := emails.UpdateStatus(e.a.ctx, m.ID, status, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	viewing := func(withLead bool, status domain.ViewingStatus) func(*testing.T, *domain.Lead) {
		return func(t *testing.T, l *domain.Lead) {
			v := &domain.Viewing{ContactID: l.ContactID, AgentID: &e.a.user, ScheduledAt: time.Now()}
			if withLead {
				v.LeadID = &l.ID
			}
			if err := viewings.Create(e.a.ctx, v); err != nil {
				t.Fatal(err)
			}
			if err := viewings.UpdateStatus(e.a.ctx, v.ID, status); err != nil {
				t.Fatal(err)
			}
		}
	}

	for name, tc := range map[string]struct {
		do   func(*testing.T, *domain.Lead)
		want bool
	}{
		"whatsapp sent":          {whatsapp("outbound"), true},
		"whatsapp received":      {whatsapp("inbound"), false},
		"email sent":             {mail(domain.EmailSent), true},
		"email failed":           {mail(domain.EmailFailed), false},
		"call done":              {task("call", "lead", "done"), true},
		"meeting with contact":   {task("meeting", "contact", "done"), true},
		"call cancelled":         {task("call", "lead", "cancelled"), false},
		"todo done":              {task("todo", "lead", "done"), false},
		"viewing completed":      {viewing(true, domain.ViewingCompleted), true},
		"viewing without a lead": {viewing(false, domain.ViewingCompleted), true},
		"viewing no-show":        {viewing(true, domain.ViewingNoShow), false},
	} {
		t.Run(name, func(t *testing.T) {
			l := e.lead(t, e.a, e.contact(t, e.a, testPhone("97150")).ID)
			before := e.contactTimes(t, l.ID)
			tc.do(t, l)
			got := e.contactTimes(t, l.ID)
			if (got.first != nil) != tc.want || (got.last != nil) != tc.want {
				t.Fatalf("first=%v last=%v, want contacted=%v", got.first, got.last, tc.want)
			}
			if !got.updated.Equal(before.updated) {
				t.Error("a contact changed updated_at, which dates conversions in reports")
			}
		})
	}
}

func TestLeadContactedKeepsFirstAndTenant(t *testing.T) {
	e := setup(t)
	leads := NewLeadRepo(e.pool)
	ct := e.contact(t, e.a, testPhone("97151"))
	older, newest := e.lead(t, e.a, ct.ID), e.lead(t, e.a, ct.ID)
	must(t, e.pool, `UPDATE leads SET created_at = NOW() - INTERVAL '9 days' WHERE id = $1`, older.ID)

	if err := leads.TouchLastContacted(e.b.ctx, newest.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.contactTimes(t, newest.ID); got.last != nil {
		t.Fatal("company B marked A's lead as contacted")
	}

	past := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	must(t, e.pool, `UPDATE leads SET first_contacted_at = $2, last_contacted_at = $2 WHERE id = $1`, newest.ID, past)
	if _, err := NewCommunicationHistoryRepo(e.pool).LogWhatsApp(e.a.ctx, ct.ID, &domain.CommunicationHistory{
		CommunicationType: domain.CommWhatsAppOutbound, Direction: "outbound", Status: "sent"}); err != nil {
		t.Fatal(err)
	}
	got := e.contactTimes(t, newest.ID)
	if !got.first.Equal(past) || !got.last.After(past) {
		t.Fatalf("first=%v last=%v, want first kept at %v and last moved", got.first, got.last, past)
	}
	if e.contactTimes(t, older.ID).last != nil {
		t.Error("the contact's older lead was marked too")
	}
}

// The migration's backfill rebuilds both dates from recorded history.
func TestMigration0089Backfill(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	file, err := os.ReadFile("../../migrations/0089_lead_first_contacted.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(file), "-- +goose Down")
	backfill := up[strings.Index(up, "WITH contact_events"):]

	day := func(n int) time.Time { return time.Now().UTC().Truncate(time.Second).AddDate(0, 0, n-30) }
	ct := e.contact(t, e.a, testPhone("97152"))
	must(t, e.pool, `UPDATE contacts SET email = 'Buyer.0089@test.local' WHERE id = $1`, ct.ID)
	l, untouched := e.lead(t, e.a, ct.ID), e.lead(t, e.a, e.contact(t, e.a, testPhone("97153")).ID)
	must(t, e.pool, `UPDATE leads SET created_at = $2 WHERE id = $1`, l.ID, day(5))
	comm := func(direction string, at time.Time) {
		must(t, e.pool, `INSERT INTO communication_history (lead_id, contact_id, company_id, communication_type, direction, created_at)
			VALUES ($1,$2,$3,'whatsapp',$4,$5::timestamptz)`, l.ID, ct.ID, e.a.id, direction, at)
	}
	comm("outbound", day(1)) // before this lead existed
	comm("inbound", day(6))
	comm("outbound", day(8))
	must(t, e.pool, `INSERT INTO email_history (company_id, from_email, to_email, subject, status, created_at)
		VALUES ($1,'a@test.local','buyer.0089@test.local','s','sent',$2::timestamptz)`, e.a.id, day(7))
	must(t, e.pool, `INSERT INTO tasks (company_id, title, type, status, related_type, related_id, completed_at)
		VALUES ($1,'t','call','done','lead',$2,$3)`, e.a.id, l.ID, day(12))

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, backfill); err != nil {
		t.Fatal(err)
	}
	var first, last, none *time.Time
	if err := tx.QueryRow(ctx, `SELECT first_contacted_at, last_contacted_at FROM leads WHERE id = $1`, l.ID).Scan(&first, &last); err != nil {
		t.Fatal(err)
	}
	if first == nil || last == nil || !first.Equal(day(7)) || !last.Equal(day(12)) {
		t.Errorf("first=%v last=%v, want %v and %v", first, last, day(7), day(12))
	}
	if err := tx.QueryRow(ctx, `SELECT last_contacted_at FROM leads WHERE id = $1`, untouched.ID).Scan(&none); err != nil || none != nil {
		t.Errorf("lead without history: %v, %v", none, err)
	}
}
