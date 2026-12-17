package handler

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/maidulcu/masaar-crm/internal/api/middleware"
	"github.com/maidulcu/masaar-crm/internal/config"
	"github.com/maidulcu/masaar-crm/internal/domain"
	"github.com/maidulcu/masaar-crm/internal/email"
	"github.com/maidulcu/masaar-crm/internal/repo"
	"github.com/maidulcu/masaar-crm/internal/safehttp"
	"github.com/maidulcu/masaar-crm/internal/session"
	"github.com/maidulcu/masaar-crm/internal/sms"
	"github.com/maidulcu/masaar-crm/internal/totp"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

// dummyPasswordHash is compared against when a login names an unknown email (timing parity).
var dummyPasswordHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-real-password"), bcrypt.DefaultCost)

func validatePasswordStrength(p string) string {
	if len(p) < 8 {
		return "password must be at least 8 characters"
	}
	if len(p) > maxPasswordBytes {
		return "password must be at most 72 bytes"
	}
	var hasUpper, hasDigit bool
	for _, r := range p {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}
	if !hasUpper {
		return "password must contain at least one uppercase letter"
	}
	if !hasDigit {
		return "password must contain at least one digit"
	}
	return ""
}

// forgotPasswordPerHour caps reset emails per address.
const forgotPasswordPerHour = 5

type AuthHandler struct {
	users       *repo.UserRepo
	companyRepo *repo.CompanyRepo
	redis       *redis.Client
	config      *config.Config
	audit       *repo.AuditLogRepo
	email       *email.Service
	sms         *sms.Client
	twoFactor   *repo.TwoFactorRepo // optional
	totpBox     *totp.Box
}

func NewAuthHandler(users *repo.UserRepo, companyRepo *repo.CompanyRepo, rdb *redis.Client, cfg *config.Config, audit *repo.AuditLogRepo, emailSvc *email.Service, smsClient *sms.Client) *AuthHandler {
	return &AuthHandler{users: users, companyRepo: companyRepo, redis: rdb, config: cfg, audit: audit, email: emailSvc, sms: smsClient}
}

// Login godoc
// @Summary      Login
// @Description  Authenticate with email and password. Returns JWT access + refresh tokens.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      object{email=string,password=string}  true  "Credentials"
// @Success      200   {object}  object{access_token=string,refresh_token=string,expires_in=int,user=object}
// @Failure      400   {object}  object{error=string}
// @Failure      401   {object}  object{error=string}
// @Failure      403   {object}  object{error=string}  "email_not_verified: the address is not confirmed yet"
// @Failure      429   {object}  object{error=string}  "Too many login attempts"
// @Router       /auth/login [post]
func (h *AuthHandler) Login(c *fiber.Ctx) error {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request"})
	}

	// One canonical form so lockout counters cannot be sidestepped by changing case/whitespace.
	body.Email = strings.ToLower(strings.TrimSpace(body.Email))

	// Check lockout before touching the database
	ctx := context.Background()

	if h.loginLocked(ctx, body.Email, c.IP()) {
		return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
			"error": "account temporarily locked due to too many failed attempts; try again in 15 minutes",
		})
	}

	user, err := h.users.FindByEmail(c.Context(), body.Email)
	if err != nil {
		// Burn the same bcrypt time as a real check so response time does not reveal whether
		// the email is registered, and count the failure like any other.
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(body.Password))
		return h.loginFailed(c, ctx, body.Email)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(body.Password)); err != nil {
		return h.loginFailed(c, ctx, body.Email)
	}

	if !user.IsActive {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "account is deactivated"})
	}

	// Successful password check — clear the failure counter.
	h.clearLoginFailures(ctx, body.Email, c.IP())

	if pending, err := h.twoFactorGate(c, user, "password"); pending || err != nil {
		return err
	}
	return h.completeLogin(c, user, nil)
}

