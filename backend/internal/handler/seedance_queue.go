package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type seedanceQueueTaskService interface {
	ReplayEndpoint(context.Context, *service.APIKey, string) (service.OpenAIEndpointCapability, error)
	Replay(context.Context, *service.APIKey, string, []byte, string) (*service.SeedanceQueueTask, error)
	Submit(context.Context, *service.APIKey, *service.Account, *service.UserSubscription, string, string, string, []byte, string) (*service.SeedanceQueueTask, error)
	ReplayYY(context.Context, *service.APIKey, string, []byte, string) (*service.SeedanceQueueTask, error)
	SubmitYY(context.Context, *service.APIKey, *service.Account, *service.UserSubscription, string, string, string, []byte, string) (*service.SeedanceQueueTask, error)
	Lookup(context.Context, *service.APIKey, string) (*service.SeedanceQueueTask, error)
	OpenContent(context.Context, *service.APIKey, string) (*http.Response, error)
}

func writeSeedanceQueueVideo(c *gin.Context, task *service.SeedanceQueueTask) {
	video := gin.H{
		"id": task.ID, "object": "video", "model": task.Model, "status": task.State,
		"created_at": task.CreatedAt.Unix(), "seconds": task.Seconds, "size": task.Size,
		"progress": 0, "completed_at": nil, "error": nil,
	}
	if task.CompletedAt != nil {
		video["completed_at"] = task.CompletedAt.Unix()
	}
	if strings.HasPrefix(task.ID, service.YYVideoTaskPrefix) {
		video["progress"] = task.Progress
		if task.UpstreamCreatedAt > 0 {
			video["created_at"] = task.UpstreamCreatedAt
		}
		if task.OutputSeconds > 0 {
			video["output_seconds"] = task.OutputSeconds
		}
	}
	if task.State == "completed" {
		video["progress"] = 100
	}
	if task.State == "failed" {
		safe := service.PublicVideoError(0, task.ErrorCode, task.Error)
		video["error"] = gin.H{"code": safe.Code, "message": safe.Message}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, video)
}

func (h *OpenAIGatewayHandler) seedanceQueueError(c *gin.Context, err error) {
	var upstream *service.SeedanceQueueHTTPError
	switch {
	case errors.Is(err, service.ErrSeedanceQueueTaskNotFound):
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
	case errors.Is(err, service.ErrSeedanceQueueIdempotencyConflict):
		h.errorResponse(c, http.StatusConflict, "idempotency_error", "This Idempotency-Key was used for another request")
	case errors.Is(err, service.ErrSeedanceQueueContentPending):
		h.errorResponse(c, http.StatusConflict, "video_not_ready", "Video content is unavailable for this task state")
	case errors.Is(err, service.ErrVideoPricingNotConfigured):
		h.errorResponse(c, http.StatusServiceUnavailable, "video_pricing_unavailable", "Pricing is unavailable for this video model.")
	case errors.Is(err, service.ErrInsufficientBalance):
		status, code, message, _ := billingErrorDetails(err)
		h.errorResponse(c, status, code, message)
	case errors.As(err, &upstream):
		service.SetOpsUpstreamError(c, upstream.StatusCode, upstream.Message, "")
		c.JSON(upstream.StatusCode, gin.H{"error": service.PublicVideoError(upstream.StatusCode, "", upstream.Message)})
	default:
		h.errorResponse(c, http.StatusServiceUnavailable, "video_task_unavailable", "Video task service is temporarily unavailable")
	}
}

// A retry may arrive after the first submit consumed the user's remaining quota
// or after its account was disabled. Return the owned task before scheduling.
func (h *OpenAIGatewayHandler) replayQueueVideoTask(c *gin.Context, key *service.APIKey, model string, payload []byte, yyProvider bool) bool {
	if h.seedanceQueue == nil {
		h.errorResponse(c, http.StatusServiceUnavailable, "video_task_unavailable", "Video task service is unavailable")
		return true
	}
	idem := c.GetHeader("Idempotency-Key")
	if len(idem) > 256 {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Idempotency-Key exceeds 256 bytes")
		return true
	}
	if idem == "" {
		return false
	}
	replay := h.seedanceQueue.Replay
	if yyProvider {
		replay = h.seedanceQueue.ReplayYY
	}
	task, err := replay(c.Request.Context(), key, model, payload, idem)
	if err != nil {
		h.seedanceQueueError(c, err)
		return true
	}
	if task != nil {
		writeSeedanceQueueVideo(c, task)
		return true
	}
	return false
}

func (h *OpenAIGatewayHandler) submitQueueVideoTask(c *gin.Context, key *service.APIKey, account *service.Account, subscription *service.UserSubscription, model, billingModel string, payload []byte, yyProvider bool) {
	upstreamModel := account.GetMappedModel(model)
	if upstreamModel != model {
		h.errorResponse(c, http.StatusServiceUnavailable, "video_model_unavailable", "This video model is temporarily unavailable.")
		return
	}
	submit := h.seedanceQueue.Submit
	if yyProvider {
		submit = h.seedanceQueue.SubmitYY
	}
	task, err := submit(c.Request.Context(), key, account, subscription, model, billingModel, upstreamModel, payload, c.GetHeader("Idempotency-Key"))
	if err != nil {
		h.seedanceQueueError(c, err)
		return
	}
	writeSeedanceQueueVideo(c, task)
}

func (h *OpenAIGatewayHandler) serveSeedanceQueueTask(c *gin.Context, key *service.APIKey, id string, download bool) {
	if h.seedanceQueue == nil {
		h.errorResponse(c, http.StatusServiceUnavailable, "video_task_unavailable", "Video task service is unavailable")
		return
	}
	if !download {
		task, err := h.seedanceQueue.Lookup(c.Request.Context(), key, id)
		if err != nil {
			h.seedanceQueueError(c, err)
			return
		}
		writeSeedanceQueueVideo(c, task)
		return
	}
	resp, err := h.seedanceQueue.OpenContent(c.Request.Context(), key, id)
	if err != nil {
		h.seedanceQueueError(c, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = "video/mp4"
	}
	c.Header("Cache-Control", "private, no-store")
	c.DataFromReader(http.StatusOK, resp.ContentLength, contentType, resp.Body, nil)
}
