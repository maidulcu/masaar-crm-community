package handler

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/maidulcu/masaar-crm/internal/domain"
	"github.com/maidulcu/masaar-crm/internal/repo"
	"github.com/maidulcu/masaar-crm/internal/whatsapp"
)

// AuditWAAccount is the audit entity type of a WhatsApp account.
const AuditWAAccount = "whatsapp_account"

// waOnboarder is the part of Meta's Graph API the connect flow uses.
type waOnboarder interface {
	ExchangeCode(ctx context.Context, code string) (string, error)
	Subscribe(ctx context.Context, wabaID, token string) error
	Unsubscribe(ctx context.Context, wabaID, token string) error
	Register(ctx context.Context, phoneNumberID, token, pin string) error
	Numbers(ctx context.Context, wabaID, token string) ([]whatsapp.PhoneNumber, error)
}

// secretSealer seals and opens the companies' WhatsApp tokens.
type secretSealer interface {
	Seal(plain string) (string, error)
	Open(sealed string) (string, error)
}

// WhatsAppAccountsHandler lets a company connect its own WhatsApp number through Meta's
// Embedded Signup, see its numbers and disconnect them.
type WhatsAppAccountsHandler struct {
	accounts *repo.WAAccountRepo
	meta     waOnboarder // nil: Embedded Signup is off
	box      secretSealer
	audit    *repo.AuditLogRepo
	signup   WASignupConfig
}

// WASignupConfig is what the browser needs to start Embedded Signup.
type WASignupConfig struct {
	Enabled    bool   `json:"enabled"`
	AppID      string `json:"app_id,omitempty"`
	ConfigID   string `json:"config_id,omitempty"`
	APIVersion string `json:"api_version,omitempty"`
}

func NewWhatsAppAccountsHandler(accounts *repo.WAAccountRepo, meta waOnboarder, box secretSealer, audit *repo.AuditLogRepo, signup WASignupConfig) *WhatsAppAccountsHandler {
	if meta == nil || box == nil {
		signup = WASignupConfig{}
	}
	return &WhatsAppAccountsHandler{accounts: accounts, meta: meta, box: box, audit: audit, signup: signup}
}

// WhatsAppSettings is the company's WhatsApp connection state.
type WhatsAppSettings struct {
	Signup   WASignupConfig     `json:"embedded_signup"`
	Accounts []domain.WAAccount `json:"accounts"`
}

// Get returns the company's WhatsApp numbers and the Embedded Signup settings.
// @Summary WhatsApp connection settings
// @Description The company's WhatsApp numbers and, when the deployment offers it, what the browser needs to start Meta's Embedded Signup. Tokens are never returned.
// @Tags WhatsApp
// @Produce json
// @Success 200 {object} WhatsAppSettings
// @Router /settings/whatsapp [get]
// @Security Bearer
func (h *WhatsAppAccountsHandler) Get(c *fiber.Ctx) error {
	accounts, err := h.accounts.List(c.Context())
	if err != nil {
		return serverError(c, err)
	}
	if accounts == nil {
		accounts = []domain.WAAccount{}
	}
	return c.JSON(WhatsAppSettings{Signup: h.signup, Accounts: accounts})
}

// ConnectWhatsAppRequest is what the browser reports when Embedded Signup finishes.
type ConnectWhatsAppRequest struct {
	Code          string `json:"code"`            // from FB.login, valid for a few minutes
	WABAID        string `json:"waba_id"`         // Messaging account ID from the session event
	PhoneNumberID string `json:"phone_number_id"` // empty for coexistence when the account has one number
	BusinessID    string `json:"business_id"`
	Coexistence   bool   `json:"coexistence"` // the number stays in the WhatsApp Business app
}

var metaIDPattern = regexp.MustCompile(`^[0-9]{1,32}$`)

func (r *ConnectWhatsAppRequest) validate() error {
	r.Code = strings.TrimSpace(r.Code)
	if r.Code == "" || len(r.Code) > 2048 {
		return errors.New("code is required")
	}
	if !metaIDPattern.MatchString(r.WABAID) {
		return errors.New("waba_id must be Meta's numeric ID")
	}
	if r.PhoneNumberID != "" && !metaIDPattern.MatchString(r.PhoneNumberID) {
		return errors.New("phone_number_id must be Meta's numeric ID")
	}
	if r.BusinessID != "" && !metaIDPattern.MatchString(r.BusinessID) {
		return errors.New("business_id must be Meta's numeric ID")
	}
	if r.PhoneNumberID == "" && !r.Coexistence {
		return errors.New("phone_number_id is required")
	}
	return nil
}