// completeLogin issues a session to a user who has passed every authentication step:
// it checks the company, creates the token pair, stores the refresh token and answers
// with the login response (plus any extra fields).
func (h *AuthHandler) completeLogin(c *fiber.Ctx, user *domain.User, extra fiber.Map) error {
	// A public sign-up that has not confirmed its email address gets no session.
	if verified, err := h.users.EmailVerified(c.Context(), user.ID); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal error"})
	} else if !verified {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error":  "email_not_verified",
			"detail": "confirm your email address with the link we sent, or ask for a new one",
		})
	}
	// Load company and check active/trial
	company, daysRemaining, cerr := h.loadCompany(c.Context(), user)
	if cerr != nil {
		return companyError(c, cerr)
	}

	access, refresh, err := h.generateTokenPair(user)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "token generation failed"})
	}

	// Store refresh token in Redis
	key := fmt.Sprintf("refresh:%s", refresh)
	ttl := time.Duration(h.config.JWTRefreshExpiryDays) * 24 * time.Hour
	if err := h.redis.Set(c.Context(), key, user.ID.String(), ttl).Err(); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "session error"})
	}

	h.audit.Log(c.Context(), user.ID, repo.AuditLogin, repo.AuditUser, user.ID, fiber.Map{
		"ip": c.IP(),
	})

	resp := fiber.Map{
		"access_token": access,
		"expires_in":   h.config.JWTAccessExpiryMin * 60,
		"user": fiber.Map{
			"id":        user.ID,
			"name":      user.Name,
			"email":     user.Email,
			"role":      user.Role,
			"lang_pref": user.LangPref,
			"phone":     user.Phone,
		},
	}
	if company != nil {
		resp["company"] = companyPayload(company, daysRemaining)
	}
	for k, v := range extra {
		resp[k] = v
	}
	return c.JSON(h.attachRefresh(c, resp, refresh))
}

// loginFailed counts a failed attempt and answers with the same response whether or not the
// email is registered (see recordLoginFailure).
func (h *AuthHandler) loginFailed(c *fiber.Ctx, ctx context.Context, email string) error {
	if h.recordLoginFailure(ctx, email, c.IP()) {
		return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
			"error": "account locked for 15 minutes after too many failed attempts",
		})
	}
	return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid credentials"})
}

// Refresh godoc
// @Summary      Refresh access token
// @Description  Exchange a valid refresh token for a new access token.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      object{refresh_token=string}  true  "Refresh token"
// @Success      200   {object}  object{access_token=string,expires_in=int}
// @Failure      400   {object}  object{error=string}
// @Failure      401   {object}  object{error=string}
// @Router       /auth/refresh [post]
func (h *AuthHandler) Refresh(c *fiber.Ctx) error {
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	asCookie := cookieMode(c)
	if asCookie {
		if !h.originAllowed(c) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "origin not allowed"})
		}
		body.RefreshToken = c.Cookies(refreshCookieName)
		if body.RefreshToken == "" {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "no session"})
		}
	} else if err := c.BodyParser(&body); err != nil || body.RefreshToken == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "refresh_token required"})
	}

	key := fmt.Sprintf("refresh:%s", body.RefreshToken)
	ctx := context.Background()

	// Single-use: delete the old token atomically before issuing a new one.
	// If the same token is used twice (replay attack), the second call gets 401.
	userIDStr, err := h.redis.GetDel(ctx, key).Result()
	if err != nil {
		// Deliberately do not clear the cookie here: with several tabs a lost refresh race would
		// otherwise overwrite the winner's fresh cookie and log the user out.
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid or expired refresh token"})
	}

	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid session"})
	}

	// Verify the user still exists AND is active (an admin may have deactivated or deleted the
	// account), and that the refresh token predates no revocation (password/role change).
	user, err := h.users.FindByID(c.Context(), userID)
	if err != nil || !user.IsActive {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "account not found or deactivated"})
	}
	if iat, ok := h.refreshIssuedAt(body.RefreshToken); ok {
		revoked, rerr := session.IssuedBeforeCutoff(ctx, h.redis, userID, iat)
		if rerr != nil || revoked {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "session expired, please login again"})
		}
	}
	company, daysRemaining, cerr := h.loadCompany(c.Context(), user)
	if cerr != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "account not found or deactivated"})
	}

	// Issue a new token pair (rotated refresh token)
	access, newRefresh, err := h.generateTokenPair(user)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "token generation failed"})
	}

	// Store rotated refresh token
	ttl := time.Duration(h.config.JWTRefreshExpiryDays) * 24 * time.Hour
	if err := h.redis.Set(ctx, fmt.Sprintf("refresh:%s", newRefresh), user.ID.String(), ttl).Err(); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "session error"})
	}

	// The profile is returned so a reloaded browser tab can rebuild its session from the cookie
	// alone; the company keeps its plan/trial state from going stale.
	resp := fiber.Map{
		"access_token": access,
		"expires_in":   h.config.JWTAccessExpiryMin * 60,
		"user": fiber.Map{
			"id":        user.ID,
			"name":      user.Name,
			"email":     user.Email,
			"role":      user.Role,
			"lang_pref": user.LangPref,
			"phone":     user.Phone,
		},
	}
	if company != nil {
		resp["company"] = companyPayload(company, daysRemaining)
	}
	return c.JSON(h.attachRefresh(c, resp, newRefresh))
}

