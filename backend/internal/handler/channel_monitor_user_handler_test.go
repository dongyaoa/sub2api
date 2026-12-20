//go:build unit

package handler

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorUserCardMetricsJSON(t *testing.T) {
	zero := 0.0
	v := &service.UserMonitorView{
		Provider:         service.MonitorProviderGemini,
		GroupBillingMode: "per_request",
		GroupCacheRate:   &zero,
		ExtraModels: []service.ExtraModelStatus{
			{Model: "pro", Status: "failed", Availability7d: &zero, Timeline: []service.UserMonitorTimelinePoint{
				{Status: "failed", CheckedAt: time.Date(2026, 12, 21, 12, 30, 0, 0, time.UTC)},
			}},
			{Model: "flash"},
		},
	}
	payload, err := json.Marshal(userMonitorViewToItem(v, false))
	require.NoError(t, err)
	var item map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(payload, &item))
	require.JSONEq(t, `0`, string(item["group_cache_rate"]))
	require.JSONEq(t, `"per_request"`, string(item["group_billing_mode"]))
	require.JSONEq(t, `[
		{"model":"pro","status":"failed","latency_ms":null,"availability_7d":0,"timeline":[
			{"status":"failed","latency_ms":null,"ping_latency_ms":null,"checked_at":"2026-12-21T12:30:00Z"}
		]},
		{"model":"flash","status":"","latency_ms":null,"availability_7d":null,"timeline":[]}
	]`, string(item["extra_models"]))
	for _, field := range []string{"latest_quota", "group_id", "api_key", "model_pricing", "cache_read_tokens"} {
		require.NotContains(t, item, field)
	}

	v.Provider = service.MonitorProviderOpenAI
	v.GroupCacheRate = nil
	v.GroupBillingMode = ""
	payload, err = json.Marshal(userMonitorViewToItem(v, false))
	require.NoError(t, err)
	require.Contains(t, string(payload), `"group_cache_rate":null`)
	require.NotContains(t, string(payload), "group_billing_mode")
	require.Contains(t, string(payload), `{"model":"pro","status":"failed","latency_ms":null}`)
}
