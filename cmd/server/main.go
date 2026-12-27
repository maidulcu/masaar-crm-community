// Command server is the Masaar CRM API entry point.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/helmet"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver used by goose
	"github.com/pressly/goose/v3"
	"github.com/redis/go-redis/v9"

	"github.com/maidulcu/masaar-crm/internal/ai"
	"github.com/maidulcu/masaar-crm/internal/api"
	"github.com/maidulcu/masaar-crm/internal/api/handler"
	"github.com/maidulcu/masaar-crm/internal/api/middleware"
	"github.com/maidulcu/masaar-crm/internal/billing"
	"github.com/maidulcu/masaar-crm/internal/bos24"
	"github.com/maidulcu/masaar-crm/internal/config"
	"github.com/maidulcu/masaar-crm/internal/docusign"
	"github.com/maidulcu/masaar-crm/internal/email"
	"github.com/maidulcu/masaar-crm/internal/jobs"
	"github.com/maidulcu/masaar-crm/internal/mediastore"
	"github.com/maidulcu/masaar-crm/internal/partner"
	"github.com/maidulcu/masaar-crm/internal/repo"
	"github.com/maidulcu/masaar-crm/internal/secretbox"
	"github.com/maidulcu/masaar-crm/internal/sms"
	"github.com/maidulcu/masaar-crm/internal/totp"
	"github.com/maidulcu/masaar-crm/internal/webhook"
	"github.com/maidulcu/masaar-crm/internal/whatsapp"
	"github.com/maidulcu/masaar-crm/internal/ws"
)