// refreshIssuedAt reads the iat of one of our own refresh tokens (HS256, signed with the JWT
// secret). Tokens that fail verification are reported as not-ok; they would not be in Redis anyway.
func (h *AuthHandler) refreshIssuedAt(token string) (time.Time, bool) {
	parsed, err := jwt.Parse(token, func(t *jwt.Token) (interface{}, error) {
		return []byte(h.config.JWTSecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !parsed.Valid {
		return time.Time{}, false
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return time.Time{}, false
	}
	iat, ok := claims["iat"].(float64)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(int64(iat), 0), true
}

// Logout godoc
// @Summary      Logout
// @Description  Invalidate the current session. Blacklists the access token and deletes the refresh token from Redis.
// @Tags         Auth
// @Accept       json
// @Param        body  body  object{refresh_token=string}  false  "Refresh token to invalidate"
// @Success      204
// @Security     BearerAuth
// @Router       /auth/logout [delete]
func (h *AuthHandler) Logout(c *fiber.Ctx) error {
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = c.BodyParser(&body)
	if cookieMode(c) {
		if !h.originAllowed(c) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "origin not allowed"})
		}
		if cv := c.Cookies(refreshCookieName); cv != "" {
			body.RefreshToken = cv
		}
		h.clearRefreshCookie(c)
	}

	// Fail-closed on session invalidation
	if body.RefreshToken != "" {
		if err := h.redis.Del(context.Background(), fmt.Sprintf("refresh:%s", body.RefreshToken)).Err(); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to revoke refresh token"})
		}
	}

	// Also invalidate current access token by bearer
	if token := middleware.BearerToken(c); token != "" {
		if err := h.redis.Set(context.Background(), "blacklist:"+token, "1", time.Duration(h.config.JWTAccessExpiryMin)*time.Minute).Err(); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to revoke access token"})
		}
	}

	// Log logout — best effort, user ID from JWT claims
	if sub, ok := middleware.ClaimsFromCtx(c)["sub"].(string); ok {
		if userID, err := uuid.Parse(sub); err == nil {
			h.audit.Log(c.Context(), userID, repo.AuditLogout, repo.AuditUser, userID, nil)
		}
	}

	return c.SendStatus(fiber.StatusNoContent)
}

// ForgotPassword godoc
// @Summary      Request password reset
// @Description  Sends a password-reset link to the registered email. Always returns 200 to prevent email enumeration.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body  object{email=string}  true  "Registered email"
// @Success      200   {object}  object{message=string}
// @Router       /auth/forgot-password [post]
func (h *AuthHandler) ForgotPassword(c *fiber.Ctx) error {
	var body struct {
		Email string `json:"email"`
	}
	if err := c.BodyParser(&body); err != nil || body.Email == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "email is required"})
	}

	// Validate email format
	body.Email = strings.ToLower(strings.TrimSpace(body.Email))
	if _, err := mail.ParseAddress(body.Email); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid email format"})
	}

	// Always return success — never reveal whether email exists
	const successMsg = "If that email is registered, a reset link has been sent"

	// Per-address cap: the per-IP limiter alone lets a botnet flood one inbox with reset mail, and
	// every new token invalidates the previous one, so it would also keep a real reset link dead.
	// Over the cap the answer is still the generic success.
	if ok, err := allowRate(context.Background(), h.redis, "forgot_rate:"+body.Email, forgotPasswordPerHour, time.Hour); err != nil || !ok {
		return c.JSON(fiber.Map{"message": successMsg})
	}

	// A deactivated account could not sign in with a new password anyway; it gets no reset mail.
	user, err := h.users.FindByEmail(c.Context(), body.Email)
	if err != nil || !user.IsActive {
		return c.JSON(fiber.Map{"message": successMsg})
	}

	token, err := h.users.CreatePasswordResetToken(c.Context(), user.ID)
	if err != nil {
		return c.JSON(fiber.Map{"message": successMsg})
	}

	// Send email if configured — log token to server output as fallback for dev
	if h.email != nil {
		resetURL := fmt.Sprintf("%s/reset-password?token=%s", h.config.AppURL, token)
		msg := &domain.EmailHistory{
			ToEmail: user.Email,
			Subject: "Reset your Masaar CRM password",
			Body: fmt.Sprintf(
				"Click the link to reset your password (valid 1 hour):\n\n%s\n\nIf you did not request this, ignore this email.",
				resetURL,
			),
			RelatedTo: "password_reset",
		}
		// Sent in the background: a synchronous SMTP round trip only happens for registered
		// addresses, so waiting for it would reveal (by response time) which emails exist.
		go func() {
			if err := h.email.Send(msg); err != nil {
				log.Printf("password reset email: %v", err)
			}
		}()
	} else {
		// Development fallback only: never print a reset credential in production logs.
		if !h.config.IsProduction() {
			fmt.Printf("[DEV] password reset token for %s: %s\n", user.Email, token)
		}
	}

	return c.JSON(fiber.Map{"message": successMsg})
}

