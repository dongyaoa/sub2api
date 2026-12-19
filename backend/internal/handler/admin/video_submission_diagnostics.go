package admin

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *UsageHandler) GetVideoSubmissionDiagnostic(c *gin.Context) {
	id := c.Param("id")
	suffix, ok := strings.CutPrefix(id, service.YYVideoTaskPrefix)
	if !ok {
		suffix, ok = strings.CutPrefix(id, service.ProviderVideoTaskPrefix)
	}
	parsed, err := uuid.Parse(suffix)
	if !ok || err != nil || parsed.String() != suffix {
		response.BadRequest(c, "Enter the complete local video task ID")
		return
	}
	if h == nil || h.videoSubmissionDiagnostics == nil {
		response.Error(c, http.StatusServiceUnavailable, "Video diagnostics unavailable")
		return
	}
	task, err := h.videoSubmissionDiagnostics.GetVideoSubmissionDiagnostic(c.Request.Context(), id)
	if errors.Is(err, service.ErrSeedanceQueueTaskNotFound) {
		response.NotFound(c, "Video task not found")
		return
	}
	if err != nil {
		response.InternalError(c, "Unable to read video submission diagnostics")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, task)
}
