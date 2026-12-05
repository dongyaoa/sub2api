//go:build unit

package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestUnifiedVideoUpstreamErrorsHideProviderDetails(t *testing.T) {
	const unsafe = "YY2IMG reference rejected by https://vendor.invalid/accounts/12"
	for _, sc := range []struct {
		status   int
		code     string
		expected string
	}{
		{422, "yy2img_reference_invalid", "invalid_video_request"},
		{403, "content_policy_violation", "content_policy_violation"},
		{502, "vendor_account_41", "video_service_unavailable"},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		UsePublicVideoErrors(c)
		resp := &http.Response{StatusCode: sc.status, Header: http.Header{"Server": []string{"supplier-gateway"}}}
		body, _ := json.Marshal(map[string]any{"error": map[string]string{"code": sc.code, "message": unsafe}, "debug": "private trace"})
		writeGrokMediaResponse(c, resp, body, nil)
		require.Equal(t, sc.expected, gjson.GetBytes(w.Body.Bytes(), "error.code").String())
		require.NotContains(t, w.Body.String(), "vendor")
		require.NotContains(t, w.Body.String(), "YY2IMG")
		require.Empty(t, w.Header().Get("Server"))
		require.False(t, gjson.GetBytes(w.Body.Bytes(), "error.submitted").Exists())
	}
	for _, shape := range []string{
		`{"status":"failed","id":"task","error":{"code":"unknown-grok-id","message":"private trace"},"provider":"vendor"}`,
		`{"data":{"status":"failed","id":"task","error":"private trace","provider":"vendor"}}`,
	} {
		body := string(publicVideoStatusBody([]byte(shape)))
		require.Contains(t, body, "video_generation_failed")
		require.Contains(t, body, "task")
		require.NotContains(t, body, "private")
		require.NotContains(t, body, "vendor")
	}
}
