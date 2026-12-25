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
	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/photo"
	"github.com/traily-org/server/internal/domain/report"
	"github.com/traily-org/server/internal/domain/species"
	"github.com/traily-org/server/internal/domain/trail"
	"github.com/traily-org/server/internal/domain/trailsession"
	"github.com/traily-org/server/internal/domain/user"
	"github.com/traily-org/server/internal/infrastructure/identification"
	"github.com/traily-org/server/internal/infrastructure/objectstore"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/jobs"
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

	banService := ban.NewService(postgres.NewBanRepository(pool), userService)
	banService.SetSessionRevoker(authService)
	authService.SetBanChecker(banService)

	reportService := report.NewService(postgres.NewReportRepository(pool))
	store := objectstore.New(objectstore.Config{
		Endpoint:       cfg.Storage.Endpoint,
		PublicEndpoint: cfg.Storage.PublicURL,
		Region:         cfg.Storage.Region,
		Bucket:         cfg.Storage.Bucket,
		AccessKey:      cfg.Storage.AccessKey,
		SecretKey:      cfg.Storage.SecretKey,
	})
	photoService := photo.NewService(postgres.NewPhotoRepository(pool), store)
	if cfg.IdentifyURL != "" {
		photoService.SetIdentifier(identification.New(cfg.IdentifyURL))
	} else {
		log.Warn("IA_IDENTIFY_URL is not set: photos will not be identified")
	}

	// The bucket side of CORS is set by docker/garage/init.sh: the API key
	// has no right to change it.
	var cors gin.HandlerFunc
	if len(cfg.CORSAllowedOrigins) > 0 {
		cors = middleware.CORS(cfg.CORSAllowedOrigins)
	}
	trailService := trail.NewService(postgres.NewTrailRepository(pool))

	go jobs.Every(ctx, cfg.Storage.RetentionInterval, "photo retention", func(ctx context.Context) error {
		report, err := photoService.Purge(ctx, time.Now())
		if report.Pending > 0 || report.Orphans > 0 {
			log.Info("photo retention", "pending_deleted", report.Pending, "orphans_deleted", report.Orphans)
		}
		return err
	})

	server, err := http.NewServer(http.Deps{
		Users:            http.NewUserHandler(userService),
		Auth:             http.NewAuthHandler(authService),
		Moderation:       http.NewModerationHandler(banService),
		Reports:          http.NewReportHandler(reportService),
		Photos:           http.NewPhotoHandler(photoService),
		Trails:           http.NewTrailHandler(trailService),
		Species:          http.NewSpeciesHandler(species.NewService(postgres.NewSpeciesRepository(pool))),
		Observations:     http.NewObservationHandler(observation.NewService(postgres.NewObservationRepository(pool))),
		TrailSessions:    http.NewTrailSessionHandler(trailsession.NewService(postgres.NewTrailSessionRepository(pool))),
		ReportRateLimit:  middleware.RateLimit(reportRateLimitRequests, rateLimitWindow),
		Authenticate:     middleware.Authenticate(authService),
		RejectBanned:     middleware.RejectBanned(banService),
		RequireModerator: middleware.RequireRole(user.RoleModerator, user.RoleAdmin),
		RequireAdmin:     middleware.RequireRole(user.RoleAdmin),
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