func main() {
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("refusing to start: %v", err)
	}
	if !cfg.IsProduction() && cfg.JWTSecret == "change-me-in-production" {
		log.Println("WARNING: running with the default JWT_SECRET (development only)")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := runMigrations(cfg.DatabaseURL, envOr("MIGRATIONS_DIR", "migrations")); err != nil {
		log.Fatalf("migrations: %v", err)
	}

	pool, err := repo.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	redisOpts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		log.Fatalf("redis url: %v", err)
	}
	rdb := redis.NewClient(redisOpts)
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis: %v", err)
	}

	// ── Repositories ─────────────────────────────────────────────────────────
	userRepo := repo.NewUserRepo(pool)
	companyRepo := repo.NewCompanyRepo(pool)
	auditRepo := repo.NewAuditLogRepo(pool)
	contactRepo := repo.NewContactRepo(pool)
	leadRepo := repo.NewLeadRepo(pool)
	leadTagRepo := repo.NewLeadTagRepo(pool)
	commHistRepo := repo.NewCommunicationHistoryRepo(pool)
	waRepo := repo.NewWhatsAppRepo(pool)
	waOutboundRepo := repo.NewWhatsAppOutboundRepo(pool)

	// The connection is still deployment-wide (WA_PHONE_NUMBER_ID), but threads and future
	// connections hang off an account row. Reflect the configured number as an account so a
	// deployment that has not received a message yet is already visible in the new model.
	if cfg.WAPhoneNumberID != "" {
		if cid, err := uuid.Parse(cfg.AppCompanyID); err != nil {
			log.Printf("WARNING: WhatsApp account backfill skipped: invalid APP_COMPANY_ID: %v", err)
		} else if _, err := repo.NewWAAccountRepo(pool).EnsureDeploymentAccount(ctx, cid, cfg.WAPhoneNumberID, ""); err != nil {
			log.Printf("WARNING: WhatsApp account backfill failed: %v", err)
		}
	}
	notificationRepo := repo.NewNotificationRepo(pool)
	dealRepo := repo.NewDealRepo(pool)
	invoiceRepo := repo.NewInvoiceRepo(pool)
	statsRepo := repo.NewStatsRepo(pool)
	apiSettingsRepo := repo.NewSettingsRepo(pool)
	companySettingsRepo := repo.NewCompanySettingsRepo(pool)
	emailRepo := repo.NewEmailRepository(pool)
	rentalPropertyRepo := repo.NewRentalPropertyRepo(pool)
	tenantRepo := repo.NewTenantRepo(pool)
	leaseTemplateRepo := repo.NewLeaseTemplateRepo(pool)
	leaseRepo := repo.NewLeaseRepo(pool)
	paymentRepo := repo.NewPaymentRepo(pool)
	bankIntegrationRepo := repo.NewBankIntegrationRepo(pool)
	bankStatementRepo := repo.NewBankStatementRepo(pool)
	paymentConfirmationRepo := repo.NewPaymentConfirmationRepo(pool)
	analyticsRepo := repo.NewAnalyticsRepository(pool, rdb)
	expenseRepo := repo.NewExpenseRepository(pool)
	inspectionTemplateRepo := repo.NewInspectionTemplateRepo(pool)
	inspectionRepo := repo.NewInspectionRepo(pool)
	maintenanceRepo := repo.NewMaintenanceTaskRepo(pool)
	leaseRenewalRepo := repo.NewLeaseRenewalRepo(pool)
	renewalTemplateRepo := repo.NewRenewalTemplateRepo(pool)
	renewalLogRepo := repo.NewRenewalCommunicationLogRepo(pool)
	documentRepo := repo.NewDocumentRepo(pool)
	apiKeyRepo := repo.NewApiKeyRepo(pool)
	partnerClients, err := partner.Parse(cfg.PartnerClients)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	webhookRepo := repo.NewWebhookRepo(pool)
	billingRepo := repo.NewBillingRepo(pool)
	messageTemplateRepo := repo.NewMessageTemplateRepo(pool)
	listingRepo := repo.NewListingRepo(pool)
	offerRepo := repo.NewOfferRepo(pool)
	leadRotationRepo := repo.NewLeadRotationRepo(pool)
	commissionRepo := repo.NewCommissionRepo(pool)
	performanceRepo := repo.NewPerformanceRepo(pool)
	viewingRepo := repo.NewViewingRepo(pool)
	pipelineStageRepo := repo.NewPipelineStageRepo(pool)
	approvalRepo := repo.NewApprovalRepo(pool)
	paymentReminderRepo := repo.NewPaymentReminderRepo(pool)
	jobRepo := repo.NewJobRepo(pool)
	privacyRepo := repo.NewPrivacyRepo(pool)
	taskRepo := repo.NewTaskRepo(pool)
	contactProfileRepo := repo.NewContactProfileRepo(pool)
	reraRepo := repo.NewReraRepo(pool)

	// ── Services / clients ───────────────────────────────────────────────────
	hub := ws.NewHub()
	dispatcher := webhook.NewDispatcher(webhookRepo)
	dispatcher.Start()
	defer dispatcher.Shutdown(15 * time.Second) // let webhooks being sent finish; queued ones stay in the database

	emailSvc := email.NewService(&email.Config{
		SMTPHost:         cfg.SMTPHost,
		SMTPPort:         cfg.SMTPPort,
		SMTPUser:         cfg.SMTPUser,
		SMTPPassword:     cfg.SMTPPassword,
		FromEmail:        cfg.SMTPFromEmail,
		FromName:         cfg.SMTPFromName,
		AzureEndpoint:    cfg.AzureCommEndpoint,
		AzureKey:         cfg.AzureCommKey,
		AzureFromAddress: cfg.AzureCommFromAddress,
	})
	if cfg.RequireEmailVerification && !emailSvc.IsConfigured() {
		log.Printf("WARNING: REQUIRE_EMAIL_VERIFICATION is on but no email provider is configured; new sign-ups cannot confirm their address")
	}

	var smsClient *sms.Client
	if cfg.SMSCountryEnabled {
		smsClient = sms.NewClient(cfg.SMSCountryAuthKey, cfg.SMSCountryAuthToken, cfg.SMSCountrySenderID)
	}

	aiSensitive := ai.NewClient(cfg.OllamaBaseURL, cfg.OllamaModel)
	aiCloud := ai.NewGeminiClient(cfg.GeminiAPIKey, cfg.GeminiModel)
	scoringSvc := ai.NewScoringService(leadRepo, commHistRepo, leadTagRepo)
	taggingSvc := ai.NewTaggingService(aiSensitive, leadRepo, waRepo, leadTagRepo, contactRepo)
	confirmationSvc := ai.NewPaymentConfirmationService(paymentRepo, paymentConfirmationRepo, leaseRepo, tenantRepo, rentalPropertyRepo, companySettingsRepo, emailSvc)

	waSender := whatsapp.NewSender(&whatsapp.SenderConfig{
		BaseURL:       whatsAppBaseURL(cfg.WABaseURL, cfg.WAAPIVersion),
		PhoneNumberID: cfg.WAPhoneNumberID,
		AccessToken:   cfg.WAAccessToken,
	})

	// Files customers send over WhatsApp are kept on disk. If the directory cannot be created the
	// rest of the WhatsApp integration keeps working; attachments just cannot be shown.
	var mediaStore *mediastore.Store
	if waSender.IsConfigured() || cfg.WAEmbeddedSignup() {
		if st, err := mediastore.New(cfg.WAMediaDir); err != nil {
			log.Printf("WARNING: WhatsApp media storage disabled: %v", err)
		} else {
			mediaStore = st
			defer st.Close()
		}
	}
	// Companies may connect their own numbers (Embedded Signup); their tokens are sealed at rest.
	waAccountRepo := repo.NewWAAccountRepo(pool)
	waTokenKey := firstNonEmpty(cfg.WATokenKey, cfg.TwoFactorKey, cfg.JWTSecret)
	waTokenBox, err := secretbox.New("whatsapp-token", waTokenKey)
	if err != nil {
		log.Fatalf("WhatsApp token key: %v", err)
	}
	waSenders := &whatsapp.Router{Deployment: waSender, Shared: !cfg.WAEmbeddedSignup(), Accounts: waAccountRepo, Tokens: waTokenBox}
	if cid, err := uuid.Parse(cfg.AppCompanyID); err == nil {
		waSenders.DeploymentCompany = cid
	}
	var waOnboarder *whatsapp.Onboarder
	if cfg.WAEmbeddedSignup() {
		waOnboarder = &whatsapp.Onboarder{BaseURL: whatsAppBaseURL(cfg.WABaseURL, cfg.WAAPIVersion), AppID: cfg.WAAppID, AppSecret: cfg.WAAppSecret}
	}
	waJobSenders := jobs.WhatsAppSenders(func(ctx context.Context) jobs.TemplateSender { return waSenders.For(ctx, "") })
	waMedia := handler.NewWAMediaService(waSenders, mediaStore, waRepo, cfg.WAMediaMaxMB)

	// Uploaded bank statements are confidential; without the directory uploads answer 503
	// rather than recording a statement whose file was never kept.
	var bankStatementStore *mediastore.Store
	if st, err := mediastore.New(cfg.BankStatementDir); err != nil {
		log.Printf("WARNING: bank statement storage disabled: %v", err)
	} else {
		bankStatementStore = st
		defer st.Close()
	}

	bos24Client := bos24.NewClient(cfg.BOS24Token, cfg.BOS24BaseURL, rdb)

	var dsClient *docusign.Client
	if cfg.DocusignIntegrationKey != "" {
		dsClient = docusign.NewClient(docusign.Config{
			IntegrationKey: cfg.DocusignIntegrationKey,
			PrivateKeyPEM:  cfg.DocusignPrivateKey,
			UserID:         cfg.DocusignUserID,
			AccountID:      cfg.DocusignAccountID,
			BaseURL:        cfg.DocusignBaseURL,
			WebhookSecret:  cfg.DocusignWebhookSecret,
		})
	}

	stripeCfg := &billing.StripeConfig{
		SecretKey:       cfg.StripeSecretKey,
		WebhookSecret:   cfg.StripeWebhookSecret,
		PriceIDStarter:  cfg.StripePriceIDStarter,
		PriceIDPro:      cfg.StripePriceIDPro,
		PriceIDBusiness: cfg.StripePriceIDBusiness,
		AppURL:          cfg.AppURL,
	}

	// ── Handlers ─────────────────────────────────────────────────────────────
	twoFactorKey := cfg.TwoFactorKey
	if twoFactorKey == "" {
		twoFactorKey = cfg.JWTSecret
	}
	totpBox, err := totp.NewBox(twoFactorKey)
	if err != nil {
		log.Fatalf("two-factor key: %v", err)
	}
	handler.UseCompanyLocale(companySettingsRepo.Locale)
	leadRotation := handler.NewLeadRotationHandler(leadRotationRepo, leadRepo, userRepo, hub)
	notifier := jobs.NewNotifier(notificationRepo, userRepo, emailSvc, hub)
	complianceRepo := repo.NewComplianceRepo(pool)
	chequeRepo := repo.NewChequeRepo(pool)
	leaseOpsRepo := repo.NewLeaseOpsRepo(pool)
	kycRepo := repo.NewKYCRepo(pool)
	broadcastRepo := repo.NewBroadcastRepo(pool)
	einvoiceRepo := repo.NewEInvoiceRepo(pool)
	h := &api.Handlers{
		Auth:    handler.NewAuthHandler(userRepo, companyRepo, rdb, cfg, auditRepo, emailSvc, smsClient).UseTwoFactor(repo.NewTwoFactorRepo(pool), totpBox),
		User:    handler.NewUserHandler(userRepo, auditRepo, emailSvc, cfg, rdb),
		Stats:   handler.NewStatsHandler(statsRepo),
		Contact: handler.NewContactHandler(contactRepo, auditRepo).UsePrivacy(privacyRepo).UseProfiles(contactProfileRepo),
		Lead:    handler.NewLeadHandler(leadRepo, contactRepo, commHistRepo, scoringSvc, leadTagRepo, hub, auditRepo, dispatcher, pipelineStageRepo),
		WhatsApp: handler.NewWhatsAppHandler(waRepo, contactRepo, waOutboundRepo, commHistRepo, waMedia, taggingSvc, hub, cfg).
			UseInbox(broadcastRepo, privacyRepo, waSenders, companySettingsRepo.Locale).UseAccounts(waAccountRepo),
		WhatsAppAccounts: handler.NewWhatsAppAccountsHandler(waAccountRepo, onboarderOrNil(waOnboarder), waTokenBox, auditRepo, handler.WASignupConfig{
			Enabled: cfg.WAEmbeddedSignup(), AppID: cfg.WAAppID, ConfigID: cfg.WAEmbeddedSignupConfigID, APIVersion: cfg.WAAPIVersion,
		}),
		WhatsAppOutbound:    handler.NewWhatsAppOutboundHandler(waSenders, waOutboundRepo, waRepo, commHistRepo, waMedia).UsePrivacy(privacyRepo),
		AI:                  handler.NewAIHandler(aiSensitive, aiCloud, contactRepo, leadRepo, waRepo),
		Message:             handler.NewMessageHandler(aiSensitive, waRepo, contactRepo, leadRepo, commHistRepo, leadTagRepo, scoringSvc, hub),
		Notification:        handler.NewNotificationHandler(notificationRepo),
		Deal:                handler.NewDealHandler(dealRepo, invoiceRepo, auditRepo).UseKYC(kycRepo),
		Invoice:             handler.NewInvoiceHandler(invoiceRepo, dealRepo, companySettingsRepo, dealRepo, auditRepo),
		Property:            handler.NewPropertyHandler(bos24Client, companySettingsRepo),
		Settings:            handler.NewSettingsHandler(apiSettingsRepo, companySettingsRepo),
		Email:               handler.NewEmailHandler(emailSvc, emailRepo).UsePrivacy(privacyRepo),
		RentalProperty:      handler.NewRentalPropertyHandler(rentalPropertyRepo),
		Tenant:              handler.NewTenantHandler(tenantRepo),
		LeaseTemplate:       handler.NewLeaseTemplateHandler(leaseTemplateRepo),
		Lease:               handler.NewLeaseHandler(leaseRepo).UseCheques(chequeRepo),
		Payment:             handler.NewPaymentHandler(paymentRepo),
		BankIntegration:     handler.NewBankIntegrationHandler(bankIntegrationRepo),
		BankStatement:       handler.NewBankStatementHandler(bankStatementRepo, bankStatementStore, cfg.BankStatementMaxMB).UseAudit(auditRepo),
		PaymentConfirmation: handler.NewPaymentConfirmationHandler(paymentConfirmationRepo, paymentRepo, confirmationSvc),
		Analytics:           handler.NewAnalyticsHandler(analyticsRepo),
		Expense:             handler.NewExpenseHandler(expenseRepo),
		Inspection:          handler.NewInspectionHandler(inspectionTemplateRepo, inspectionRepo),
		Maintenance:         handler.NewMaintenanceTaskHandler(maintenanceRepo),
		LeaseRenewal:        handler.NewLeaseRenewalHandler(leaseRenewalRepo, renewalTemplateRepo, renewalLogRepo, leaseRepo),
		Document:            handler.NewDocumentHandler(documentRepo, auditRepo, dsClient).UseRera(reraRepo),
		ApiKey:              handler.NewApiKeyHandler(apiKeyRepo).UseAudit(auditRepo),
		OAuth:               handler.NewOAuthHandler(partnerClients, repo.NewPartnerTokenRepo(pool), cfg.PublicAPIURL),
		Partner:             handler.NewPartnerHandler(repo.NewPartnerRepo(pool), apiKeyRepo, auditRepo, rdb, cfg.MagicLinkBaseURL),
		PublicLead:          handler.NewPublicLeadHandler(contactRepo, leadRepo, auditRepo, dispatcher).UsePrivacy(privacyRepo),
		WebhookSub:          handler.NewWebhookSubHandler(webhookRepo, dispatcher).UseAudit(auditRepo),
		Billing:             handler.NewBillingHandler(billingRepo, companySettingsRepo, stripeCfg),
		MessageTemplate:     handler.NewMessageTemplateHandler(messageTemplateRepo),
		AuditLog:            handler.NewAuditHandler(auditRepo),
		Listing:             handler.NewListingHandler(listingRepo, approvalRepo, auditRepo),
		Offer:               handler.NewOfferHandler(offerRepo, contactRepo, leadRepo, dealRepo, hub),
		LeadRotation:        leadRotation,
		Commission:          handler.NewCommissionHandler(commissionRepo),
		Performance:         handler.NewPerformanceHandler(performanceRepo),
		Viewing:             handler.NewViewingHandler(viewingRepo, notificationRepo, hub),
		Marketing:           handler.NewMarketingHandler(listingRepo, contactRepo, companySettingsRepo, userRepo, emailSvc, cfg.AppURL).UsePrivacy(privacyRepo),
		ImportExport:        handler.NewImportExportHandler(contactRepo, leadRepo, listingRepo).UsePrivacy(privacyRepo).UseProfiles(contactProfileRepo).UseAudit(auditRepo),
		PipelineStage:       handler.NewPipelineStageHandler(pipelineStageRepo),
		Approval:            handler.NewApprovalHandler(approvalRepo, listingRepo),
		Job:                 handler.NewJobHandler(jobRepo),
		Privacy:             handler.NewPrivacyHandler(privacyRepo, auditRepo, removeStored(mediaStore)),
		Task:                handler.NewTaskHandler(taskRepo),
		ContactProfile:      handler.NewContactProfileHandler(contactProfileRepo, auditRepo),
		Rera:                handler.NewReraHandler(reraRepo, auditRepo),
		Cheque: handler.NewChequeHandler(chequeRepo, auditRepo, notifier, complianceRepo.AdminIDs,
			bankStatementStore, int64(cfg.BankStatementMaxMB)),
		LeaseOps:      handler.NewLeaseOpsHandler(leaseOpsRepo, paymentRepo, auditRepo),
		KYC:           handler.NewKYCHandler(kycRepo, auditRepo, mediaStore, 10),
		Broadcast:     handler.NewBroadcastHandler(broadcastRepo, auditRepo),
		EInvoice:      handler.NewEInvoiceHandler(einvoiceRepo, invoiceRepo, auditRepo, notifier),
		EInvoiceCheck: handler.NewEInvoiceCheckHandler(),
		Portal: handler.NewPortalHandler(repo.NewPortalRepo(pool), contactRepo, leadRepo, listingRepo, userRepo, companySettingsRepo,
			dispatcher, leadRotation.AssignNewLead, cfg.PublicAPIURL, cfg.AppURL),
	}
	// Leads created through the API, the public intake endpoint, imports and AI auto-create are
	// handed to an agent when lead rotation is enabled (before this, enabling it did nothing).
	h.Lead.SetAssigner(h.LeadRotation)
	h.PublicLead.SetAssigner(h.LeadRotation)
	h.ImportExport.SetAssigner(h.LeadRotation)
	h.Message.SetAssigner(h.LeadRotation)
	if cfg.DocusignWebhookSecret != "" {
		h.DocusignWebhook = handler.NewDocusignWebhookHandler(documentRepo, cfg.DocusignWebhookSecret)
	}
	_ = paymentReminderRepo // rent reminders are sent by jobs.RentReminders

	// ── HTTP server ──────────────────────────────────────────────────────────
	app := fiber.New(fiber.Config{
		AppName:                 "Masaar CRM",
		DisableStartupMessage:   cfg.IsProduction(),
		BodyLimit:               10 * 1024 * 1024,
		ReadTimeout:             30 * time.Second,
		WriteTimeout:            30 * time.Second,
		IdleTimeout:             120 * time.Second,
		ErrorHandler:            errorHandler,
		ProxyHeader:             cfg.ProxyHeader,
		EnableIPValidation:      true,
		EnableTrustedProxyCheck: true,
		TrustedProxies:          splitList(cfg.TrustedProxies),
	})
	app.Use(recover.New())
	app.Use(middleware.PIISafeLogger())
	app.Use(helmet.New(helmet.Config{
		XSSProtection:      "1; mode=block",
		ContentTypeNosniff: "nosniff",
		XFrameOptions:      "SAMEORIGIN",
		HSTSMaxAge:         31536000,
		ReferrerPolicy:     "strict-origin-when-cross-origin",
		PermissionPolicy:   "geolocation=(), microphone=(), camera=()",
	}))
	app.Use(cors.New(cors.Config{
		AllowOrigins: cfg.AllowedOrigins,
		AllowMethods: "GET,POST,PUT,PATCH,DELETE,OPTIONS",
		AllowHeaders: "Origin,Content-Type,Accept,Authorization,X-API-Key,X-Auth-Mode,Idempotency-Key",
		// The browser app keeps its refresh token in an HttpOnly cookie, which requires
		// credentialed CORS and therefore explicit origins (never "*").
		AllowCredentials: strings.TrimSpace(cfg.AllowedOrigins) != "*",
		MaxAge:           600,
	}))

	api.RegisterRoutes(app, h, hub, cfg, rdb, pool, apiKeyRepo, billingRepo, companyRepo)

	// ── Background jobs ──────────────────────────────────────────────────────
	var runner *jobs.Runner
	if cfg.JobsEnabled {
		runner = jobs.NewRunner(jobRepo, 30*time.Second,
			jobs.ViewingReminders(viewingRepo, notifier),
			jobs.OfferExpiry(offerRepo, notifier),
			jobs.ExpiryAlerts(complianceRepo, notifier),
			jobs.Retention(privacyRepo, removeStored(bankStatementStore)),
			jobs.TaskReminders(taskRepo, notifier),
			jobs.ChequeDeposits(chequeRepo, complianceRepo, notifier),
			jobs.LeaseAlerts(leaseOpsRepo, complianceRepo, notifier),
			jobs.RentReminders(leaseOpsRepo, privacyRepo, emailSvc, waJobSenders),
			jobs.BroadcastSender(broadcastRepo, waJobSenders),
			jobs.EInvoiceStatus(einvoiceRepo, notifier),
			jobs.PruneRunLog(jobRepo),
			jobs.PruneWebhookDeliveries(webhookRepo),
		)
		runner.Start(ctx)
	}

	errCh := make(chan error, 1)
	go func() { errCh <- app.Listen(":" + cfg.Port) }()
	log.Printf("Masaar CRM listening on :%s (env=%s)", cfg.Port, cfg.AppEnv)

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("server: %v", err)
		}
	case <-ctx.Done():
		log.Println("shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := app.ShutdownWithContext(shutdownCtx); err != nil {
			log.Printf("shutdown: %v", err)
		}
		if runner != nil {
			runner.Wait() // ctx is cancelled: finishes the run in progress, starts no more
		}
	}
}

