package health

import "github.com/gin-gonic/gin"

const (
	pathHealth = "/health"
	pathLive   = "/health/live"
	pathReady  = "/health/ready"
)

// RegisterRoutes mounts:
//
//	GET /health        — alias of /health/live (kept for backward compatibility)
//	GET /health/live   — liveness, no dependency checks
//	GET /health/ready  — readiness, checks all dependencies
func RegisterRoutes(router *gin.RouterGroup, h *Handler) {
	router.GET(pathHealth, h.Live)
	router.GET(pathLive, h.Live)
	router.GET(pathReady, h.Ready)
}

// Paths returns the full route paths of the health endpoints under basePath,
// e.g. for excluding them from request logging.
func Paths(basePath string) []string {
	return []string{basePath + pathHealth, basePath + pathLive, basePath + pathReady}
}
