package middleware

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/logstorm/api/internal/ratelimit"
	"github.com/logstorm/api/internal/response"
)

// ipNamespace is the UUID v5 namespace for auth rate-limit keys.
// Must be unique per rate-limit context to prevent cross-context bucket collisions.
var ipNamespace = uuid.MustParse("7f3e2a1b-4c5d-6e7f-8a9b-0c1d2e3f4a5b")

// IPFromContext extracts the client IP and maps it to a deterministic UUID key.
// Requires router.SetTrustedProxies to be configured; otherwise ClientIP() may
// trust a forged X-Forwarded-For header and allow limit bypass.
func IPFromContext(c *gin.Context) (uuid.UUID, bool) {
	ip := c.ClientIP()
	if ip == "" {
		return uuid.Nil, false
	}
	return uuid.NewSHA1(ipNamespace, []byte(ip)), true
}

// RateLimit applies a per-key token-bucket rate limit. Pass an optional
// zerolog.Logger to emit a WARN log on each denied request.
func RateLimit(rl *ratelimit.RateLimiter, extractKey func(*gin.Context) (uuid.UUID, bool), log ...zerolog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		key, ok := extractKey(c)
		if !ok {
			response.Abort(c, http.StatusUnauthorized, "MISSING_IDENTITY", "authentication required")
			return
		}

		res := rl.Check(key, 1)

		if rl.Enabled() {
			c.Header("X-RateLimit-Limit", strconv.Itoa(res.Limit))
			c.Header("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))
		}

		if !res.Allowed {
			if !res.PermanentlyDenied {
				c.Header("Retry-After", strconv.Itoa(res.RetryAfterSeconds()))
			}
			if len(log) > 0 {
				log[0].Warn().
					Str("ip", c.ClientIP()).
					Str("path", c.Request.URL.Path).
					Msg("rate_limit_hit")
			}
			response.Abort(c, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "rate limit exceeded")
			return
		}

		c.Next()
	}
}
