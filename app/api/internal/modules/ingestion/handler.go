package ingestion

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/logstorm/api/internal/logger"
	"github.com/logstorm/api/internal/modules/apikey"
	"github.com/logstorm/api/internal/ratelimit"
	"github.com/logstorm/api/internal/response"
)

// Publisher is the port the handler uses to push events into the pipeline.
type Publisher interface {
	Publish(ctx context.Context, event *LogEvent) error
	PublishBatch(ctx context.Context, events []*LogEvent) error
}

type IngestionHandler struct {
	publisher    Publisher
	eventLimiter *ratelimit.SDKEventLimiter
}

func NewIngestionHandler(publisher Publisher, eventLimiter *ratelimit.SDKEventLimiter) *IngestionHandler {
	return &IngestionHandler{publisher: publisher, eventLimiter: eventLimiter}
}

func (h *IngestionHandler) Ingest(c *gin.Context) {
	projectID, ok := apikey.ProjectIDFromContext(c)
	if !ok {
		response.Unauthorized(c, "MISSING_API_KEY", "authentication required")
		return
	}

	var input IngestLogInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}

	if res := h.eventLimiter.Check(projectID, 1); !res.Allowed {
		if !res.PermanentlyDenied {
			c.Header("Retry-After", strconv.Itoa(res.RetryAfterSeconds()))
		}
		response.TooManyRequests(c, "EVENT_RATE_LIMIT_EXCEEDED", "event rate limit exceeded")
		return
	}

	event, err := input.ToLogEvent(projectID, "sdk")
	if err != nil {
		if errors.Is(err, ErrValidation) {
			response.UnprocessableEntity(c, "VALIDATION_ERROR", err.Error())
			return
		}
		log := logger.FromContext(c.Request.Context())
		log.Error().Err(err).Msg("ingestion: unexpected error building log event")
		response.InternalServerError(c)
		return
	}

	if err := h.publisher.Publish(c.Request.Context(), event); err != nil {
		respondPublishError(c, err, "ingestion: publish failed")
		return
	}

	response.Accepted(c, gin.H{"id": event.ID})
}

func (h *IngestionHandler) BatchIngest(c *gin.Context) {
	projectID, ok := apikey.ProjectIDFromContext(c)
	if !ok {
		response.Unauthorized(c, "MISSING_API_KEY", "authentication required")
		return
	}

	var input IngestBatchInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}

	if res := h.eventLimiter.Check(projectID, len(input.Events)); !res.Allowed {
		if res.PermanentlyDenied {
			response.BadRequest(c, "BATCH_TOO_LARGE", "batch size exceeds the maximum allowed burst")
			return
		}
		c.Header("Retry-After", strconv.Itoa(res.RetryAfterSeconds()))
		response.TooManyRequests(c, "EVENT_RATE_LIMIT_EXCEEDED", "event rate limit exceeded")
		return
	}

	events := make([]*LogEvent, 0, len(input.Events))
	for i, item := range input.Events {
		event, err := item.ToLogEvent(projectID, "sdk")
		if err != nil {
			if errors.Is(err, ErrValidation) {
				// báo rõ event thứ mấy bị lỗi
				response.UnprocessableEntity(c, "VALIDATION_ERROR",
					fmt.Sprintf("event[%d]: %s", i, err.Error()))
				return
			}
			log := logger.FromContext(c.Request.Context())
			log.Error().Err(err).Msg("ingestion: batch build event failed")
			response.InternalServerError(c)
			return
		}
		events = append(events, event)
	}

	if err := h.publisher.PublishBatch(c.Request.Context(), events); err != nil {
		respondPublishError(c, err, "ingestion: batch publish failed")
		return
	}

	ids := make([]string, len(events))
	for i, e := range events {
		ids[i] = e.ID.String()
	}
	response.Accepted(c, gin.H{"count": len(events), "ids": ids})
}

const retryAfterUnavailableSeconds = "5"

func respondPublishError(c *gin.Context, err error, msg string) {
	log := logger.FromContext(c.Request.Context())

	switch classifyProduceError(err) {
	case failureCancelled:
		log.Info().Err(err).Msg(msg + ": client cancelled")
		c.Abort()
	case failureUnavailable:
		log.Warn().Err(err).Msg(msg)
		c.Header("Retry-After", retryAfterUnavailableSeconds)
		response.ServiceUnavailable(c, "INGEST_UNAVAILABLE", "log ingestion is temporarily unavailable, retry later")
	case failureTooLarge:
		log.Warn().Err(err).Msg(msg)
		response.PayloadTooLarge(c, "PAYLOAD_TOO_LARGE", "a log event exceeds the maximum record size")
	default:
		log.Error().Err(err).Msg(msg)
		response.InternalServerError(c)
	}
}
