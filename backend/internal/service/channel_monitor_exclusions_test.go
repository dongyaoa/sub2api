//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type probeGroupRepo struct {
	*quotaModeRepoStub
	group MonitorProbeGroup
}

func (r *probeGroupRepo) ResolveProbeGroup(_ context.Context, key string) (*MonitorProbeGroup, error) {
	if key != "local" {
		return &MonitorProbeGroup{}, nil
	}
	return &r.group, nil
}

func newProbeGroupService() (*ChannelMonitorService, *probeGroupRepo) {
	repo := &probeGroupRepo{
		quotaModeRepoStub: &quotaModeRepoStub{monitor: &ChannelMonitor{
			ID: 1, APIKey: "OLD:local", GroupName: "display only", Provider: MonitorProviderOpenAI,
			PrimaryModel: "one", ExtraModels: []string{"two", "three"}, Endpoint: "https://example.com",
		}},
		group: MonitorProbeGroup{KeyID: 55, GroupID: 9, GroupName: "actual", Accounts: []MonitorProbeAccount{
			{AccountID: 11}, {AccountID: 12}, {AccountID: 13},
		}},
	}
	s := newQuotaModeService(repo.quotaModeRepoStub)
	s.repo = repo
	return s, repo
}

func TestChannelMonitorProbeConfig(t *testing.T) {
	s, repo := newProbeGroupService()
	ctx := context.Background()
	group, err := s.ProbeAccounts(ctx, 1, "")
	require.NoError(t, err)
	require.Equal(t, "actual", group.GroupName)
	external, err := s.ProbeAccounts(ctx, 1, "external")
	require.NoError(t, err)
	require.Zero(t, external.GroupID)
	for _, rules := range [][]MonitorProbeExclusion{
		{{11, nil}}, {{11, []string{" "}}}, {{11, []string{"other"}}}, {{42, []string{}}},
		{{11, []string{}}, {11, []string{"two"}}},
	} {
		_, err := s.Update(ctx, 1, ChannelMonitorUpdateParams{ProbeExclusions: &rules})
		require.ErrorIs(t, err, ErrChannelMonitorInvalidExclusions)
	}
	rules := []MonitorProbeExclusion{{11, []string{}}, {12, []string{" two ", "two"}}}
	result, err := s.Update(ctx, 1, ChannelMonitorUpdateParams{ProbeExclusions: &rules})
	require.NoError(t, err)
	require.EqualValues(t, 9, result.ProbeExclusionGroupID)
	require.Equal(t, []string{"two"}, result.ProbeExclusions[1].Models)
	repo.monitor = repo.updated[0]
	enabled := true
	unchanged, err := s.Update(ctx, 1, ChannelMonitorUpdateParams{Enabled: &enabled})
	require.NoError(t, err)
	require.Equal(t, result.ProbeExclusions, unchanged.ProbeExclusions)
	repo.group.GroupID++
	_, err = s.RunCheck(ctx, 1)
	require.ErrorIs(t, err, ErrChannelMonitorInvalidExclusions)
	require.Empty(t, repo.history)
	cleared, err := s.Update(ctx, 1, ChannelMonitorUpdateParams{ProbeExclusions: &[]MonitorProbeExclusion{}})
	require.NoError(t, err)
	require.Empty(t, cleared.ProbeExclusions)
	require.Zero(t, cleared.ProbeExclusionGroupID)
}

type testMonitorProbeCache struct {
	APIKeyCache
	entries sync.Map
}

func (c *testMonitorProbeCache) StoreMonitorProbe(_ context.Context, key string, ids []int64, _ time.Duration) error {
	c.entries.Store(key, ids)
	return nil
}

func (c *testMonitorProbeCache) ConsumeMonitorProbe(_ context.Context, key string) ([]int64, error) {
	ids, ok := c.entries.LoadAndDelete(key)
	if !ok {
		return nil, errors.New("not found")
	}
	return ids.([]int64), nil
}

func TestChannelMonitorProbeFiltersEachRequestAndSkipsHistory(t *testing.T) {
	s, repo := newProbeGroupService()
	cache := &testMonitorProbeCache{}
	s.probeCache = cache
	auth := &APIKeyService{cache: cache}
	key := &APIKey{ID: repo.group.KeyID, GroupID: &repo.group.GroupID}
	repo.monitor.ProbeExclusionGroupID = repo.group.GroupID
	repo.monitor.ProbeExclusions = []MonitorProbeExclusion{
		{11, []string{}}, {12, []string{"one", "two"}}, {13, []string{"one"}},
	}
	swapMonitorHTTPClient(t)
	type received struct {
		model string
		ids   map[int64]struct{}
	}
	calls := make(chan received, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		err := json.NewDecoder(req.Body).Decode(&body)
		replay := req.Clone(req.Context())
		ctx, ok := auth.BindMonitorProbe(req, key)
		if _, reused := auth.BindMonitorProbe(replay, key); err != nil || !ok || reused || req.Header.Get(monitorProbeHeader) != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		calls <- received{body["model"].(string), mergeMonitorProbeExclusions(ctx, key.GroupID, nil)}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": answerFromOpenAIRequest(body)}}},
		})
	}))
	defer server.Close()
	repo.monitor.Endpoint = server.URL
	results, err := s.RunCheck(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, results, 3)
	require.Equal(t, MonitorStatusSkipped, results[0].Status)
	require.Equal(t, MonitorStatusOperational, results[1].Status)
	require.Equal(t, MonitorStatusOperational, results[2].Status)
	require.Len(t, calls, 2)
	require.ElementsMatch(t, []received{
		{"two", map[int64]struct{}{11: {}, 12: {}}},
		{"three", map[int64]struct{}{11: {}}},
	}, []received{<-calls, <-calls})
	require.Len(t, repo.history, 2)
	require.Equal(t, "two", repo.history[0].Model)
	require.Equal(t, "three", repo.history[1].Model)
}

func TestChannelMonitorProbePermitBoundToKeyAndGroup(t *testing.T) {
	cache := &testMonitorProbeCache{}
	p := &monitorProbePermit{cache, 55, 9, []int64{11}}
	headers := map[string]string{}
	require.NoError(t, p.issue(context.Background(), headers))
	require.Error(t, validateExtraHeaders(headers))
	s := &APIKeyService{cache: cache}
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	for _, key := range []*APIKey{{ID: 55, GroupID: int64Ptr(10)}, {ID: 56, GroupID: int64Ptr(9)}} {
		req.Header.Set(monitorProbeHeader, headers[monitorProbeHeader])
		_, ok := s.BindMonitorProbe(req, key)
		require.False(t, ok)
		require.Empty(t, req.Header.Get(monitorProbeHeader))
	}
	normal, ok := s.BindMonitorProbe(req, &APIKey{ID: 55, GroupID: int64Ptr(9)})
	require.True(t, ok)
	require.Empty(t, mergeMonitorProbeExclusions(normal, int64Ptr(9), nil))
}
