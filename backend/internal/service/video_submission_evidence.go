package service

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
)

const VideoSubmissionRejectedCode = "video_submission_rejected"

func rejectedVideoSubmissionError() VideoPublicError {
	return VideoPublicError{"video_error", VideoSubmissionRejectedCode, "The video service rejected the creation request and returned no generation task ID."}
}

// Reconstruct the stage from first-party durable evidence. A provider can
// return arbitrary error codes when an existing generation fails.
func (task *SeedanceQueueTask) PublicFailure() VideoPublicError {
	if task.State == "failed" && task.SubmissionStarted && task.UpstreamID == "" && task.BillingState == VideoTaskBillingNotCharged &&
		task.SubmissionDiagnostic == "upstream_http_error" && isDefinitiveVideoHTTPRejection(task.SubmissionHTTPStatus) {
		return rejectedVideoSubmissionError()
	}
	return PublicVideoError(0, task.ErrorCode, task.Error)
}

func isDefinitiveVideoHTTPRejection(status int) bool {
	return status >= 400 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooEarly && status != http.StatusTooManyRequests
}

// Only extract explicitly labeled identifiers. Never copy an entire message,
// URL, request, response, authorization header or arbitrary nested value.
var (
	videoDiagnosticID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	videoCodeLabel        = regexp.MustCompile(`(?i)(?:^|[\s(,;{])(?:error[_ -]?code|code)["']?\s*[:=]\s*["']?([A-Za-z0-9][A-Za-z0-9_.:-]{0,127})(?:["'\s),;}\]]|$)`)
	videoTraceLabel       = regexp.MustCompile(`(?i)(?:^|[\s(,;{])(?:x[-_]request[-_]id|request[-_ ]?id|trace[-_ ]?id|log[-_ ]?id)["']?\s*[:=]\s*["']?([A-Za-z0-9][A-Za-z0-9_.:-]{0,127})(?:["'\s),;}\]]|$)`)
	videoCredentialPrefix = regexp.MustCompile(`(?i)^(?:sk[-_]|rk[-_]|ak[-_]|pk[-_]|sess[-_]|secret[-_]|token[-_]|key[-_]|akia|asia|gh[pousr]_|github_pat_|xox[baprs]-|eyj[a-z0-9_-]*\.|bearer(?:[ :]|$)|basic(?:[ :]|$))`)
	videoKnownTraceFormat = regexp.MustCompile(`^(?:[a-fA-F0-9]{32,64}|[a-fA-F0-9]{8}(?:-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}|[0-9]{14,26}[a-zA-Z0-9_-]{3,64})$`)
	videoHostLikeID       = regexp.MustCompile(`(?i)(?:\.com|\.org|\.net|\.cn|\.cc|\.io|\.ai|\.art|\.local|\.internal|\.invalid|\.test|\.example)$`)
)

func safeVideoDiagnosticID(value, credential string, trace bool) string {
	value = strings.TrimSpace(value)
	if !videoDiagnosticID.MatchString(value) || videoCredentialPrefix.MatchString(value) || videoHostLikeID.MatchString(value) || (credential != "" && strings.Contains(value, credential)) {
		return ""
	}
	// UUIDs and hex trace IDs are normal identifiers in the designated trace
	// fields. Generic free-text redaction would incorrectly erase all of them.
	if !(trace && videoKnownTraceFormat.MatchString(value)) && redactContentModerationSecrets(value) != value {
		return ""
	}
	return value
}

type videoRejectionEvidence struct{ code, trace string }

func (out *videoRejectionEvidence) readMessage(message, credential string, depth int) {
	if depth > 3 || len(message) > 64<<10 {
		return
	}
	trimmed := strings.TrimSpace(message)
	if pos := strings.IndexByte(trimmed, '{'); pos >= 0 && gjson.Valid(trimmed[pos:]) {
		out.readObject(gjson.Parse(trimmed[pos:]), credential, depth+1)
	}
	if out.code == "" {
		if m := videoCodeLabel.FindStringSubmatch(message); len(m) > 1 {
			out.code = safeVideoDiagnosticID(m[1], credential, false)
		}
	}
	if out.trace == "" {
		if m := videoTraceLabel.FindStringSubmatch(message); len(m) > 1 {
			out.trace = safeVideoDiagnosticID(m[1], credential, true)
		}
	}
}

func (out *videoRejectionEvidence) readObject(body gjson.Result, credential string, depth int) {
	if depth > 2 || !body.IsObject() {
		return
	}
	if out.code == "" {
		for _, key := range []string{"error.code", "error.error_code", "error_code", "code", "data.error.code", "data.error_code", "detail.code"} {
			value := body.Get(key)
			if value.Type != gjson.Number && value.Type != gjson.String {
				continue
			}
			if id := safeVideoDiagnosticID(value.String(), credential, false); id != "" {
				out.code = id
				break
			}
		}
	}
	if out.trace == "" {
		for _, key := range []string{"error.request_id", "error.trace_id", "error.requestId", "error.traceId", "error.logid", "error.log_id", "request_id", "trace_id", "requestId", "traceId", "logid", "log_id", "data.error.trace_id", "data.request_id", "data.trace_id", "detail.request_id", "detail.trace_id"} {
			if value := body.Get(key); value.Type == gjson.String {
				if id := safeVideoDiagnosticID(value.String(), credential, true); id != "" {
					out.trace = id
					break
				}
			}
		}
	}
	if out.code == "" || out.trace == "" {
		for _, key := range []string{"error.message", "error", "message", "detail", "detail.0.msg"} {
			if value := body.Get(key); value.Type == gjson.String {
				out.readMessage(value.String(), credential, depth+1)
			}
		}
	}
}

func videoCreationEvidence(header http.Header, body []byte, credential string) videoRejectionEvidence {
	var out videoRejectionEvidence
	// Prefer provider correlation identifiers over a relay's generic request ID.
	for _, name := range []string{"X-Upstream-Request-Id", "X-Trace-Id", "X-Request-Id", "X-Oneapi-Request-Id", "Request-Id", "X-Log-Id", "X-Tt-Logid"} {
		if id := safeVideoDiagnosticID(header.Get(name), credential, true); id != "" {
			out.trace = id
			break
		}
	}
	out.readObject(gjson.ParseBytes(body), credential, 0)
	return out
}

// Fill only identifiers with explicit evidence in an older, already redacted
// task message. The old raw message itself never enters the admin projection.
func (d *VideoSubmissionDiagnostic) RestoreLegacyRejectionEvidence(message string) {
	if d.ErrorCode != VideoSubmissionRejectedCode || (d.SubmissionErrorCode != "" && d.SubmissionTraceID != "") {
		return
	}
	var evidence videoRejectionEvidence
	evidence.readMessage(message, "", 0)
	if d.SubmissionErrorCode == "" {
		d.SubmissionErrorCode = evidence.code
	}
	if d.SubmissionTraceID == "" {
		d.SubmissionTraceID = evidence.trace
	}
}
