package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"

	"github.com/logstorm/api/internal/middleware"
	"github.com/logstorm/api/internal/ratelimit"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func newLimiter(limit rate.Limit, burst int) *ratelimit.RateLimiter {
	store := ratelimit.NewInMemoryStore(limit, burst, time.Minute)
	return ratelimit.NewRateLimiter(store, true)
}

var fixedKey = uuid.MustParse("00000000-0000-0000-0000-000000000099")

func injectKey(key uuid.UUID) func(*gin.Context) (uuid.UUID, bool) {
	return func(*gin.Context) (uuid.UUID, bool) { return key, true }
}

func missingKey(*gin.Context) (uuid.UUID, bool) { return uuid.Nil, false }

func newRouter(rl *ratelimit.RateLimiter, extractKey func(*gin.Context) (uuid.UUID, bool)) *gin.Engine {
	r := gin.New()
	r.GET("/test", middleware.RateLimit(rl, extractKey), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	return r
}

func TestRateLimit_AllowedRequest_SetsHeaders(t *testing.T) {
	rl := newLimiter(rate.Limit(100), 10)
	r := newRouter(rl, injectKey(fixedKey))

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/test", nil)
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NotEmpty(t, w.Header().Get("X-RateLimit-Limit"))
	assert.NotEmpty(t, w.Header().Get("X-RateLimit-Remaining"))
}

func TestRateLimit_DeniedRequest_Returns429WithRetryAfter(t *testing.T) {
	// burst=1 so second request is denied
	rl := newLimiter(rate.Limit(0.001), 1)
	r := newRouter(rl, injectKey(fixedKey))

	do := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/test", nil)
		r.ServeHTTP(w, req)
		return w
	}

	first := do()
	assert.Equal(t, http.StatusOK, first.Code)

	second := do()
	assert.Equal(t, http.StatusTooManyRequests, second.Code)
	assert.NotEmpty(t, second.Header().Get("Retry-After"))
}

func TestRateLimit_MissingKey_Returns401(t *testing.T) {
	rl := newLimiter(rate.Limit(100), 10)
	r := newRouter(rl, missingKey)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/test", nil)
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestRateLimit_Disabled_NoHeadersAlwaysPasses(t *testing.T) {
	rl := ratelimit.NewRateLimiter(nil, false) // disabled
	r := newRouter(rl, injectKey(fixedKey))

	for i := 0; i < 20; i++ {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/test", nil)
		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, w.Header().Get("X-RateLimit-Limit"), "headers should not be set when disabled")
	}
}