// ResetPassword godoc
// @Summary      Reset password using token
// @Description  Consumes a one-time reset token and sets a new password.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body  object{token=string,new_password=string}  true  "Reset token and new password"
// @Success      204
// @Failure      400   {object}  object{error=string}
// @Failure      401   {object}  object{error=string}
// @Router       /auth/reset-password [post]
func (h *AuthHandler) ResetPassword(c *fiber.Ctx) error {
	var body struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := c.BodyParser(&body); err != nil || body.Token == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "token and new_password are required"})
	}
	if msg := validatePasswordStrength(body.NewPassword); msg != "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": msg})
	}

	userID, err := h.users.ConsumePasswordResetToken(c.Context(), body.Token)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid, expired, or already-used reset token"})
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(body.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to hash password"})
	}
	if err := h.users.UpdatePassword(c.Context(), userID, string(hash)); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to update password"})
	}

	// The reset link went to the address, so the user owns it.
	if err := h.users.MarkEmailVerified(c.Context(), userID); err != nil {
		log.Printf("password reset: mark email verified for %s: %v", userID, err)
	}
	// A reset usually means the old password is compromised: end every existing session.
	if err := session.RevokeAll(c.Context(), h.redis, userID); err != nil {
		log.Printf("password reset: revoke sessions for %s: %v", userID, err)
	}
	// Someone who forgot their password has usually also been locked out by failed attempts; the
	// new password must work straight away.
	if u, err := h.users.FindByID(c.Context(), userID); err == nil {
		h.clearLoginFailures(context.Background(), u.Email, c.IP())
	}

	h.audit.Log(c.Context(), userID, repo.AuditPasswordChange, repo.AuditUser, userID, fiber.Map{
		"method": "password_reset",
	})
	return c.SendStatus(fiber.StatusNoContent)
}

// registrationAllowed decides whether POST /auth/register may proceed. Open
// registration always allows it; otherwise only the very first account on an
// empty database is allowed. Any error counting users fails closed.
func registrationAllowed(open bool, userCount int, countErr error) bool {
	if open {
		return true
	}
	return countErr == nil && userCount == 0
}

