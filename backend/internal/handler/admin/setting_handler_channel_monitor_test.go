//go:build unit

package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSettingsChannelMonitorPresentation(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyChannelMonitorMode:      service.ChannelMonitorModeV1,
		service.SettingKeyChannelMonitorShowQuota: "true",
	})
	assertSettings := func(rec *httptest.ResponseRecorder, legacy, cache bool) {
		t.Helper()
		require.Equal(t, http.StatusOK, rec.Code)
		var body struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, legacy, body.Data["channel_monitor_use_legacy_ui"])
		require.Equal(t, cache, body.Data["channel_monitor_show_cache_rate"])
		require.Equal(t, true, body.Data["channel_monitor_show_quota"])
		require.Equal(t, service.ChannelMonitorModeV1, body.Data["channel_monitor_mode"])
	}
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
		h.GetSettings(c)
		return rec
	}

	assertSettings(get(), false, true)
	assertSettings(doUpdateSettings(t, h, map[string]any{"channel_monitor_show_cache_rate": false}, nil), false, false)
	assertSettings(doUpdateSettings(t, h, map[string]any{"channel_monitor_use_legacy_ui": true}, nil), true, false)
	assertSettings(doUpdateSettings(t, h, map[string]any{"site_name": "Channel Status"}, nil), true, false)
	assertSettings(get(), true, false)
	require.Equal(t, "true", repo.values[service.SettingKeyChannelMonitorUseLegacyUI])
	require.Equal(t, "false", repo.values[service.SettingKeyChannelMonitorShowCacheRate])
	assertSettings(doUpdateSettings(t, h, map[string]any{
		"channel_monitor_use_legacy_ui":   false,
		"channel_monitor_show_cache_rate": true,
	}, nil), false, true)
	assertSettings(get(), false, true)
}

func TestDiffSettingsIncludesChannelMonitorPresentation(t *testing.T) {
	changed := diffSettings(&service.SystemSettings{ChannelMonitorShowCacheRate: true}, &service.SystemSettings{
		ChannelMonitorUseLegacyUI: true,
	}, nil, nil, UpdateSettingsRequest{})
	require.Contains(t, changed, "channel_monitor_use_legacy_ui")
	require.Contains(t, changed, "channel_monitor_show_cache_rate")
}
