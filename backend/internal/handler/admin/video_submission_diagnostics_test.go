package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type submissionDiagnosticsStub struct {
	result *service.VideoSubmissionDiagnostic
	err    error
	ids    []string
}

func (s *submissionDiagnosticsStub) GetVideoSubmissionDiagnostic(_ context.Context, id string) (*service.VideoSubmissionDiagnostic, error) {
	s.ids = append(s.ids, id)
	return s.result, s.err
}

func TestAdminVideoSubmissionDiagnostic(t *testing.T) {
	id := "video_yy_94e309d8-0e32-48d3-900c-9ff3feb17bee"
	stub := &submissionDiagnosticsStub{result: &service.VideoSubmissionDiagnostic{
		ID: id, Model: "kling-v4.0", State: "failed", BillingState: "needs_review", SubmissionStarted: true, ErrorCode: "submission_unknown",
	}}
	h := &UsageHandler{videoSubmissionDiagnostics: stub}
	router := gin.New()
	router.GET("/diag/:id", h.GetVideoSubmissionDiagnostic)
	get := func(s string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/diag/"+s, nil))
		return w
	}
	require.Equal(t, http.StatusBadRequest, get("not-a-local-id").Code)
	require.Empty(t, stub.ids)
	w := get(id)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.Equal(t, "submission_unknown", gjson.GetBytes(w.Body.Bytes(), "data.error_code").String())
	require.False(t, gjson.GetBytes(w.Body.Bytes(), "data.submission_http_status").Exists())
	require.False(t, gjson.GetBytes(w.Body.Bytes(), "data.submission_diagnostic").Exists())
	require.False(t, gjson.GetBytes(w.Body.Bytes(), "data.payload").Exists())
	status := 503
	stub.result.SubmissionHTTPStatus = &status
	stub.result.SubmissionDiagnostic = "upstream_http_error"
	w = get(id)
	require.Equal(t, int64(503), gjson.GetBytes(w.Body.Bytes(), "data.submission_http_status").Int())
	stub.result.SubmissionErrorCode = "plugin_request_invalid"
	stub.result.SubmissionTraceID = "req-admin-only"
	w = get(id)
	require.Equal(t, "plugin_request_invalid", gjson.GetBytes(w.Body.Bytes(), "data.submission_error_code").String())
	require.Equal(t, "req-admin-only", gjson.GetBytes(w.Body.Bytes(), "data.submission_trace_id").String())
	stub.err = service.ErrSeedanceQueueTaskNotFound
	require.Equal(t, 404, get(id).Code)
}
