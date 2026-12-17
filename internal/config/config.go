package config

import (
	"log"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

type Config struct {
	// Server
	Port string

	// Database
	DatabaseURL string

	// Redis
	RedisURL string

	// JWT
	JWTSecret            string
	JWTAccessExpiryMin   int
	JWTRefreshExpiryDays int

	// WhatsApp (Inbound + Outbound)
	WAVerifyToken   string
	WAAPIVersion    string
	WAPhoneNumberID string
	WAAccessToken   string
	WABaseURL       string
	WAAppSecret     string // used to validate X-Hub-Signature-256 on inbound webhooks
	// Embedded Signup lets each company connect its own WhatsApp number (the deployment acts as
	// a Meta Tech Provider). WAAppID is the Meta app; WAEmbeddedSignupConfigID is the Facebook
	// Login for Business configuration. Both set: enabled. WATokenKey seals the companies'
	// business tokens; empty derives it from TWO_FACTOR_KEY, then JWT_SECRET.
	WAAppID                  string
	WAEmbeddedSignupConfigID string
	WATokenKey               string
	// WAInsecureSkipSignature lets a development instance accept unsigned WhatsApp webhooks when
	// WA_APP_SECRET is unset. Never honoured in production.
	WAInsecureSkipSignature bool
	// WAMediaDir is where WhatsApp images/documents/voice notes are stored; WAMediaMaxMB caps
	// the size of a single file.
	WAMediaDir   string
	WAMediaMaxMB int

	// BankStatementDir is where uploaded bank statements (CSV/PDF/XLSX) are stored;
	// BankStatementMaxMB caps one file (the request body limit is 10 MB regardless).
	BankStatementDir   string
	BankStatementMaxMB int

	// AI provider — "ollama" (local) or "gemini" (Google Cloud)
	AIProvider    string
	OllamaBaseURL string
	OllamaModel   string
	GeminiAPIKey  string
	GeminiModel   string

	// Waqov (Real Estate API)
	BOS24Token   string
	BOS24BaseURL string

	// Email provider: "smtp" (default) or "azure" (Azure Communication Services)
	EmailProvider string
	SMTPHost      string
	SMTPPort      string
	SMTPUser      string
	SMTPPassword  string
	SMTPFromEmail string
	SMTPFromName  string
	// Azure Communication Services (REST API, not SMTP)
	AzureCommEndpoint    string
	AzureCommKey         string
	AzureCommFromAddress string

	// Magic Link (Passwordless Login)
	MagicLinkBaseURL   string
	MagicLinkExpiryMin int
	MagicLinkRateLimit int

	// SMSCountry (SMS OTP Login)
	SMSCountryEnabled   bool
	SMSCountryAuthKey   string
	SMSCountryAuthToken string
	SMSCountrySenderID  string

	// App
	AppEnv string
	AppURL string // base URL for generating links in emails, e.g. https://crm.yourcompany.ae
	// PublicAPIURL is the API's public origin, used in URLs handed to third parties (portal
	// webhooks and feeds). Empty means: derive it from the request.
	PublicAPIURL string
	// PartnerClients are the partner systems allowed to provision companies through the
	// Partner API (OAuth 2.0 client credentials): "client_id:sha256hex(secret)[:scope scope],…".
	// Without scopes a client gets every partner scope. Empty disables the Partner API.
	PartnerClients string
	// TwoFactorKey encrypts users' authenticator secrets. Empty: derived from JWT_SECRET
	// (then rotating JWT_SECRET means everyone sets two-factor up again).
	TwoFactorKey string

	// JobsEnabled runs background jobs (reminders, expiries) in this process. Replicas
	// coordinate through the database, so leaving it on everywhere is safe.
	JobsEnabled bool

	// SaaS registration
	AllowRegistration bool
	// AppCompanyID is the company that owns system-originated events (inbound
	// webhooks) in a single-company deployment.
	AppCompanyID      string
	TrialDurationDays int
	TrialPlanID       string

	// RequireEmailVerification makes public sign-ups confirm their email address before the
	// first sign-in. Needs a working email provider.
	RequireEmailVerification bool
	// SignupMax* cap what a company created by public sign-up may hold (0 = no limit). They are
	// stored on the company, so an operator can raise them for one company later.
	SignupMaxUsers      int
	SignupMaxLeads      int
	SignupMaxListings   int
	SignupMaxProperties int

	// Cloudflare Turnstile (CAPTCHA for registration)
	TurnstileSecretKey string

	// CORS — comma-separated allowed origins; defaults to * in development only
	AllowedOrigins string
	// AuthCookieSameSite ("lax" default, "strict" or "none") and AuthCookieDomain control the
	// HttpOnly refresh-token cookie used by the browser app. Use "none" (forces Secure) only when
	// the web app and API are on different sites; set the domain to share it across subdomains.
	AuthCookieSameSite string
	AuthCookieDomain   string
	// TrustedProxies lists reverse-proxy IPs/CIDRs whose X-Forwarded-For header is honoured
	// (needed for correct per-client rate limiting behind nginx).
	// ProxyHeader names the single-valued request header (set/overwritten by the trusted
	// reverse proxy) that carries the real client IP. Never an append-style header such as
	// X-Forwarded-For: its first entry is client-controlled and would defeat IP rate limits.
	ProxyHeader    string
	TrustedProxies string
	// DocsPassword protects the Swagger UI in production. Empty disables the UI there.
	DocsPassword string

	// DocuSign e-signature (optional — used for automated signature requests)
	DocusignIntegrationKey string
	DocusignPrivateKey     string // base64-encoded RSA private key
	DocusignUserID         string
	DocusignAccountID      string
	DocusignBaseURL        string
	DocusignWebhookSecret  string

	// Stripe billing (optional — leave empty for self-hosted/community)
	StripeSecretKey       string
	StripeWebhookSecret   string
	StripePriceIDStarter  string
	StripePriceIDPro      string
	StripePriceIDBusiness string
}

func Load() *Config {
	if err := godotenv.Load(); err != nil {
		log.Println("no .env file found, reading from environment")
	}

	return &Config{
		Port:                     getEnv("PORT", "8080"),
		DatabaseURL:              getEnv("DATABASE_URL", "postgres://masaar:masaar@localhost:5432/masaar?sslmode=disable"),
		RedisURL:                 getEnv("REDIS_URL", "redis://localhost:6379"),
		JWTSecret:                getEnv("JWT_SECRET", "change-me-in-production"),
		JWTAccessExpiryMin:       getEnvInt("JWT_ACCESS_EXPIRY_MIN", 15),
		JWTRefreshExpiryDays:     getEnvInt("JWT_REFRESH_EXPIRY_DAYS", 7),
		WAVerifyToken:            getEnv("WA_VERIFY_TOKEN", "masaar-webhook-token"),
		WAAPIVersion:             getEnv("WA_API_VERSION", "v19.0"),
		WAPhoneNumberID:          getEnv("WA_PHONE_NUMBER_ID", ""),
		WAAccessToken:            getEnv("WA_ACCESS_TOKEN", ""),
		WABaseURL:                getEnv("WA_BASE_URL", "https://graph.facebook.com/v19.0"),
		WAAppSecret:              getEnv("WA_APP_SECRET", ""),
		WAAppID:                  getEnv("WA_APP_ID", ""),
		WAEmbeddedSignupConfigID: getEnv("WA_EMBEDDED_SIGNUP_CONFIG_ID", ""),
		WATokenKey:               getEnv("WA_TOKEN_KEY", ""),
		WAInsecureSkipSignature:  getEnv("WA_INSECURE_SKIP_SIGNATURE", "false") == "true",
		WAMediaDir:               getEnv("WA_MEDIA_DIR", "./data/whatsapp-media"),
		WAMediaMaxMB:             getEnvInt("WA_MEDIA_MAX_MB", 25),
		BankStatementDir:         getEnv("BANK_STATEMENT_DIR", "./data/bank-statements"),
		BankStatementMaxMB:       getEnvInt("BANK_STATEMENT_MAX_MB", 10),
		AIProvider:               getEnv("AI_PROVIDER", "ollama"),
		OllamaBaseURL:            getEnv("OLLAMA_BASE_URL", "http://localhost:11434"),
		OllamaModel:              getEnv("OLLAMA_MODEL", "llama3"),
		GeminiAPIKey:             getEnv("GEMINI_API_KEY", ""),
		GeminiModel:              getEnv("GEMINI_MODEL", "gemini-2.0-flash"),
		BOS24Token:               getEnv("BOS24_API_TOKEN", ""),
		BOS24BaseURL:             getEnv("BOS24_BASE_URL", "https://dldapi.waqov.com"),
		EmailProvider:            getEnv("EMAIL_PROVIDER", "smtp"),
		SMTPHost:                 getEnv("SMTP_HOST", ""),
		SMTPPort:                 getEnv("SMTP_PORT", "587"),
		SMTPUser:                 getEnv("SMTP_USER", ""),
		SMTPPassword:             getEnv("SMTP_PASSWORD", ""),
		SMTPFromEmail:            getEnv("SMTP_FROM_EMAIL", "noreply@masaar.local"),
		SMTPFromName:             getEnv("SMTP_FROM_NAME", "Masaar CRM"),
		AzureCommEndpoint:        getEnv("AZURE_COMM_ENDPOINT", ""),
		AzureCommKey:             getEnv("AZURE_COMM_KEY", ""),
		AzureCommFromAddress:     getEnv("AZURE_COMM_FROM_ADDRESS", ""),
		MagicLinkBaseURL:         getEnv("MAGIC_LINK_BASE_URL", "http://localhost:3000"),
		MagicLinkExpiryMin:       getEnvInt("MAGIC_LINK_EXPIRY_MIN", 15),
		MagicLinkRateLimit:       getEnvInt("MAGIC_LINK_RATE_LIMIT", 3),
		SMSCountryEnabled:        getEnv("SMSCOUNTRY_ENABLED", "") == "true",
		SMSCountryAuthKey:        getEnv("SMSCOUNTRY_AUTH_KEY", ""),
		SMSCountryAuthToken:      getEnv("SMSCOUNTRY_AUTH_TOKEN", ""),
		SMSCountrySenderID:       getEnv("SMSCOUNTRY_SENDER_ID", ""),
		AppEnv:                   getEnv("APP_ENV", "development"),
		AppURL:                   getEnv("APP_URL", "http://localhost:3000"),
		PublicAPIURL:             getEnv("PUBLIC_API_URL", ""),
		PartnerClients:           getEnv("PARTNER_CLIENTS", ""),
		TwoFactorKey:             getEnv("TWO_FACTOR_KEY", ""),
		AllowRegistration:        getEnv("ALLOW_REGISTRATION", "false") == "true",
		JobsEnabled:              getEnv("JOBS_ENABLED", "true") != "false",
		AppCompanyID:             getEnv("APP_COMPANY_ID", "00000000-0000-0000-0000-000000000001"),
		TrialDurationDays:        getEnvInt("TRIAL_DURATION_DAYS", 90),
		TrialPlanID:              getEnv("TRIAL_PLAN_ID", "starter"),
		TurnstileSecretKey:       getEnv("TURNSTILE_SECRET_KEY", ""),
		RequireEmailVerification: getEnv("REQUIRE_EMAIL_VERIFICATION", "false") == "true",
		SignupMaxUsers:           getEnvInt("SIGNUP_MAX_USERS", 0),
		SignupMaxLeads:           getEnvInt("SIGNUP_MAX_LEADS", 0),
		SignupMaxListings:        getEnvInt("SIGNUP_MAX_LISTINGS", 0),
		SignupMaxProperties:      getEnvInt("SIGNUP_MAX_PROPERTIES", 0),
		ProxyHeader:              getEnv("PROXY_HEADER", "X-Real-IP"),
		TrustedProxies:           getEnv("TRUSTED_PROXIES", "127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"),
		DocsPassword:             getEnv("DOCS_PASSWORD", ""),
		AllowedOrigins:           getEnv("ALLOWED_ORIGINS", "http://localhost:3000"),
		AuthCookieSameSite:       getEnv("AUTH_COOKIE_SAMESITE", "lax"),
		AuthCookieDomain:         getEnv("AUTH_COOKIE_DOMAIN", ""),
		DocusignIntegrationKey:   getEnv("DOCUSIGN_INTEGRATION_KEY", ""),
		DocusignPrivateKey:       getEnv("DOCUSIGN_PRIVATE_KEY", ""),
		DocusignUserID:           getEnv("DOCUSIGN_USER_ID", ""),
		DocusignAccountID:        getEnv("DOCUSIGN_ACCOUNT_ID", ""),
		DocusignBaseURL:          getEnv("DOCUSIGN_BASE_URL", "https://demo.docusign.net/restapi"),
		DocusignWebhookSecret:    getEnv("DOCUSIGN_WEBHOOK_SECRET", ""),
		StripeSecretKey:          getEnv("STRIPE_SECRET_KEY", ""),
		StripeWebhookSecret:      getEnv("STRIPE_WEBHOOK_SECRET", ""),
		StripePriceIDStarter:     getEnv("STRIPE_PRICE_STARTER", ""),
		StripePriceIDPro:         getEnv("STRIPE_PRICE_PRO", ""),
		StripePriceIDBusiness:    getEnv("STRIPE_PRICE_BUSINESS", ""),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return fallback
}

// WAEmbeddedSignup reports whether companies can connect their own WhatsApp numbers.
func (c *Config) WAEmbeddedSignup() bool {
	return c.WAAppID != "" && c.WAEmbeddedSignupConfigID != ""
}
