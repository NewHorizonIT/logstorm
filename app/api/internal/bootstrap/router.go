package bootstrap

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/logstorm/api/internal/config"
	"github.com/logstorm/api/internal/logger"
	"github.com/logstorm/api/internal/middleware"
	"github.com/logstorm/api/internal/modules/apikey"
	"github.com/logstorm/api/internal/modules/auth"
	"github.com/logstorm/api/internal/modules/dashboard"
	"github.com/logstorm/api/internal/modules/health"
	"github.com/logstorm/api/internal/modules/ingestion"
	"github.com/logstorm/api/internal/modules/livetail"
	"github.com/logstorm/api/internal/modules/project"
	"github.com/logstorm/api/internal/modules/search"
	"github.com/logstorm/api/internal/modules/user"
	"github.com/logstorm/api/internal/ratelimit"
)

func SetupRouter(
	cfg *config.Config,
	log *logger.Logger,
	authHandler *auth.AuthHandler,
	authMiddleware auth.Middleware,
	userHandler *user.UserHandler,
	projectHandler *project.ProjectHandler,
	apiKeyHandler *apikey.APIKeyHandler,
	apiKeyMiddleware apikey.Middleware,
	sdkRequestLimiter *ratelimit.SDKRequestLimiter,
	ingestionHandler *ingestion.IngestionHandler,
	searchHandler *search.SearchHandler,
	dashboardHandler *dashboard.DashboardHandler,
	livetailHandler *livetail.Handler,
	loginLimiter *ratelimit.AuthLoginLimiter,
	registerLimiter *ratelimit.AuthRegisterLimiter,
	healthHandler *health.Handler,
) (*gin.Engine, error) {
	router := gin.New()

	if err := router.SetTrustedProxies(cfg.Server.TrustedProxies); err != nil {
		return nil, err
	}

	// CORS at engine level so preflight OPTIONS requests are handled before route matching
	router.Use(middleware.CORS(cfg.CORS))
	router.OPTIONS("/*path", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	api := router.Group(cfg.Server.BasePath)

	api.Use(
		middleware.Recovery(*log.Zerolog),
		// Health probes run every few seconds; the readiness handler logs
		// failures itself, so successful probes are not logged here.
		logger.RequestLogger(*log.Zerolog, health.Paths(cfg.Server.BasePath)...),
	)

	health.RegisterRoutes(api, healthHandler)

	authGroup := api.Group("")
	auth.RegisterRoutes(
		authGroup,
		authHandler,
		middleware.RateLimit(loginLimiter.RateLimiter, middleware.IPFromContext, *log.Zerolog),
		middleware.RateLimit(registerLimiter.RateLimiter, middleware.IPFromContext, *log.Zerolog),
	)

	protected := api.Group("", authMiddleware.Authenticate)
	user.RegisterRoutes(protected, userHandler)
	project.RegisterRoutes(protected, projectHandler)
	apikey.RegisterRoutes(protected, apiKeyHandler)
	search.RegisterSearchRoutes(protected, searchHandler)
	dashboard.RegisterRoutes(protected, dashboardHandler)
	livetail.RegisterRoutes(protected, livetailHandler)

	// SDK ingestion routes — authenticated by X-API-Key, not JWT
	sdkGroup := api.Group("",
		apiKeyMiddleware.ValidateAPIKey,
		middleware.RateLimit(sdkRequestLimiter.RateLimiter, apikey.ProjectIDFromContext),
	)
	ingestion.RegisterRoutes(sdkGroup, ingestionHandler)

	return router, nil
}
