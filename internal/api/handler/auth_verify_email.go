package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/maidulcu/masaar-crm/internal/domain"
)

const (
	// emailVerifyTTL is how long a verification link works.
	emailVerifyTTL = 24 * time.Hour
	// verifyResendPerHour caps verification mail to one address, so the resend endpoint cannot
	// flood an inbox.
	verifyResendPerHour = 3
)

func emailVerifyKey(token string) string { return "verify_email:" + token }

// sendVerificationEmail stores a one-time token for the user and mails them the link. Failures
// are logged: the user can ask for a new link.
func (h *AuthHandler) sendVerificationEmail(ctx context.Context, user *domain.User) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		log.Printf("verify email: token: %v", err)
		return
	}
	token := hex.EncodeToString(raw)
	if err := h.redis.Set(ctx, emailVerifyKey(token), user.ID.String(), emailVerifyTTL).Err(); err != nil {
		log.Printf("verify email: store token: %v", err)
		return
	}
	link := fmt.Sprintf("%s/verify-email?token=%s", h.config.AppURL, token)

	if h.email == nil || !h.email.IsConfigured() {
		// Development fallback only: never print a sign-in credential in production logs.
		if !h.config.IsProduction() {
			fmt.Printf("[DEV] email verification link for %s: %s\n", user.Email, link)
		} else {
			log.Printf("verify email: no email provider configured; %s cannot confirm their address", user.ID)
		}
		return
	}
	msg := &domain.EmailHistory{
		ToEmail: user.Email,
		Subject: "Confirm your email for Masaar CRM",
		Body: fmt.Sprintf(
			"Hello %s,\n\nConfirm your email address to start using Masaar CRM (the link works for 24 hours):\n\n%s\n\n"+
				"If you did not sign up, ignore this email.\n\n"+
				"أكّد بريدك الإلكتروني لبدء استخدام مسار CRM (الرابط صالح لمدة 24 ساعة):\n%s\n",
			user.Name, link, link),
		RelatedTo: "email_verification",
	}
	go func() {
		if err := h.email.Send(msg); err != nil {
			log.Printf("verify email: send: %v", err)
		}
	}()
}

// VerifyEmail godoc
// @Summary      Confirm email address
// @Description  Consumes the one-time token from the verification email, marks the address as confirmed and signs the user in (same response as login).
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      object{token=string}  true  "Token from the verification link"
// @Success      200   {object}  object{access_token=string,expires_in=int,user=object,company=object}
// @Failure      400   {object}  object{error=string}
// @Failure      401   {object}  object{error=string}
// @Router       /auth/verify-email [post]
func (h *AuthHandler) VerifyEmail(c *fiber.Ctx) error {
	var body struct {
		Token string `json:"token"`
	}
	if err := c.BodyParser(&body); err != nil || body.Token == "" || len(body.Token) > 128 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "token required"})
	}
	// Fetch-and-delete: a link can be used once, even under concurrent requests.
	idStr, err := h.redis.GetDel(context.Background(), emailVerifyKey(body.Token)).Result()
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid or expired link"})
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid or expired link"})
	}
	user, err := h.users.FindByID(c.Context(), id)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid or expired link"})
	}
	if !user.IsActive {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "account is deactivated"})
	}
	if err := h.users.MarkEmailVerified(c.Context(), user.ID); err != nil {
		return serverError(c, err)
	}
	if pending, err := h.twoFactorGate(c, user, "email_verification"); pending || err != nil {
		return err
	}
	return h.completeLogin(c, user, nil)
}

// ResendVerification godoc
// @Summary      Send a new verification email
// @Description  Mails a new confirmation link to an account that has not confirmed its email yet. Always answers the same way, whether or not the address is registered.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      object{email=string}  true  "Email address used at sign-up"
// @Success      200   {object}  object{message=string}
// @Failure      400   {object}  object{error=string}
// @Router       /auth/verify-email/resend [post]
func (h *AuthHandler) ResendVerification(c *fiber.Ctx) error {
	var body struct {
		Email string `json:"email"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request"})
	}
	addr := strings.ToLower(strings.TrimSpace(body.Email))
	if addr == "" || len(addr) > 254 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "email is required"})
	}
	if _, err := mail.ParseAddress(addr); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid email format"})
	}

	const msg = "If that address is waiting for confirmation, a new link has been sent"
	ctx := context.Background()
	if ok, err := allowRate(ctx, h.redis, "verify_resend:"+addr, verifyResendPerHour, time.Hour); err != nil || !ok {
		return c.JSON(fiber.Map{"message": msg})
	}
	user, err := h.users.FindByEmail(c.Context(), addr)
	if err != nil || !user.IsActive {
		return c.JSON(fiber.Map{"message": msg})
	}
	if verified, err := h.users.EmailVerified(c.Context(), user.ID); err != nil || verified {
		return c.JSON(fiber.Map{"message": msg})
	}
	h.sendVerificationEmail(ctx, user)
	return c.JSON(fiber.Map{"message": msg})
}
