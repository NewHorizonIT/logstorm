package middleware

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/logstorm/api/internal/ratelimit"
	"github.com/logstorm/api/internal/response"
)

func RateLimit(rl *ratelimit.RateLimiter, extractKey func(*gin.Context) (uuid.UUID, bool)) gin.HandlerFunc {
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
			response.Abort(c, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "rate limit exceeded")
			return
		}

		c.Next()
	}
}