// Register godoc
// @Summary      Register new company
// @Description  Creates a new company with a trial and an admin user. Rate-limited: 3 req/min/IP. When the server requires email verification, the answer is {verification_required: true, email} with no session: the user signs in by opening the link mailed to them (POST /auth/verify-email). accept_terms records consent to the terms of service.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      object{name=string,email=string,password=string,company_name=string,subdomain=string,turnstile_token=string,accept_terms=bool}  true  "Registration details"
// @Success      201   {object}  object{access_token=string,refresh_token=string,expires_in=int,user=object,company=object,verification_required=bool,email=string}
// @Failure      400   {object}  object{error=string}
// @Failure      409   {object}  object{error=string}
// @Failure      422   {object}  object{error=string}
// @Failure      503   {object}  object{error=string}
// @Router       /auth/register [post]
func (h *AuthHandler) Register(c *fiber.Ctx) error {
	// Fresh install bootstrap: with registration closed there would be no way to create
	// the first admin, so signup stays open until a user exists. The first signup also
	// adopts this deployment's own company (APP_COMPANY_ID) rather than creating a new one.
	userCount, countErr := h.users.Count(c.Context())
	if !registrationAllowed(h.config.AllowRegistration, userCount, countErr) {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "public registration is disabled on this instance",
		})
	}

	var body struct {
		Name           string `json:"name"`
		Email          string `json:"email"`
		Password       string `json:"password"`
		CompanyName    string `json:"company_name"`
		Subdomain      string `json:"subdomain"`
		TurnstileToken string `json:"turnstile_token"`
		AcceptTerms    bool   `json:"accept_terms"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request"})
	}

	// Validate Turnstile (if configured)
	if h.config.TurnstileSecretKey != "" && body.TurnstileToken == "" {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": "turnstile token required"})
	}
	if h.config.TurnstileSecretKey != "" {
		if err := verifyTurnstile(c.Context(), h.config.TurnstileSecretKey, body.TurnstileToken); err != nil {
			return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": "captcha verification failed"})
		}
	}

	// Validate inputs
	f, msg := normalizeRegistration(body.Name, body.Email, body.Password, body.CompanyName, body.Subdomain)
	switch msg {
	case "":
	case "subdomain_taken":
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "subdomain_taken"})
	default:
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": msg})
	}

	// Hash password
	hash, err := bcrypt.GenerateFromPassword([]byte(f.Password), bcrypt.DefaultCost)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to hash password"})
	}

	// Company and admin are created in one transaction; the email/subdomain checks happen inside
	// it, so concurrent sign-ups cannot slip past them and a failure leaves nothing behind.
	bootstrapID, _ := uuid.Parse(h.config.AppCompanyID) // zero value (no bootstrap) if unset/invalid
	company, user, err := h.companyRepo.RegisterTenant(c.Context(), repo.RegistrationInput{
		CompanyName:         f.CompanyName,
		Subdomain:           f.Subdomain,
		TrialDurationDays:   h.config.TrialDurationDays,
		AdminName:           f.Name,
		AdminEmail:          f.Email,
		AdminPasswordHash:   string(hash),
		OpenRegistration:    h.config.AllowRegistration,
		BootstrapCompanyID:  bootstrapID,
		RequireVerification: h.config.RequireEmailVerification,
		TermsAccepted:       body.AcceptTerms,
		Limits: repo.CompanyLimits{
			Users:      h.config.SignupMaxUsers,
			Leads:      h.config.SignupMaxLeads,
			Listings:   h.config.SignupMaxListings,
			Properties: h.config.SignupMaxProperties,
		},
	})
	switch {
	case err == nil:
	case errors.Is(err, repo.ErrEmailTaken):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "email_taken"})
	case errors.Is(err, repo.ErrSubdomainTaken):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "subdomain_taken"})
	case errors.Is(err, repo.ErrRegistrationClosed):
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "public registration is disabled on this instance"})
	default:
		log.Printf("register: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to create account"})
	}

	// Audit log
	h.audit.Log(c.Context(), user.ID, repo.AuditCreate, repo.AuditUser, user.ID, fiber.Map{
		"action":       "registration",
		"company_id":   company.ID.String(),
		"company_name": company.Name,
	})

	// A sign-up that must confirm its email gets no session yet: the link we send signs it in.
	if verified, err := h.users.EmailVerified(c.Context(), user.ID); err == nil && !verified {
		h.sendVerificationEmail(context.Background(), user)
		return c.Status(fiber.StatusCreated).JSON(fiber.Map{
			"verification_required": true,
			"email":                 user.Email,
		})
	}

	// Generate JWT
	access, refresh, err := h.generateTokenPair(user)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "token generation failed"})
	}

	// Store refresh token: without it the session would die at the first refresh.
	ttl := time.Duration(h.config.JWTRefreshExpiryDays) * 24 * time.Hour
	if err := h.redis.Set(context.Background(), fmt.Sprintf("refresh:%s", refresh), user.ID.String(), ttl).Err(); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "session error"})
	}

	daysRemaining := 0
	if company.TrialEndsAt != nil {
		daysRemaining = int(time.Until(*company.TrialEndsAt).Hours() / 24)
	}

	resp := fiber.Map{
		"access_token": access,
		"expires_in":   h.config.JWTAccessExpiryMin * 60,
		"user": fiber.Map{
			"id":        user.ID,
			"name":      user.Name,
			"email":     user.Email,
			"role":      user.Role,
			"lang_pref": user.LangPref,
		},
		"company": companyPayload(company, daysRemaining),
	}
	return c.Status(fiber.StatusCreated).JSON(h.attachRefresh(c, resp, refresh))
}

func (h *AuthHandler) generateTokenPair(user *domain.User) (access, refresh string, err error) {
	now := time.Now()

	// Load company details for JWT claims
	plan := "community"
	onTrial := false
	isDemo := false
	if h.companyRepo != nil {
		company, cerr := h.companyRepo.GetByID(context.Background(), user.CompanyID)
		if cerr == nil {
			plan = company.Plan
			onTrial = company.OnTrial
			isDemo = company.IsDemo
		}
	}

	accessClaims := jwt.MapClaims{
		"sub":        user.ID.String(),
		"aud":        middleware.AccessTokenAudience,
		"name":       user.Name,
		"role":       string(user.Role),
		"company_id": user.CompanyID.String(),
		"plan":       plan,
		"on_trial":   onTrial,
		"is_demo":    isDemo,
		"exp":        now.Add(time.Duration(h.config.JWTAccessExpiryMin) * time.Minute).Unix(),
		"iat":        now.Unix(),
	}
	access, err = jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims).
		SignedString([]byte(h.config.JWTSecret))
	if err != nil {
		return
	}

	refreshClaims := jwt.MapClaims{
		"sub": user.ID.String(),
		"exp": now.Add(time.Duration(h.config.JWTRefreshExpiryDays) * 24 * time.Hour).Unix(),
		"iat": now.Unix(),
		"jti": uuid.New().String(),
	}
	refresh, err = jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims).
		SignedString([]byte(h.config.JWTSecret))
	return
}

// ─── Magic Link Login ─────────────────────────────────────────────────────

// RequestMagicLink godoc
// @Summary      Request Magic Link
// @Description  Send a magic link to the user's email for passwordless login. Rate limited to 3 requests per email per hour.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      object{email=string,lang_pref=string}  true  "Email and preferred language (ar/en)"
// @Success      200   {object}  object{message=string}
// @Failure      400   {object}  object{error=string}
// @Failure      429   {object}  object{error=string}  "Rate limit exceeded"
// @Router       /auth/magic-link/request [post]
func (h *AuthHandler) RequestMagicLink(c *fiber.Ctx) error {
	var body struct {
		Email    string `json:"email"`
		LangPref string `json:"lang_pref"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request"})
	}

	body.Email = strings.ToLower(strings.TrimSpace(body.Email))
	if body.Email == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "email required"})
	}
	if _, err := mail.ParseAddress(body.Email); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid email format"})
	}

	if body.LangPref != "ar" {
		body.LangPref = "en"
	}

	ctx := context.Background()

	// Rate limiting: MagicLinkRateLimit requests per email per hour (atomic count-then-check)
	allowed, err := allowRate(ctx, h.redis, fmt.Sprintf("magic_rate:%s", body.Email), h.config.MagicLinkRateLimit, time.Hour)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal error"})
	}
	if !allowed {
		return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
			"error": "too many requests, please try again later",
		})
	}

	// Only registered, active accounts get a link. Anything else gets the same generic response
	// (no enumeration) but no email — otherwise this endpoint is a free way to send unsolicited
	// mail to arbitrary addresses.
	u, uerr := h.users.FindByEmail(c.Context(), body.Email)
	if uerr != nil || !u.IsActive {
		return c.JSON(fiber.Map{"message": "if the email exists, a magic link has been sent"})
	}

	// Generate magic token
	token := uuid.New().String()
	tokenKey := fmt.Sprintf("magic:%s", token)
	tokenData := fmt.Sprintf("%s|%s", magicLinkSubject(u.ID), body.LangPref)

	// Store in Redis with expiry
	expiry := time.Duration(h.config.MagicLinkExpiryMin) * time.Minute
	err = h.redis.Set(ctx, tokenKey, tokenData, expiry).Err()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal error"})
	}

	// Build magic link URL
	magicURL := fmt.Sprintf("%s/login/magic-link/verify?token=%s", h.config.MagicLinkBaseURL, token)

	// Send email (don't fail the request if email fails - graceful degradation)
	if h.email != nil && h.email.IsConfigured() {
		htmlBody, renderErr := h.email.RenderMagicLinkTemplate(email.MagicLinkData{
			LoginURL:  magicURL,
			ExpiryMin: h.config.MagicLinkExpiryMin,
			Lang:      body.LangPref,
		})
		if renderErr != nil {
			log.Printf("[magic-link] template render error: %v", renderErr)
		} else {
			msg := &domain.EmailHistory{
				ToEmail:  body.Email,
				Subject:  "Your Masaar CRM Login Link",
				HTMLBody: htmlBody,
			}
			// Sent in the background: the SMTP round trip only happens for registered addresses,
			// so waiting for it would reveal (by response time) which emails exist.
			go func() {
				if sendErr := h.email.Send(msg); sendErr != nil {
					log.Printf("[magic-link] email send error: %v", sendErr)
				}
			}()
		}
	} else {
		log.Printf("[magic-link] email service not configured, skipping send")
	}

	// Always return success to prevent email enumeration
	return c.JSON(fiber.Map{
		"message": "if the email exists, a magic link has been sent",
	})
}

