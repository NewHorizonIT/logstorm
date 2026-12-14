package logger

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
)

func TestRequestLogger_SkipsConfiguredPaths(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var buf bytes.Buffer
	r := gin.New()
	r.Use(RequestLogger(zerolog.New(&buf), "/api/v1/health/ready"))
	r.GET("/api/v1/health/ready", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/api/v1/projects", func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/health/ready", nil))
	assert.Empty(t, buf.String(), "health probe must not be logged")
	assert.NotEmpty(t, w.Header().Get("X-Request-ID"), "skipped requests still get a request ID")

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil))
	assert.Contains(t, buf.String(), "http_request_completed")
}
