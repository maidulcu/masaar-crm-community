package handler

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/maidulcu/masaar-crm/internal/domain"
	"github.com/maidulcu/masaar-crm/internal/repo"
	"github.com/maidulcu/masaar-crm/internal/webhook"
)

type WebhookSubHandler struct {
	webhooks   *repo.WebhookRepo
	dispatcher *webhook.Dispatcher
	audit      actorAuditLogger
}

func NewWebhookSubHandler(webhooks *repo.WebhookRepo, dispatcher *webhook.Dispatcher) *WebhookSubHandler {
	return &WebhookSubHandler{webhooks: webhooks, dispatcher: dispatcher}
}

// UseAudit records subscription changes in the audit log.
func (h *WebhookSubHandler) UseAudit(a actorAuditLogger) *WebhookSubHandler {
	h.audit = a
	return h
}

// canManageWebhooks: admins, and API keys (the router already checked webhooks:manage).
func canManageWebhooks(c *fiber.Ctx) bool {
	if c.Locals("api_key_id") != nil {
		return true
	}
	role, _ := c.Locals("role").(domain.Role)
	return role == domain.RoleAdmin
}

type WebhookSubCreateRequest struct {
	Name   string        `json:"name"`
	URL    string        `json:"url"`
	Events webhookEvents `json:"events" swaggertype:"string"` // "lead.created,lead.stage_changed" or ["lead.created", …]
}

// webhookEvents reads the event list as a comma-separated string (the documented form) or as
// a JSON array (what the web app and responses use); before, an array was a 400.
type webhookEvents string

func (e *webhookEvents) UnmarshalJSON(b []byte) error {
	var list []string
	if err := json.Unmarshal(b, &list); err == nil {
		*e = webhookEvents(strings.Join(list, ","))
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*e = webhookEvents(s)
	return nil
}

// checkWebhookURL accepts an absolute https URL with a host and no credentials, up to 2048
// characters. Where it may point (no internal addresses) is enforced when it is called.
func checkWebhookURL(raw string) string {
	if len(raw) > 2048 {
		return "url is too long (max 2048 characters)"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "webhook url must be an absolute https:// URL"
	}
	if u.User != nil {
		return "webhook url must not contain credentials"
	}
	return ""
}

// normalizeWebhookEvents checks a comma-separated event list against the known events; empty
// means all events.
func normalizeWebhookEvents(s string) (string, string) {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		if !webhook.KnownEvent(e) {
			return "", "unknown event: " + e
		}
		out = append(out, e)
	}
	if len(out) > 20 {
		return "", "too many events"
	}
	return strings.Join(out, ","), ""
}

type WebhookSubResponse struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	URL          string    `json:"url"`
	Events       []string  `json:"events"`
	Active       bool      `json:"active"`
	Secret       string    `json:"secret,omitempty"` // only on creation
	FailureCount int       `json:"failure_count"`
	CreatedAt    string    `json:"created_at"`
	LastFiredAt  *string   `json:"last_fired_at"`
}

// ListWebhooks lists webhook subscriptions for the company
// @Summary List webhook subscriptions
// @Tags Settings
// @Produce json
// @Success 200 {array} WebhookSubResponse
// @Security Bearer
// @Router /api/v1/settings/webhooks [get]
func (h *WebhookSubHandler) List(c *fiber.Ctx) error {
	companyID := c.Locals("company_id").(string)
	compID, err := uuid.Parse(companyID)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid company id"})
	}

	subs, err := h.webhooks.List(c.Context(), compID)
	if err != nil {
		return serverError(c, err)
	}

	var out []WebhookSubResponse
	for _, s := range subs {
		r := WebhookSubResponse{
			ID:           s.ID,
			Name:         s.Name,
			URL:          s.URL,
			Events:       s.Events,
			Active:       s.Active,
			FailureCount: s.FailureCount,
			CreatedAt:    s.CreatedAt.Format("2006-01-02T15:04:05Z"),
		}
		if s.LastFiredAt != nil {
			t := s.LastFiredAt.Format("2006-01-02T15:04:05Z")
			r.LastFiredAt = &t
		}
		out = append(out, r)
	}
	return c.JSON(out)
}