// VerifyMagicLink godoc
// @Summary      Verify Magic Link
// @Description  Validate magic link token and issue JWT tokens. Requires an existing account — new users must register first.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body      object{token=string}  true  "Magic link token"
// @Success      200   {object}  object{access_token=string,refresh_token=string,expires_in=int,user=object}
// @Failure      400   {object}  object{error=string}
// @Failure      401   {object}  object{error=string}
// @Router       /auth/magic-link/verify [post]
func (h *AuthHandler) VerifyMagicLink(c *fiber.Ctx) error {
	var body struct {
		Token string `json:"token"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request"})
	}

	if body.Token == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "token required"})
	}

	ctx := context.Background()
	tokenKey := fmt.Sprintf("magic:%s", body.Token)

	// Atomically fetch-and-delete so a token can never be redeemed twice, even concurrently.
	tokenData, err := h.redis.GetDel(ctx, tokenKey).Result()
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid or expired token"})
	}

	// Parse token data: email|lang_pref
	parts := split(tokenData, "|")
	if len(parts) != 2 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid token data"})
	}
	// lang_pref is stored in token but not needed here — user record already has it.
	_ = parts[1]

	// Find user — magic link does NOT auto-create accounts in multi-tenant mode.
	// New users must register via POST /auth/register to create a company workspace first.
	user, err := h.magicLinkUser(ctx, parts[0])
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "no account found for this email — please register at /signup first",
		})
	}

	if !user.IsActive {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "account is deactivated"})
	}
	// Opening a link sent to the address proves the user owns it.
	if err := h.users.MarkEmailVerified(c.Context(), user.ID); err != nil {
		log.Printf("magic link: mark email verified for %s: %v", user.ID, err)
	}
	if pending, err := h.twoFactorGate(c, user, "magic_link"); pending || err != nil {
		return err
	}
	// Same company checks, session and login audit entry as password login.
	return h.completeLogin(c, user, nil)
}

// magicLinkSubject is who a magic link signs in: the user's id, so the link keeps pointing at
// the same account even if an email address changes hands while it is valid.
func magicLinkSubject(id uuid.UUID) string { return "id:" + id.String() }

// magicLinkUser resolves a magic-link subject. Links issued before subjects were ids hold an
// email; they expire within minutes, so that branch only bridges a deploy.
func (h *AuthHandler) magicLinkUser(ctx context.Context, subject string) (*domain.User, error) {
	if s, ok := strings.CutPrefix(subject, "id:"); ok {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, err
		}
		return h.users.FindByID(ctx, id)
	}
	return h.users.FindByEmail(ctx, subject)
}

var (
	turnstileEndpoint   = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	turnstileHTTPClient = safehttp.NewClient(10 * time.Second)
)

// verifyTurnstile validates a Cloudflare Turnstile token.
func verifyTurnstile(ctx context.Context, secret, token string) error {
	formData := url.Values{"secret": {secret}, "response": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, turnstileEndpoint, strings.NewReader(formData.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := turnstileHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var result struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}
	if !result.Success {
		return fmt.Errorf("turnstile verification failed")
	}
	return nil
}

// split is a simple string split helper
func split(s, sep string) []string {
	idx := len(s)
	for i := 0; i < len(s)-len(sep)+1; i++ {
		if s[i:i+len(sep)] == sep {
			idx = i
			break
		}
	}
	if idx == len(s) {
		return []string{s}
	}
	return []string{s[:idx], s[idx+len(sep):]}
}

// ─── SMS OTP Login ────────────────────────────────────────────────────────────

func generateOTP() (string, error) {
	const digits = "0123456789"
	otp := make([]byte, 6)
	for i := range otp {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(digits))))
		if err != nil {
			return "", err
		}
		otp[i] = digits[n.Int64()]
	}
	return string(otp), nil
}

// ─── SMS OTP verification ─────────────────────────────────────────────────────

const (
	smsOTPMaxAttempts   = 5
	smsOTPAttemptWindow = 15 * time.Minute
)

type otpResult int

const (
	otpOK otpResult = iota
	otpInvalid
	otpLocked
)

// consumeSMSOTP validates a phone's one-time code. A 6-digit code has only 10^6
// possibilities, so attempts are capped per phone number: after
// smsOTPMaxAttempts tries the code is destroyed and the caller must request a
// new one. A correct code is consumed atomically (the DEL must remove the key)
// so two concurrent requests cannot both succeed.
func consumeSMSOTP(ctx context.Context, rdb *redis.Client, phone, otp string) (otpResult, error) {
	otpKey := fmt.Sprintf("sms_otp:%s", phone)
	attemptsKey := fmt.Sprintf("sms_otp_attempts:%s", phone)

	attempts, err := rdb.Incr(ctx, attemptsKey).Result()
	if err != nil {
		return otpInvalid, err
	}
	// Refresh on every attempt so a crash between INCR and EXPIRE can never leave a permanent lock.
	if err := rdb.Expire(ctx, attemptsKey, smsOTPAttemptWindow).Err(); err != nil {
		return otpInvalid, err
	}
	if attempts > smsOTPMaxAttempts {
		rdb.Del(ctx, otpKey)
		return otpLocked, nil
	}

	stored, err := rdb.Get(ctx, otpKey).Result()
	if err == redis.Nil {
		return otpInvalid, nil
	}
	if err != nil {
		return otpInvalid, err
	}
	storedOTP := split(stored, "|")[0] // payload is "otp|lang_pref"
	if subtle.ConstantTimeCompare([]byte(otp), []byte(storedOTP)) != 1 {
		return otpInvalid, nil
	}

	deleted, err := rdb.Del(ctx, otpKey).Result()
	if err != nil {
		return otpInvalid, err
	}
	if deleted != 1 {
		return otpInvalid, nil // another request consumed it first
	}
	rdb.Del(ctx, attemptsKey, fmt.Sprintf("sms_rate:%s", phone))
	return otpOK, nil
}

// RequestSMSOTP godoc
// @Summary      Request SMS OTP
// @Description  Send a 6-digit OTP to a phone number for passwordless login. Rate limited to 3 per hour.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body  object{phone=string,lang=string}  true  "Phone number (E.164 format, e.g. +971501234567)"
// @Success      200   {object}  object{message=string}
// @Failure      400   {object}  object{error=string}
// @Failure      503   {object}  object{error=string}
// @Router       /auth/sms/request [post]
func (h *AuthHandler) RequestSMSOTP(c *fiber.Ctx) error {
	if h.sms == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "SMS service not configured"})
	}

	var body struct {
		Phone string `json:"phone"`
		Lang  string `json:"lang"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request"})
	}

	phone := strings.TrimSpace(body.Phone)
	if phone == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "phone is required"})
	}
	if len(phone) < 7 || len(phone) > 20 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid phone number"})
	}

	ctx := context.Background()

	// Rate limit: 3 OTPs per phone per hour (atomic: concurrent requests cannot all pass the
	// check and each trigger a paid SMS).
	allowed, err := allowRate(ctx, h.redis, fmt.Sprintf("sms_rate:%s", phone), 3, time.Hour)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal error"})
	}
	if !allowed {
		return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{"error": "too many OTP requests, please try again later"})
	}

	// Only registered, active accounts are texted. Sending to any number made this endpoint a way
	// to run up the SMS bill and to spam arbitrary people; unknown numbers get the same generic
	// answer as known ones, so it is not an account oracle either (verify can only succeed for
	// a number that actually received a code).
	if u, uerr := h.users.FindByPhone(ctx, phone); uerr != nil || !u.IsActive {
		return c.JSON(fiber.Map{"message": "OTP sent"})
	}

	otp, err := generateOTP()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to generate OTP"})
	}

	lang := body.Lang
	if lang == "" {
		lang = "en"
	}

	// Store OTP in Redis (10 min TTL)
	otpKey := fmt.Sprintf("sms_otp:%s", phone)
	if err := h.redis.Set(ctx, otpKey, otp+"|"+lang, 10*time.Minute).Err(); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "session error"})
	}

	if err := h.sms.SendOTP(ctx, phone, otp); err != nil {
		h.redis.Del(ctx, otpKey)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "failed to send SMS"})
	}

	return c.JSON(fiber.Map{"message": "OTP sent"})
}