// Connect finishes Embedded Signup: it exchanges the code for the business's token, checks the
// number belongs to the Messaging account, subscribes to its webhooks, registers the number
// (unless it stays in the WhatsApp Business app) and stores the account. The company pays Meta
// directly for its messages.
// @Summary Connect a WhatsApp number (Embedded Signup)
// @Description Finishes Meta's Embedded Signup for the caller's company. Send the code from FB.login and the IDs from the WA_EMBEDDED_SIGNUP session event within a few minutes. Admins only.
// @Tags WhatsApp
// @Accept json
// @Produce json
// @Param request body ConnectWhatsAppRequest true "Embedded Signup result"
// @Success 201 {object} domain.WAAccount
// @Failure 400 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Failure 422 {object} map[string]string
// @Failure 502 {object} map[string]string
// @Failure 503 {object} map[string]string
// @Router /settings/whatsapp/embedded-signup [post]
// @Security Bearer
func (h *WhatsAppAccountsHandler) Connect(c *fiber.Ctx) error {
	if !h.signup.Enabled {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "connecting your own WhatsApp number is not enabled on this server"})
	}
	var req ConnectWhatsAppRequest
	if err := c.BodyParser(&req); err != nil {
		return badRequest(c, err)
	}
	if err := req.validate(); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	ctx := c.Context()

	token, err := h.meta.ExchangeCode(ctx, req.Code)
	if err != nil {
		return metaFailed(c, "Meta did not accept the sign-up code; please connect again", err)
	}
	// The IDs come from the browser: only trust a number Meta lists on the account the token
	// can see.
	numbers, err := h.meta.Numbers(ctx, req.WABAID, token)
	if err != nil {
		return metaFailed(c, "could not read the WhatsApp account from Meta", err)
	}
	number, err := pickNumber(numbers, req.PhoneNumberID)
	if err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.meta.Subscribe(ctx, req.WABAID, token); err != nil {
		return metaFailed(c, "could not subscribe to the WhatsApp account's messages", err)
	}
	pin := ""
	if !req.Coexistence {
		if pin, err = randomPIN(); err != nil {
			return serverError(c, err)
		}
		if err := h.meta.Register(ctx, number.ID, token, pin); err != nil {
			return metaFailed(c, "Meta could not register the number for the API", err)
		}
	}

	tokenEnc, err := h.box.Seal(token)
	if err != nil {
		return serverError(c, err)
	}
	pinEnc := ""
	if pin != "" {
		if pinEnc, err = h.box.Seal(pin); err != nil {
			return serverError(c, err)
		}
	}
	a := &domain.WAAccount{
		PhoneNumberID: number.ID,
		WABAID:        req.WABAID,
		BusinessID:    req.BusinessID,
		PhoneE164:     e164(number.DisplayPhoneNumber),
		DisplayName:   number.VerifiedName,
		Coexistence:   req.Coexistence,
		LinkedBy:      actorUserID(c),
	}
	if err := h.accounts.SaveConnected(ctx, a, tokenEnc, pinEnc); err != nil {
		if errors.Is(err, repo.ErrWANumberTaken) {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": err.Error()})
		}
		return serverError(c, err)
	}
	if _, err := h.accounts.LinkThreads(ctx, a.ID); err != nil {
		safeMsg("whatsapp: link threads to new account", err)
	}
	auditWrite(c, h.audit, repo.AuditCreate, AuditWAAccount, a.ID, fiber.Map{
		"phone": a.PhoneE164, "waba_id": a.WABAID, "coexistence": a.Coexistence,
	})
	return c.Status(fiber.StatusCreated).JSON(a)
}

// Disconnect forgets a number's token. Conversations stay; sending from the number stops until
// it is connected again.
// @Summary Disconnect a WhatsApp number
// @Description Drops the stored token of a number the company connected and stops its webhooks. Conversation history is kept. Admins only.
// @Tags WhatsApp
// @Produce json
// @Param id path string true "WhatsApp account ID"
// @Success 200 {object} domain.WAAccount
// @Failure 404 {object} map[string]string
// @Router /settings/whatsapp/accounts/{id}/disconnect [post]
// @Security Bearer
func (h *WhatsAppAccountsHandler) Disconnect(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid id"})
	}
	ctx := c.Context()
	a, sealed, err := h.accounts.Disconnect(ctx, id, "disconnected in Masaar")
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "not found"})
	}
	if err != nil {
		return serverError(c, err)
	}
	// Stop Meta's webhooks for the account unless another of the company's numbers still uses it.
	if sealed != "" && a.WABAID != "" && h.meta != nil && h.box != nil && !h.wabaStillUsed(ctx, a) {
		if token, err := h.box.Open(sealed); err == nil {
			if err := h.meta.Unsubscribe(ctx, a.WABAID, token); err != nil {
				safeMsg("whatsapp: unsubscribe after disconnect", err)
			}
		}
	}
	auditWrite(c, h.audit, repo.AuditUpdate, AuditWAAccount, a.ID, fiber.Map{"status": a.Status})
	return c.JSON(a)
}

func (h *WhatsAppAccountsHandler) wabaStillUsed(ctx context.Context, gone *domain.WAAccount) bool {
	all, err := h.accounts.List(ctx)
	if err != nil {
		return true // when unsure, keep the subscription
	}
	for _, a := range all {
		if a.ID != gone.ID && a.OwnToken && a.WABAID == gone.WABAID {
			return true
		}
	}
	return false
}

func pickNumber(numbers []whatsapp.PhoneNumber, want string) (*whatsapp.PhoneNumber, error) {
	if want == "" {
		if len(numbers) == 1 {
			return &numbers[0], nil
		}
		return nil, fmt.Errorf("the WhatsApp account has %d numbers; choose one and connect again", len(numbers))
	}
	for i := range numbers {
		if numbers[i].ID == want {
			return &numbers[i], nil
		}
	}
	return nil, errors.New("that number is not on the WhatsApp account you signed up with")
}

// metaFailed reports a failed Graph API call without echoing Meta's message.
func metaFailed(c *fiber.Ctx, msg string, err error) error {
	return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": safeMsg(msg, err)})
}

// randomPIN returns the 6-digit two-step verification PIN set when registering a number.
func randomPIN() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// e164 turns Meta's display form ("+971 50 123 4567") into +971501234567.
func e164(display string) string {
	var b strings.Builder
	for _, r := range display {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "+" + b.String()
}
