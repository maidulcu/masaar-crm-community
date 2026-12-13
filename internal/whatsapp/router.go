package whatsapp

import (
	"context"
	"errors"
	"log"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/maidulcu/masaar-crm/internal/tenant"
)

// Credentials looks up the numbers companies connected themselves. Tokens come back sealed.
type Credentials interface {
	// SenderCredentials returns the number and sealed token for the company in ctx;
	// pgx.ErrNoRows when it has none (for that number).
	SenderCredentials(ctx context.Context, phoneNumberID string) (string, string, error)
	// HasOwnNumber reports whether the company in ctx ever connected a number itself.
	HasOwnNumber(ctx context.Context) (bool, error)
}

// Opener decrypts sealed tokens.
type Opener interface {
	Open(sealed string) (string, error)
}

// Router picks the sender for a company. A company that connected its own number (Embedded
// Signup) sends from it. Otherwise the deployment-wide number from the environment is used:
// for every company when Shared is true (single-company and older multi-company deployments),
// or only for DeploymentCompany when it is false (hosted, where each company brings its own).
type Router struct {
	Deployment        *Sender
	DeploymentCompany uuid.UUID
	Shared            bool
	Accounts          Credentials // nil: only the deployment number is used
	Tokens            Opener
}

// Fixed returns a router that always uses one sender, for tests and single-number setups.
func Fixed(s *Sender) *Router { return &Router{Deployment: s, Shared: true} }

// For returns the sender for the company in ctx. phoneNumberID is the number a conversation is
// on (a thread's wa_account_id); empty means the company's default number. The result is never
// nil; check IsConfigured, which is false when the company has no number to send from.
func (r *Router) For(ctx context.Context, phoneNumberID string) *Sender {
	none := &Sender{config: &SenderConfig{}}
	if r == nil {
		return none
	}
	if r.Accounts != nil && r.Tokens != nil {
		pnid, sealed, err := r.Accounts.SenderCredentials(ctx, phoneNumberID)
		switch {
		case err == nil:
			tok, err := r.Tokens.Open(sealed)
			if err != nil {
				log.Printf("whatsapp: cannot open the token for number %s: %v", pnid, err)
				return none
			}
			return r.Deployment.ForNumber(pnid, tok)
		case !errors.Is(err, pgx.ErrNoRows):
			log.Printf("whatsapp: sender lookup: %v", err)
			return none
		}
		// A company that connected its own number never falls back to the shared one.
		if own, err := r.Accounts.HasOwnNumber(ctx); err != nil || own {
			return none
		}
	}
	if !r.deploymentAllowed(ctx, phoneNumberID) {
		return none
	}
	return r.Deployment
}

// Enabled reports whether any company could have a sender: true when the deployment number is
// configured or companies can connect their own.
func (r *Router) Enabled() bool {
	return r != nil && (r.Deployment.IsConfigured() || (r.Accounts != nil && r.Tokens != nil))
}

func (r *Router) deploymentAllowed(ctx context.Context, phoneNumberID string) bool {
	if !r.Deployment.IsConfigured() {
		return false
	}
	// A thread on another number (one that was disconnected) must not be answered from this one.
	if phoneNumberID != "" && phoneNumberID != r.Deployment.config.PhoneNumberID {
		return false
	}
	if r.Shared {
		return true
	}
	cid, err := tenant.From(ctx)
	return err == nil && cid == r.DeploymentCompany
}