// VerifySMSOTP godoc
// @Summary      Verify SMS OTP
// @Description  Validate OTP and issue JWT tokens. Requires an existing account — new users must register first.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        body  body  object{phone=string,otp=string}  true  "Phone and OTP"
// @Success      200   {object}  object{access_token=string,refresh_token=string,expires_in=int,user=object}
// @Failure      400   {object}  object{error=string}
// @Failure      401   {object}  object{error=string}
// @Router       /auth/sms/verify [post]
func (h *AuthHandler) VerifySMSOTP(c *fiber.Ctx) error {
	var body struct {
		Phone string `json:"phone"`
		OTP   string `json:"otp"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request"})
	}

	phone := strings.TrimSpace(body.Phone)
	otp := strings.TrimSpace(body.OTP)
	if phone == "" || otp == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "phone and otp are required"})
	}

	ctx := context.Background()
	switch res, err := consumeSMSOTP(ctx, h.redis, phone, otp); {
	case err != nil:
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal server error"})
	case res == otpLocked:
		return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{"error": "too many attempts, request a new code"})
	case res == otpInvalid:
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid or expired OTP"})
	}

	// Find user by phone — SMS OTP does NOT auto-create accounts in multi-tenant mode.
	// New users must register via POST /auth/register to create a company workspace first.
	user, err := h.users.FindByPhone(ctx, phone)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "no account found for this phone number — please register at /signup first",
		})
	}

	if !user.IsActive {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "account is deactivated"})
	}
	if pending, err := h.twoFactorGate(c, user, "sms"); pending || err != nil {
		return err
	}
	return h.completeLogin(c, user, nil)
}
