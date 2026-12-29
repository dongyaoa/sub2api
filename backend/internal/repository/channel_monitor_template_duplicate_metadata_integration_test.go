//go:build integration

package repository

import (
	"context"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/channelmonitor"
	"github.com/Wei-Shaw/sub2api/ent/channelmonitorrequesttemplate"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestApplyChannelMonitorTemplatePreservesDuplicateOperationMetadata(t *testing.T) {
	tx := testEntTx(t)
	ctx := dbent.NewTxContext(context.Background(), tx)
	client := tx.Client()
	const exclusions = `{"group_id":7,"rules":[{"account_id":42,"models":[]}]}`

	template, err := client.ChannelMonitorRequestTemplate.Create().
		SetName("duplicate-metadata-template").
		SetProvider(channelmonitorrequesttemplate.ProviderOpenai).
		SetAPIMode(service.MonitorAPIModeResponses).
		SetExtraHeaders(map[string]string{
			"User-Agent": "template-client",
			service.ChannelMonitorProbeExclusionsMetadataKey: "must not overwrite monitor rules",
		}).
		SetBodyOverrideMode(service.MonitorBodyOverrideModeOff).
		Save(ctx)
	require.NoError(t, err)

	monitor, err := client.ChannelMonitor.Create().
		SetName("duplicate-copy").
		SetProvider(channelmonitor.ProviderOpenai).
		SetAPIMode(service.MonitorAPIModeResponses).
		SetEndpoint("https://api.example.com").
		SetAPIKeyEncrypted("encrypted-key").
		SetPrimaryModel("gpt-5.4-mini").
		SetIntervalSeconds(60).
		SetCreatedBy(1).
		SetTemplateID(template.ID).
		SetExtraHeaders(map[string]string{
			"X-Original": "replaced",
			service.ChannelMonitorDuplicateOperationIDMetadataKey: "operation-digest",
			service.ChannelMonitorProbeExclusionsMetadataKey:      exclusions,
		}).
		Save(ctx)
	require.NoError(t, err)

	repo := NewChannelMonitorRequestTemplateRepository(integrationEntClient, integrationDB)
	affected, err := repo.ApplyToMonitors(ctx, template.ID, []int64{monitor.ID})
	require.NoError(t, err)
	require.Equal(t, int64(1), affected)

	stored, err := client.ChannelMonitor.Get(ctx, monitor.ID)
	require.NoError(t, err)
	require.Equal(t, "template-client", stored.ExtraHeaders["User-Agent"])
	require.NotContains(t, stored.ExtraHeaders, "X-Original")
	require.Equal(t, "operation-digest", stored.ExtraHeaders[service.ChannelMonitorDuplicateOperationIDMetadataKey])
	require.Equal(t, exclusions, stored.ExtraHeaders[service.ChannelMonitorProbeExclusionsMetadataKey])

	runtimeMonitor := entToServiceMonitor(stored)
	require.Equal(t, "operation-digest", runtimeMonitor.DuplicateOperationID)
	require.Equal(t, int64(7), runtimeMonitor.ProbeExclusionGroupID)
	require.Equal(t, []service.MonitorProbeExclusion{{AccountID: 42, Models: []string{}}}, runtimeMonitor.ProbeExclusions)
	require.Equal(t, map[string]string{"User-Agent": "template-client"}, runtimeMonitor.ExtraHeaders)
}
