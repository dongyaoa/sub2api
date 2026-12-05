package service

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Only the unified videos API uses this presentation. Image generation and
// provider-native protocols keep their existing wire contracts.
const publicVideoErrorsKey = "unified_video_public_errors"

func UsePublicVideoErrors(c *gin.Context) { c.Set(publicVideoErrorsKey, true) }
func PublicVideoErrorsEnabled(c *gin.Context) bool {
	return c != nil && c.GetBool(publicVideoErrorsKey)
}

type VideoPublicError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// PublicVideoError uses known, client-actionable categories. Provider errors
// can contain private URLs, account/network diagnostics or detailed prompts;
// their free-form text and unrecognized codes stay in the task/ops records.
func PublicVideoError(status int, code, detail string) VideoPublicError {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "submission_unknown":
		return VideoPublicError{"video_error", "submission_unknown", "Submission could not be confirmed. Keep the task ID and contact support before submitting again."}
	case "content_policy_violation", "content_policy_rejection", "content_policy_blocked", "content_filter", "moderation_blocked", "moderation_error", "safety_violation":
		return VideoPublicError{"invalid_request_error", "content_policy_violation", "The video request was declined by a content safety check."}
	case "invalid_request_error", "invalid_argument", "invalid_parameter", "invalid_parameters", "validation_error", "media_role_invalid":
		status = http.StatusBadRequest
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		// Identify a known argument without forwarding the value or the diagnostic.
		msg := "Check the video request parameters."
		text := strings.ToLower(detail)
		for _, p := range []struct{ match, hint string }{
			{"aspect_ratio", "Check the requested aspect ratio."}, {"resolution", "Check the requested video resolution."}, {"duration", "Check the video duration and reference media lengths."},
			{"seconds", "Check the video duration and reference media lengths."}, {"media_inputs", "Check the reference media URLs and roles."}, {"reference", "Check the reference media URLs and roles."},
			{"prompt", "Check the video prompt."}, {"model", "Check the requested video model."},
		} {
			if strings.Contains(text, p.match) {
				msg = p.hint
				break
			}
		}
		return VideoPublicError{"invalid_request_error", "invalid_video_request", msg}
	}
	switch status {
	case http.StatusNotFound, http.StatusGone:
		return VideoPublicError{"not_found_error", "video_not_found", "The requested video is unavailable."}
	case http.StatusTooManyRequests:
		return VideoPublicError{"rate_limit_error", "video_rate_limited", "Video capacity is busy. Try again later."}
	case http.StatusRequestEntityTooLarge:
		return VideoPublicError{"invalid_request_error", "request_too_large", "The video request is too large."}
	case http.StatusConflict:
		return VideoPublicError{"video_error", "video_not_ready", "The requested video is not ready."}
	case 0:
		return VideoPublicError{"video_error", "video_generation_failed", "Video generation failed."}
	default:
		return VideoPublicError{"video_error", "video_service_unavailable", "The video service is temporarily unavailable."}
	}
}

func PublicVideoTaskError(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	safe := PublicVideoError(0, gjson.GetBytes(raw, "code").String(), gjson.GetBytes(raw, "message").String())
	out, _ := json.Marshal(map[string]string{"code": safe.Code, "message": safe.Message})
	return out
}

func publicVideoStatusBody(body []byte) []byte {
	status, raw := videoTaskState(body)
	if status != VideoTaskStatusFailed {
		if value := gjson.GetBytes(body, "error"); value.Type == gjson.JSON && value.IsObject() || value.Type == gjson.String && value.String() != "" {
			out, _ := json.Marshal(map[string]json.RawMessage{"error": PublicVideoTaskError(json.RawMessage(value.Raw))})
			return out
		}
		return body
	}
	// Failed responses may have extra provider diagnostics beside "error".
	// Copy only fields in the public task schema. Support the wrapped data
	// shape used by some compatible relays as well as flat OpenAI tasks.
	task := gjson.ParseBytes(body)
	wrapped := !task.Get("status").Exists() && task.Get("data.status").Exists()
	if wrapped {
		task = task.Get("data")
	}
	fields := map[string]json.RawMessage{}
	for _, name := range []string{"id", "request_id", "object", "status", "model", "progress", "created_at", "completed_at", "expires_at", "size", "seconds"} {
		if value := task.Get(name); value.Exists() {
			fields[name] = json.RawMessage(value.Raw)
		}
	}
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	fields["error"] = PublicVideoTaskError(raw)
	if wrapped {
		out, _ := json.Marshal(map[string]any{"data": fields})
		return out
	}
	out, _ := json.Marshal(fields)
	return out
}