// CreateWebhook registers a new webhook subscription
// @Summary Register webhook
// @Tags Settings
// @Accept json
// @Produce json
// @Param request body WebhookSubCreateRequest true "Webhook config"
// @Success 201 {object} WebhookSubResponse
// @Security Bearer
// @Router /api/v1/settings/webhooks [post]
func (h *WebhookSubHandler) Create(c *fiber.Ctx) error {
	if !canManageWebhooks(c) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "only admins can register webhooks"})
	}

	companyID := c.Locals("company_id").(string)
	compID, err := uuid.Parse(companyID)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid company id"})
	}

	var req WebhookSubCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request"})
	}
	req.Name, req.URL = strings.TrimSpace(req.Name), strings.TrimSpace(req.URL)
	if req.Name == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name is required"})
	}
	if utf8.RuneCountInString(req.Name) > 100 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name is too long (max 100 characters)"})
	}
	if req.URL == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "url is required"})
	}
	if msg := checkWebhookURL(req.URL); msg != "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": msg})
	}
	events, msg := normalizeWebhookEvents(string(req.Events))
	if msg != "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": msg})
	}
	req.Events = webhookEvents(events)

	secret, err := webhook.GenerateSecret()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to generate secret"})
	}

	sub, err := h.webhooks.Create(c.Context(), compID, req.Name, req.URL, string(req.Events), secret)
	if err != nil {
		return serverError(c, err)
	}
	auditWrite(c, h.audit, repo.AuditCreate, repo.AuditWebhook, sub.ID, fiber.Map{"name": sub.Name, "url": sub.URL, "events": sub.Events})

	return c.Status(fiber.StatusCreated).JSON(WebhookSubResponse{
		ID:        sub.ID,
		Name:      sub.Name,
		URL:       sub.URL,
		Events:    sub.Events,
		Active:    sub.Active,
		Secret:    secret, // shown once — "whsec_…", verify the webhook-signature header (Standard Webhooks)
		CreatedAt: sub.CreatedAt.Format("2006-01-02T15:04:05Z"),
	})
}

// DeleteWebhook removes a webhook subscription
// @Summary Delete webhook
// @Tags Settings
// @Param id path string true "Subscription ID"
// @Success 204
// @Security Bearer
// @Router /api/v1/settings/webhooks/{id} [delete]
func (h *WebhookSubHandler) Delete(c *fiber.Ctx) error {
	if !canManageWebhooks(c) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "only admins can delete webhooks"})
	}

	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid id"})
	}

	if err := h.webhooks.Delete(c.Context(), id); err != nil {
		return serverError(c, err)
	}
	auditWrite(c, h.audit, repo.AuditDelete, repo.AuditWebhook, id, nil)
	return c.SendStatus(fiber.StatusNoContent)
}

// TestWebhook sends a test ping to one subscription, whatever events it listens for
// @Summary Send test webhook
// @Tags Settings
// @Param id path string true "Subscription ID"
// @Success 200 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Security Bearer
// @Router /api/v1/settings/webhooks/{id}/test [post]
func (h *WebhookSubHandler) Test(c *fiber.Ctx) error {
	role, _ := c.Locals("role").(domain.Role)
	if role != domain.RoleAdmin {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "only admins can test webhooks"})
	}

	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid webhook id"})
	}

	err = h.dispatcher.DispatchTo(c.Context(), id, webhook.EventTest, fiber.Map{
		"message": "This is a test event from Masaar CRM",
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "webhook not found"})
	}
	if err != nil {
		return serverError(c, err)
	}

	return c.JSON(fiber.Map{"message": "test event dispatched"})
}
