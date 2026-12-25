package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestIntelligenceModelsPostgresNewProtocolAndPublicArtwork(t *testing.T) {
	db, ctx, repo := publicPelicanTestDB(t)
	// Real upgrades may already have public plans and saved artwork.
	legacy := publicPelicanInsertRun(t, ctx, db, 101, "pelican", "local_group", 1, "succeeded")
	migration, err := migrations.FS.ReadFile("290_intelligence_monitor_astra_63.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	for _, model := range []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-fable-5-2", "claude-sonnet-5-5-20261112"} {
		p := &service.IntelligenceMonitorPlan{PelicanEnabled: true, Name: model, Model: model, SourceType: "external", APIMode: "messages", Endpoint: "https://example.test", CreatedBy: 1, IntervalSeconds: 300, TimeoutSeconds: 600}
		require.NoError(t, repo.SavePlan(ctx, p))
		actual, err := repo.GetPlan(ctx, p.ID)
		require.NoError(t, err)
		require.Equal(t, model, actual.Model)
		require.Equal(t, "messages", actual.APIMode)
		_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_plans SET api_mode='responses' WHERE id=$1`, p.ID)
		require.Error(t, err)
	}
	groupID := int64(1)
	cfg := service.DefaultIntelligencePublicDisplay()
	cfg.Enabled, cfg.PlanIDs = true, []int64{101}
	runs := map[string]int64{service.IntelligenceMonitorModel: legacy}
	models := []string{service.IntelligenceMonitorAstra62Model, service.IntelligenceMonitorSol62Model, service.IntelligenceMonitorAstra63Model}
	for _, model := range models {
		p := &service.IntelligenceMonitorPlan{PelicanEnabled: true, Name: model, Model: model, SourceType: "local_group", GroupID: &groupID, APIMode: "responses", CreatedBy: 1, IntervalSeconds: 300, TimeoutSeconds: 600}
		require.NoError(t, repo.SavePlan(ctx, p))
		runID := publicPelicanInsertRun(t, ctx, db, p.ID, "pelican", "local_group", groupID, "succeeded")
		_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_runs SET model=$1 WHERE id=$2`, model, runID)
		require.NoError(t, err)
		cfg.PlanIDs = append(cfg.PlanIDs, p.ID)
		runs[model] = runID
	}
	require.NoError(t, repo.SavePublicDisplay(ctx, cfg))
	page, err := repo.ListPublicPelican(ctx, []int64{groupID})
	require.NoError(t, err)
	require.Len(t, page.Items, len(runs))
	for _, plan := range page.Items {
		require.Equal(t, groupID, plan.GroupID)
		require.Equal(t, runs[plan.Model], plan.LatestRun.ID)
		detail, err := repo.GetPublicPelicanRun(ctx, plan.LatestRun.ID, []int64{groupID})
		require.NoError(t, err)
		require.Equal(t, plan.Model, detail.Model)
		require.Contains(t, detail.HTML, "<svg>")
		_, err = repo.GetPublicPelicanRun(ctx, plan.LatestRun.ID, []int64{2})
		require.ErrorIs(t, err, service.ErrIntelligenceNotFound)
	}

	// Keep just the original plan published. Its sibling models still
	// belong to the same authorized group, but their artwork is now private.
	cfg.PlanIDs = []int64{101}
	require.NoError(t, repo.SavePublicDisplay(ctx, cfg))
	page, err = repo.ListPublicPelican(ctx, []int64{groupID})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, int64(101), page.Items[0].ID)
	require.Equal(t, groupID, page.Items[0].GroupID)
	require.Equal(t, legacy, page.Items[0].LatestRun.ID)
	for _, model := range models {
		_, err = repo.GetPublicPelicanRun(ctx, runs[model], []int64{groupID})
		require.ErrorIs(t, err, service.ErrIntelligenceNotFound)
	}
}
