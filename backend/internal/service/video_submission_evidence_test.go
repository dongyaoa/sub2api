//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVideoCreateRejectionEvidence(t *testing.T) {
	header := http.Header{}
	header.Set("x-oneapi-request-id", "trace-oneapi")
	require.Equal(t, "trace-oneapi", videoCreationEvidence(header, nil, "").trace)
	header.Set("x-request-id", "87829641-4822-4fcd-b3c4-a087105442fa")
	require.Equal(t, "87829641-4822-4fcd-b3c4-a087105442fa", videoCreationEvidence(header, nil, "").trace)
	for _, tc := range []struct{ name, body, header, code, trace string }{
		{"body", "{\"error\":{\"code\":\"InvalidParameter\",\"request_id\":\"req-4ab\"}}", "", "InvalidParameter", "req-4ab"},
		{"header priority", `{"code":"MediaRejected","trace_id":"body-id"}`, "header-123", "MediaRejected", "header-123"},
		{"nested JSON message", `{"error":{"message":"{\"error\":{\"code\":\"InvalidMedia.Content\",\"message\":\"invalid source (request id: req-abc123)\"}}"}}`, "", "InvalidMedia.Content", "req-abc123"},
		{"plain labelled", `{"message":"invalid reference; error code: InvalidMedia; trace_id=trace-abcdefgh1234"}`, "", "InvalidMedia", "trace-abcdefgh1234"},
		{"numeric", `{"code":10004,"requestId":"req-local-77"}`, "", "10004", "req-local-77"},
		{"relay shape", `{"code":"fail_to_fetch_task","message":"provider error (request id: req-redacted-7)","data":null}`, "", "fail_to_fetch_task", "req-redacted-7"},
		{"OpenAI shape", `{"error":{"code":"operation_mismatch","type":"invalid_request","message":"incorrect operation","param":"operation"}}`, "", "operation_mismatch", ""},
		{"secret", `{"error_code":"sk-secret123","trace_id":"test-credential","message":"https://private-host.invalid/ref"}`, "", "", ""},
		{"not a trace label", `{"message":"private-host.invalid user-42 token=secret; GPU node 4521"}`, "", "", ""},
		{"invalid punctuation", `{"code":"x/y","request_id":"https://private.host/a"}`, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{}
			if tc.header != "" {
				header.Set("X-Request-Id", tc.header)
			}
			e := videoCreationEvidence(header, []byte(tc.body), "test-credential")
			require.Equal(t, tc.code, e.code)
			require.Equal(t, tc.trace, e.trace)
		})
	}
}

func TestVideoCreateRejectedAndGeneratedFailureAreDistinct(t *testing.T) {
	account := seedanceTestAccount()
	resp := &http.Response{StatusCode: http.StatusUnprocessableEntity, Header: http.Header{"X-Request-Id": []string{"trace-case-54"}},
		Body: io.NopCloser(strings.NewReader(`{"error":{"code":"UnsupportedMedia","message":"private.internal reference rejected ark-secret"}}`))}
	gateway := &OpenAIGatewayService{httpUpstream: &grokMediaContentUpstreamStub{response: resp}}
	_, err := gateway.CreateYYVideo(context.Background(), account, "kling-v4.0", []byte(`{"model":"kling-v4.0"}`), "")
	require.True(t, IsDefinitiveYYCreateRejection(err))
	task := &SeedanceQueueTask{SubmissionStarted: true, Provider: yyVideoProvider}
	task.failVideoSubmission(err)
	require.Equal(t, "failed", task.State)
	require.Equal(t, "not_charged", task.BillingState)
	require.Empty(t, task.UpstreamID)
	require.Equal(t, VideoSubmissionRejectedCode, task.ErrorCode)
	require.NotContains(t, task.Error, "private")
	require.Equal(t, "UnsupportedMedia", task.SubmissionErrorCode)
	require.Equal(t, "trace-case-54", task.SubmissionTraceID)
	require.Equal(t, 422, task.SubmissionHTTPStatus)
	public, err := json.Marshal(task.PublicFailure())
	require.NoError(t, err)
	require.Contains(t, string(public), "video_submission_rejected")
	require.NotContains(t, string(public), "ark-secret")
	require.NotContains(t, string(public), "trace-case-54")
	require.NotContains(t, string(public), "UnsupportedMedia")
	require.NotContains(t, string(public), "submitted")
	task.UpstreamID = "accepted-job"
	require.Equal(t, "video_generation_failed", task.PublicFailure().Code)
	require.Equal(t, "video_generation_failed", PublicVideoError(0, "", "provider task failed").Code)
	require.Equal(t, "submission_unknown", PublicVideoError(0, "submission_unknown", "").Code)
	for _, status := range []int{408, 425, 429, 500} {
		require.False(t, isDefinitiveVideoHTTPRejection(status))
	}
}

func TestVideoSubmissionDiagnosticLegacyEvidence(t *testing.T) {
	d := VideoSubmissionDiagnostic{ErrorCode: VideoSubmissionRejectedCode}
	d.RestoreLegacyRejectionEvidence("error code: 4051; trace id: trace-old-123")
	require.Equal(t, "4051", d.SubmissionErrorCode)
	require.Equal(t, "trace-old-123", d.SubmissionTraceID)
	d.RestoreLegacyRejectionEvidence("code: 123; trace_id: other")
	require.Equal(t, "trace-old-123", d.SubmissionTraceID)
	unknown := VideoSubmissionDiagnostic{ErrorCode: "submission_unknown"}
	unknown.RestoreLegacyRejectionEvidence("code: 401; request id: trace-1234")
	require.Empty(t, unknown.SubmissionErrorCode)
	require.Empty(t, unknown.SubmissionTraceID)
}
