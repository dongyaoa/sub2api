//go:build unit

package repository

import (
	"strings"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorDuplicateOperationMetadataStaysOutOfRuntimeHeaders(t *testing.T) {
	monitor := &service.ChannelMonitor{
		ExtraHeaders:         map[string]string{"User-Agent": "Codex"},
		DuplicateOperationID: "operation-digest",
	}

	persisted, err := channelMonitorHeadersForPersistence(monitor)
	require.NoError(t, err)
	require.Equal(t, "operation-digest", persisted[service.ChannelMonitorDuplicateOperationIDMetadataKey])
	require.Equal(t, "Codex", persisted["User-Agent"])
	require.NotContains(t, monitor.ExtraHeaders, service.ChannelMonitorDuplicateOperationIDMetadataKey)

	restored := entToServiceMonitor(&dbent.ChannelMonitor{ExtraHeaders: persisted})
	require.Equal(t, "operation-digest", restored.DuplicateOperationID)
	require.Equal(t, map[string]string{"User-Agent": "Codex"}, restored.ExtraHeaders)
	require.NotContains(t, restored.ExtraHeaders, service.ChannelMonitorDuplicateOperationIDMetadataKey)
	require.Equal(t, "operation-digest", persisted[service.ChannelMonitorDuplicateOperationIDMetadataKey], "decoding must not mutate the ent row")
}

func TestChannelMonitorProbeExclusionsPersistSeparatelyFromRequestHeaders(t *testing.T) {
	const key = service.ChannelMonitorProbeExclusionsMetadataKey
	monitor := &service.ChannelMonitor{
		ExtraHeaders: map[string]string{
			"User-Agent": "probe",
			strings.ToUpper(service.ChannelMonitorDuplicateOperationIDMetadataKey): "forged",
			strings.ToUpper(key): "forged",
		},
		DuplicateOperationID:  "operation-digest",
		ProbeExclusionGroupID: 7,
		ProbeExclusions: []service.MonitorProbeExclusion{
			{AccountID: 1, Models: []string{"gpt-5.4", "gpt-5.4-mini"}},
			{AccountID: 2, Models: []string{}},
		},
	}
	headers, err := channelMonitorHeadersForPersistence(monitor)
	require.NoError(t, err)
	require.Len(t, headers, 3)
	require.JSONEq(t, `{"group_id":7,"rules":[{"account_id":1,"models":["gpt-5.4","gpt-5.4-mini"]},{"account_id":2,"models":[]}]}`, headers[key])
	require.Equal(t, "forged", monitor.ExtraHeaders[strings.ToUpper(key)])

	headers[strings.ToUpper(key)] = headers[key]
	delete(headers, key)
	restored := entToServiceMonitor(&dbent.ChannelMonitor{ExtraHeaders: headers})
	require.False(t, restored.ProbeExclusionsInvalid)
	require.Equal(t, monitor.ProbeExclusionGroupID, restored.ProbeExclusionGroupID)
	require.Equal(t, monitor.ProbeExclusions, restored.ProbeExclusions)
	require.Equal(t, "operation-digest", restored.DuplicateOperationID)
	require.Equal(t, map[string]string{"User-Agent": "probe"}, restored.ExtraHeaders)
	template := entToServiceTemplate(&dbent.ChannelMonitorRequestTemplate{ExtraHeaders: headers})
	require.Equal(t, restored.ExtraHeaders, template.ExtraHeaders)

	restored.ProbeExclusions = []service.MonitorProbeExclusion{}
	cleared, err := channelMonitorHeadersForPersistence(restored)
	require.NoError(t, err)
	require.NotContains(t, cleared, key)
	require.Equal(t, "operation-digest", cleared[service.ChannelMonitorDuplicateOperationIDMetadataKey])
}

func TestChannelMonitorProbeExclusionsRejectCorruptMetadata(t *testing.T) {
	const key = service.ChannelMonitorProbeExclusionsMetadataKey
	const valid = `{"group_id":7,"rules":[{"account_id":2,"models":[]}]}`
	for _, headers := range []map[string]string{
		{key: "broken"},
		{key: `{"group_id":7,"rules":[]}`},
		{key: `{"rules":[{"account_id":2,"models":[]}]}`},
		{key: `{"group_id":7,"rules":[{"account_id":0,"models":[]}]}`},
		{key: `{"group_id":7,"rules":[{"account_id":2}]}`},
		{key: `{"group_id":7,"rules":[{"account_id":2,"models":null}]}`},
		{key: `{"group_id":7,"rules":[{"account_id":2,"models":[" "]}]}`},
		{key: valid, strings.ToUpper(key): valid},
	} {
		monitor := entToServiceMonitor(&dbent.ChannelMonitor{ExtraHeaders: headers})
		require.True(t, monitor.ProbeExclusionsInvalid, "%v", headers)
		require.Empty(t, monitor.ProbeExclusions)
		require.Empty(t, monitor.ExtraHeaders)
		_, err := channelMonitorHeadersForPersistence(monitor)
		require.Error(t, err, "an unrelated edit must not silently erase corrupt exclusions")
	}
}
