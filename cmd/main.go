package main

import (
	"context"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http"
	"github.com/traily-org/server/internal/adapters/http/middleware"
	"github.com/traily-org/server/internal/auth"
	"github.com/traily-org/server/internal/config"
	"github.com/traily-org/server/internal/domain/ban"
	"github.com/traily-org/server/internal/domain/photo"
	"github.com/traily-org/server/internal/domain/report"
	"github.com/traily-org/server/internal/domain/user"
	"github.com/traily-org/server/internal/infrastructure/identification"
	"github.com/traily-org/server/internal/infrastructure/objectstorage"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/migrations"
)

// Rate limits applied to each client IP: strict on register and login, which
// are exposed to credential guessing, looser on refresh and logout, which
// every signed-in client calls and many may share a mobile carrier IP.
const (
	authRateLimitRequests    = 10
	sessionRateLimitRequests = 60
	reportRateLimitRequests  = 20
	rateLimitWindow          = time.Minute
)

func main() {
	cfg := config.Load()
	if err := cfg.Auth.Validate(); err != nil {
		log.Fatalf("invalid auth configuration: %v", err)
	}
	if err := cfg.Storage.Validate(); err != nil {
		log.Fatalf("invalid storage configuration: %v", err)
	}

	ctx := context.Background()
	pool, err := postgres.Connect(ctx, cfg.DB.DSN())
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer pool.Close()

	if err := migrations.Run(ctx, pool); err != nil {
		log.Fatalf("failed to run migrations: %v", err)
	}

	userService := user.NewService(postgres.NewUserRepository(pool))
	authService := auth.NewService(userService, postgres.NewRefreshTokenRepository(pool), auth.Config{
		AccessSecret:  []byte(cfg.Auth.AccessSecret),
		RefreshSecret: []byte(cfg.Auth.RefreshSecret),
		AccessTTL:     cfg.Auth.AccessTTL,
		RefreshTTL:    cfg.Auth.RefreshTTL,
		Issuer:        "traily",
	})
	userService.SetSessionRevoker(authService)
	storage := objectstorage.New(objectstorage.Config{
		Endpoint:        cfg.Storage.Endpoint,
		PublicEndpoint:  cfg.Storage.PublicEndpoint,
		Region:          cfg.Storage.Region,
		Bucket:          cfg.Storage.Bucket,
		AccessKeyID:     cfg.Storage.AccessKeyID,
		SecretAccessKey: cfg.Storage.SecretAccessKey,
	})
	var cors gin.HandlerFunc
	if len(cfg.CORSAllowedOrigins) > 0 {
		cors = middleware.CORS(cfg.CORSAllowedOrigins)
		if err := storage.AllowBrowserUploads(ctx, cfg.CORSAllowedOrigins); err != nil {
			log.Warn("browser uploads not allowed on the bucket", "err", err)
		}
	}
	photoService := photo.NewService(postgres.NewPhotoRepository(pool), storage, identifier(cfg.IdentifyURL))

	banService := ban.NewService(postgres.NewBanRepository(pool), userService)
	banService.SetSessionRevoker(authService)
	authService.SetBanChecker(banService)

	reportService := report.NewService(postgres.NewReportRepository(pool))

	server, err := http.NewServer(http.Deps{
		Users:            http.NewUserHandler(userService),
		Auth:             http.NewAuthHandler(authService),
		Moderation:       http.NewModerationHandler(banService),
		Reports:          http.NewReportHandler(reportService),
		ReportRateLimit:  middleware.RateLimit(reportRateLimitRequests, rateLimitWindow),
		Photos:           http.NewPhotoHandler(photoService),
		Authenticate:     middleware.Authenticate(authService),
		RejectBanned:     middleware.RejectBanned(banService),
		RequireModerator: middleware.RequireRole(user.RoleModerator, user.RoleAdmin),
		AuthRateLimit:    middleware.RateLimit(authRateLimitRequests, rateLimitWindow),
		SessionRateLimit: middleware.RateLimit(sessionRateLimitRequests, rateLimitWindow),
		TrustedProxies:   cfg.TrustedProxies,
		CORS:             cors,
	})
	if err != nil {
		log.Fatalf("failed to build server: %v", err)
	}

	if err := server.Run(cfg.Port); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

// identifier returns the species identification client, or nil when
// IA_IDENTIFY_URL is unset: photos are then confirmed without identification.
func identifier(url string) photo.Identifier {
	if url == "" {
		log.Warn("IA_IDENTIFY_URL is not set: photos will not be identified")
		return nil
	}
	return identification.New(url)
}
