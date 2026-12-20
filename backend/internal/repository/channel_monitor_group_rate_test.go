//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAssignMonitorGroupRatesMatchesCurrentPlatformAndName(t *testing.T) {
	monitors := []*service.ChannelMonitor{
		{Provider: "openai", GroupName: "Standard"},
		{Provider: "anthropic", GroupName: "Standard"},
		{Provider: "openai", GroupName: "Missing"},
		{Provider: "openai", GroupName: ""},
	}
	groups := []*dbent.Group{
		{ID: 8, Name: "Standard", Platform: "openai", RateMultiplier: 0.35},
		{ID: 9, Name: "Standard", Platform: "anthropic", RateMultiplier: 1.2},
	}

	assignMonitorGroupRates(monitors, groups)

	require.NotNil(t, monitors[0].GroupRateMultiplier)
	require.EqualValues(t, 8, monitors[0].ResolvedGroupID)
	require.InDelta(t, 0.35, *monitors[0].GroupRateMultiplier, 1e-12)
	require.NotNil(t, monitors[1].GroupRateMultiplier)
	require.EqualValues(t, 9, monitors[1].ResolvedGroupID)
	require.InDelta(t, 1.2, *monitors[1].GroupRateMultiplier, 1e-12)
	require.Nil(t, monitors[2].GroupRateMultiplier)
	require.Zero(t, monitors[2].ResolvedGroupID)
	require.Nil(t, monitors[3].GroupRateMultiplier)
}

func TestChannelMonitorGroupCacheRates90m(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &channelMonitorRepository{db: db}
	mock.ExpectQuery(`SELECT ul.group_id, SUM\(ul.input_tokens\), SUM\(ul.cache_creation_tokens\), SUM\(ul.cache_read_tokens\).*ul.group_id = ANY\(\$1\) AND ul.created_at >= NOW\(\) - INTERVAL '90 minutes' AND ul.created_at < NOW\(\) AND ul.actual_cost > 0 GROUP BY ul.group_id`).
		WithArgs("{5,8,9,11}").
		WillReturnRows(sqlmock.NewRows([]string{"group_id", "input", "creation", "read"}).
			AddRow(5, 150, 100, 750).
			AddRow(8, 0, 0, 0).
			AddRow(9, 300, 0, 0))

	rates, err := repo.GroupCacheRates90m(context.Background(), []int64{5, 8, 9, 11})
	require.NoError(t, err)
	require.Equal(t, map[int64]float64{5: 0.75, 9: 0}, rates)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestChannelMonitorTimelinePartitionsModels(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &channelMonitorRepository{db: db}
	now := time.Now().UTC()
	mock.ExpectQuery(`CROSS JOIN LATERAL .*monitor_id = t.monitor_id AND model = t.model ORDER BY checked_at DESC, id DESC LIMIT \$3`).
		WithArgs("{3,3}", `{"pro","flash"}`, 45).
		WillReturnRows(sqlmock.NewRows([]string{"monitor_id", "model", "status", "latency_ms", "ping_latency_ms", "checked_at"}).
			AddRow(3, "flash", "failed", nil, nil, now).
			AddRow(3, "flash", "operational", 250, 2, now.Add(-time.Minute)).
			AddRow(3, "pro", "degraded", 6000, 12, now))
	history, err := repo.ListRecentHistoryForMonitors(context.Background(), map[int64][]string{3: {"pro", "flash", " "}}, 45)
	require.NoError(t, err)
	require.Len(t, history[3]["flash"], 2)
	require.Nil(t, history[3]["flash"][0].LatencyMs)
	require.Equal(t, 250, *history[3]["flash"][1].LatencyMs)
	require.Len(t, history[3]["pro"], 1)
	require.Equal(t, "degraded", history[3]["pro"][0].Status)
	require.NoError(t, mock.ExpectationsWereMet())
}