// errorHandler never leaks internal error text to clients.
func errorHandler(c *fiber.Ctx, err error) error {
	var fe *fiber.Error
	if errors.As(err, &fe) {
		return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
	}
	log.Printf("unhandled error: %s %s: %v", c.Method(), c.Path(), err)
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal server error"})
}

func runMigrations(databaseURL, dir string) error {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return goose.Up(db, dir)
}

// whatsAppBaseURL returns the Graph API base including the version segment, since the
// sender builds URLs as {base}/{phone_number_id}/messages. WA_BASE_URL may be given with
// or without the version (".env.example" documents it without).
func whatsAppBaseURL(base, version string) string {
	base = strings.TrimRight(base, "/")
	u, err := url.Parse(base)
	if err != nil || (u.Path != "" && u.Path != "/") {
		return base
	}
	return fmt.Sprintf("%s/%s", base, version)
}

// removeStored returns a deleter for files in st, or nil when storage is disabled.
func removeStored(st *mediastore.Store) func(string) error {
	if st == nil {
		return nil
	}
	return st.Remove
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// onboarderOrNil keeps a nil *Onboarder from becoming a non-nil interface value.
func onboarderOrNil(o *whatsapp.Onboarder) interface {
	ExchangeCode(ctx context.Context, code string) (string, error)
	Subscribe(ctx context.Context, wabaID, token string) error
	Unsubscribe(ctx context.Context, wabaID, token string) error
	Register(ctx context.Context, phoneNumberID, token, pin string) error
	Numbers(ctx context.Context, wabaID, token string) ([]whatsapp.PhoneNumber, error)
} {
	if o == nil {
		return nil
	}
	return o
}
