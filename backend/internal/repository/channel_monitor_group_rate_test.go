//go:build unit

package repository

import (
	"context"
	"database/sql/driver"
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

func TestChannelMonitorGroupCacheRates(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &channelMonitorRepository{db: db}
	columns := []string{"group_id", "input", "creation", "read", "users", "requests"}

	// The two windows must meet at exactly the same instant.
	var cutoff time.Time
	mock.ExpectQuery(monitorRecentQuery).
		WithArgs("{5,7,8,9,11,12}", cacheTimeArg(func(t time.Time) bool {
			cutoff = t
			return !t.IsZero()
		}), cacheTimeArg(func(t time.Time) bool { return t.Sub(cutoff) == 90*time.Minute }), 500).
		WillReturnRows(sqlmock.NewRows(columns).
			AddRow(5, 150, 100, 750, 3, 50). // enough activity at the exact thresholds
			AddRow(7, 100, 0, 0, 2, 100).    // too few users, despite many requests
			AddRow(8, 10, 10, 80, 9, 49).    // too few requests, despite many users
			AddRow(9, 300, 0, 0, 5, 120))    // genuine zero hits on an active group
	mock.ExpectQuery(monitorOlderQuery).
		WithArgs("{7,8,11,12}", cacheTimeArg(func(t time.Time) bool { return cutoff.Sub(t) == 24*time.Hour-90*time.Minute }),
			cacheTimeArg(func(t time.Time) bool { return t.Equal(cutoff) }), 500).
		WillReturnRows(sqlmock.NewRows(columns).
			AddRow(7, 50, 50, 200, 0, 0).
			AddRow(8, 600, 100, 200, 0, 0).
			AddRow(11, 0, 0, 150, 0, 0)) // group 12 has no usage all day

	rates, err := repo.GroupCacheRates(context.Background(), []int64{5, 7, 8, 9, 11, 12})
	require.NoError(t, err)
	require.Equal(t, map[int64]float64{5: 0.75, 7: 0.5, 8: 0.28, 9: 0, 11: 1}, rates)
	require.NoError(t, mock.ExpectationsWereMet())
}

type cacheTimeArg func(time.Time) bool

func (match cacheTimeArg) Match(value driver.Value) bool {
	t, ok := value.(time.Time)
	return ok && match(t)
}

const (
	monitorUsageFilter = `FROM usage_logs ul WHERE ul.group_id = ANY\(\$1\) AND ul.created_at >= \$2 AND ul.created_at < \$3 AND ul.actual_cost > 0 ` +
		`AND \(ul.input_tokens > 0 OR ul.cache_creation_tokens > 0 OR ul.cache_read_tokens > 0\) ` +
		`AND \(ul.input_tokens::bigint \+ ul.output_tokens \+ ul.cache_creation_tokens \+ ul.cache_read_tokens\) >= \$4 GROUP BY ul.group_id`
	monitorRecentQuery = `COUNT\(DISTINCT ul.user_id\), COUNT\(\*\) ` + monitorUsageFilter
	monitorOlderQuery  = `0, 0 ` + monitorUsageFilter
)

func TestChannelMonitorGroupCacheRatesSkipsUnneededHistory(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &channelMonitorRepository{db: db}
	rates, err := repo.GroupCacheRates(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, rates)

	mock.ExpectQuery(monitorRecentQuery).
		WithArgs("{4}", sqlmock.AnyArg(), sqlmock.AnyArg(), 500).
		WillReturnRows(sqlmock.NewRows([]string{"id", "input", "creation", "read", "users", "requests"}).
			AddRow(4, 100, 0, 0, 3, 50))
	rates, err = repo.GroupCacheRates(context.Background(), []int64{4})
	require.NoError(t, err)
	require.Equal(t, map[int64]float64{4: 0}, rates)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestChannelMonitorGroupCacheRatesPreservesActiveGroupsOnHistoryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &channelMonitorRepository{db: db}
	mock.ExpectQuery(monitorRecentQuery).
		WithArgs("{4,7}", sqlmock.AnyArg(), sqlmock.AnyArg(), 500).
		WillReturnRows(sqlmock.NewRows([]string{"id", "input", "creation", "read", "users", "requests"}).
			AddRow(4, 50, 0, 150, 5, 120).
			AddRow(7, 0, 0, 10, 1, 1))
	mock.ExpectQuery(monitorOlderQuery).
		WithArgs("{7}", sqlmock.AnyArg(), sqlmock.AnyArg(), 500).
		WillReturnError(context.DeadlineExceeded)
	rates, err := repo.GroupCacheRates(context.Background(), []int64{4, 7})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, map[int64]float64{4: 0.75}, rates)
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
