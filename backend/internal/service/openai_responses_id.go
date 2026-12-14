package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"go.uber.org/zap"
)

// responsesIDTracker belongs to one upstream turn. Codex requires response.id
// on completion and may send it back as previous_response_id on the next turn.
type responsesIDTracker struct {
	id                string
	accountID         int64
	upstreamRequestID string
}

func newResponsesIDTracker(account *Account, requestID string) responsesIDTracker {
	t := responsesIDTracker{upstreamRequestID: requestID}
	if account != nil {
		t.accountID = account.ID
	}
	return t
}

func responseIDString(value gjson.Result) string {
	if value.Type != gjson.String {
		return ""
	}
	return strings.TrimSpace(value.Str)
}

// Normalize only repairs successful terminals. In particular, an output item's
// id, an event id and the HTTP request id are not continuation handles.
func (t *responsesIDTracker) Normalize(payload []byte, eventType string) ([]byte, bool) {
	switch eventType {
	case "response.created", "response.queued", "response.in_progress",
		"response.completed", "response.done", "response.failed", "response.incomplete",
		"response.cancelled", "response.canceled":
	default:
		// A few providers send response_id only on delta or output_item events.
		if t.id == "" && strings.HasPrefix(eventType, "response.") {
			if id := responseIDString(gjson.GetBytes(payload, "response_id")); id != "" && gjson.ValidBytes(payload) {
				t.id = id
			}
		}
		return payload, false
	}
	if !gjson.ValidBytes(payload) {
		return payload, false
	}
	completed := eventType == "response.completed" || eventType == "response.done"
	if id := responseIDString(gjson.GetBytes(payload, "response.id")); id != "" {
		t.id = id
		return payload, false
	}
	if id := responseIDString(gjson.GetBytes(payload, "response_id")); id != "" && (completed || t.id == "") {
		t.id = id
	}
	// Some providers flatten response.id to id. Only accept an unambiguous
	// response identifier here, since this field often holds evt_*.
	if t.id == "" {
		if id := responseIDString(gjson.GetBytes(payload, "id")); openAIResponseIDPattern.MatchString(id) {
			t.id = id
		}
	}
	if !completed {
		return payload, false
	}
	repaired := false
	if t.id != "" && gjson.GetBytes(payload, "response").IsObject() {
		if patched, err := sjson.SetBytes(payload, "response.id", t.id); err == nil {
			payload, repaired = patched, true
		}
	}
	if t.accountID != 0 {
		logger.L().Warn("openai_response.missing_terminal_id",
			zap.Int64("account_id", t.accountID),
			zap.String("upstream_request_id", t.upstreamRequestID),
			zap.String("terminal_event", eventType),
			zap.Bool("repaired", repaired))
	}
	return payload, repaired
}
