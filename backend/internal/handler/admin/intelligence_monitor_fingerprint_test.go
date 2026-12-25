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

type intelligenceFingerprintHandlerRepo struct {
	service.IntelligenceMonitorRepository
	enabled bool
	queued  *service.IntelligenceMonitorRun
	queries []service.IntelligenceMonitorRunQuery
}

func (r *intelligenceFingerprintHandlerRepo) GetPlan(context.Context, int64) (*service.IntelligenceMonitorPlan, error) {
	return &service.IntelligenceMonitorPlan{ID: 1, Name: "Test", SourceType: "external", APIKeyEncrypted: "encrypted-secret", FingerprintEnabled: r.enabled}, nil
}

func (r *intelligenceFingerprintHandlerRepo) Enqueue(_ context.Context, run *service.IntelligenceMonitorRun, _ bool) error {
	run.ID, run.Status = 10, "pending"
	r.queued = run
	return nil
}

func (r *intelligenceFingerprintHandlerRepo) ListRuns(_ context.Context, query service.IntelligenceMonitorRunQuery) (*service.IntelligenceMonitorRunPage, error) {
	r.queries = append(r.queries, query)
	return &service.IntelligenceMonitorRunPage{Items: []*service.IntelligenceMonitorRun{}, Page: query.Page, PageSize: query.PageSize}, nil
}

func (r *intelligenceFingerprintHandlerRepo) GetRun(_ context.Context, id int64) (*service.IntelligenceMonitorRun, error) {
	if r.queued == nil || id != r.queued.ID {
		return nil, service.ErrIntelligenceNotFound
	}
	return r.queued, nil
}

func TestIntelligenceFingerprintHandlerValidatesOptInAndNeverReturnsCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &intelligenceFingerprintHandlerRepo{}
	h := NewIntelligenceMonitorHandler(service.NewIntelligenceMonitorService(repo, nil, nil, nil, nil, nil, nil))
	r := gin.New()
	r.POST("/plans/:id/fingerprint/run", h.RunFingerprint)
	r.POST("/plans/:id/run", h.Run)
	for _, id := range []string{"0", "-1", "no"} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(http.MethodPost, "/plans/"+id+"/fingerprint/run", nil))
		require.Equal(t, http.StatusBadRequest, out.Code)
	}
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(http.MethodPost, "/plans/1/fingerprint/run", nil))
	require.Equal(t, http.StatusBadRequest, out.Code)
	require.Nil(t, repo.queued)
	repo.enabled = true
	out = httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(http.MethodPost, "/plans/1/run", nil))
	require.Equal(t, http.StatusBadRequest, out.Code, "fingerprint-only plans reject manual artwork")
	require.Nil(t, repo.queued)
	out = httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(http.MethodPost, "/plans/1/fingerprint/run", nil))
	require.Equal(t, http.StatusAccepted, out.Code)
	require.Equal(t, service.IntelligenceMonitorTestFingerprint, repo.queued.TestKind)
	require.Equal(t, service.IntelligenceMonitorFingerprintPrompt, repo.queued.Prompt)
	require.NotContains(t, out.Body.String(), "encrypted-secret")
	require.Contains(t, out.Body.String(), `"test_kind":"fingerprint"`)
	require.False(t, gjson.GetBytes(out.Body.Bytes(), "data.fingerprint").Exists())
	require.False(t, gjson.GetBytes(out.Body.Bytes(), "data.fingerprint_detail").Exists())
}

func TestIntelligenceFingerprintDetailPreservesInconclusiveVerdict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &intelligenceFingerprintHandlerRepo{queued: &service.IntelligenceMonitorRun{
		ID: 10, Status: "succeeded", TestKind: service.IntelligenceMonitorTestFingerprint,
		Model: service.IntelligenceMonitorModel, RequestKeyEncrypted: "encrypted-secret",
		Fingerprint:       &service.IntelligenceFingerprint{Verdict: "unknown", Reason: "insufficient_samples"},
		FingerprintDetail: &service.IntelligenceFingerprintDetail{},
	}}
	h := NewIntelligenceMonitorHandler(service.NewIntelligenceMonitorService(repo, nil, nil, nil, nil, nil, nil))
	r := gin.New()
	r.GET("/runs/:id", h.GetRun)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/runs/10", nil))
	require.Equal(t, http.StatusOK, out.Code)
	require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
	data := gjson.GetBytes(out.Body.Bytes(), "data")
	require.Equal(t, service.IntelligenceMonitorModel, data.Get("model").String())
	require.Equal(t, "succeeded", data.Get("status").String())
	require.Equal(t, "unknown", data.Get("fingerprint.verdict").String())
	require.Equal(t, "insufficient_samples", data.Get("fingerprint.reason").String())
	require.True(t, data.Get("fingerprint_detail").IsObject())
	require.NotContains(t, out.Body.String(), "encrypted-secret")
}

func TestIntelligenceFingerprintHistoryFilterKeepsOriginalArtworkAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &intelligenceFingerprintHandlerRepo{}
	h := NewIntelligenceMonitorHandler(service.NewIntelligenceMonitorService(repo, nil, nil, nil, nil, nil, nil))
	r := gin.New()
	r.GET("/runs", h.ListRuns)
	for _, kind := range []string{"", "pelican", "fingerprint", "arbitrary"} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/runs?plan_id=1&test_kind="+kind, nil))
		if kind == "arbitrary" {
			require.Equal(t, http.StatusBadRequest, out.Code)
			continue
		}
		require.Equal(t, http.StatusOK, out.Code)
		require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
		expected := kind
		if expected == "" {
			expected = "pelican"
		}
		require.Equal(t, expected, repo.queries[len(repo.queries)-1].TestKind)
	}
	require.Len(t, repo.queries, 3)
}
