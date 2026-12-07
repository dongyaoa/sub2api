package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestUpstreamCacheStatsBatchQueriesOnce(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	r := &upstreamCenterRepository{db: db}
	ctx := context.Background()
	to := time.Now().UTC()
	from := to.Add(-15 * time.Minute)
	targets := make([]int64, 1000)
	for i := range targets {
		targets[i] = int64(i + 1)
	}
	empty, err := r.ListUpstreamCacheStats(ctx, nil, from, to)
	require.NoError(t, err)
	require.Empty(t, empty)
	_, err = r.ListUpstreamCacheStats(ctx, targets, from.Add(-time.Second), to)
	require.Error(t, err)
	mock.ExpectQuery("WITH samples AS").WithArgs(sqlmock.AnyArg(), from, to).
		WillReturnRows(sqlmock.NewRows([]string{"target", "requests", "reported", "prompt", "hits", "last"}).
			AddRow(8, 3, 0, 0, 0, nil))
	rows, err := r.ListUpstreamCacheStats(ctx, targets, from, to)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, int64(3), rows[8].RequestCount)
	require.Zero(t, rows[8].ReportedCount)
	require.Nil(t, rows[8].LastReportedAt)
	require.NoError(t, mock.ExpectationsWereMet(), "no per-Key reads")
}

func TestUpstreamCacheStatsPostgresWeightedRawBusinessAndBinding(t *testing.T) {
	db, ctx, _ := upstreamStorageTestDB(t)
	to := time.Now().UTC().Truncate(time.Second)
	from := to.Add(-15 * time.Minute)
	boundary := from.Add(10 * time.Minute)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`UPDATE upstream_targets SET profit_identity_since=$1`, from.Add(-time.Hour))
	exec(`INSERT INTO upstream_account_bindings (target_id,account_id,supplier_id,target_name,valid_from,valid_until)
VALUES (1,101,1,'first key',$1,$2),(2,101,NULL,'second key',$2,NULL),
       (1,102,1,'first key',$1,NULL),(3,103,2,'archived key',$1,NULL)`, from.Add(-time.Hour), boundary)
	// A non-zero legacy *billing* cache count must not be mistaken for a raw sample.
	exec(`INSERT INTO usage_logs(id,account_id,user_id,api_key_id,request_id,model,billing_type,created_at,actual_cost,total_cost,cache_read_tokens)
VALUES (500,101,1,1,'legacy','example',0,$1,1,1,999)`, from)
	migration, err := migrations.FS.ReadFile("287_upstream_business_cache_usage.sql")
	require.NoError(t, err)
	exec(string(migration))
	insert := func(id, account int64, at time.Time, business, prompt, hits any) {
		t.Helper()
		exec(`INSERT INTO usage_logs(id,account_id,user_id,api_key_id,model,billing_type,created_at,actual_cost,total_cost,
                    cache_read_tokens,upstream_cache_business,upstream_prompt_tokens,upstream_cache_read_tokens)
VALUES ($1,$2,1,1,'example',0,$3,0,0,999,$4,$5,$6)`, id, account, at, business, prompt, hits)
	}
	insert(501, 101, from.Add(-time.Microsecond), true, 100, 100)
	insert(502, 101, from, true, 10000, 8000)
	insert(503, 102, from.Add(time.Minute), true, 100, 0)
	insert(504, 101, from.Add(2*time.Minute), true, nil, nil)
	insert(505, 101, from.Add(3*time.Minute), false, 500, 500)
	insert(506, 101, boundary, true, 200, 0)
	insert(507, 102, to, true, 100, 50)
	insert(508, 103, from, true, 100, 50)
	insert(509, 999, from, true, 100, 50)
	insert(510, 102, from, true, 10, 30)                  // Invalid pair cannot inflate hits.
	insert(511, 102, from.Add(4*time.Minute), true, 0, 0) // Explicit no-input report.
	r := &upstreamCenterRepository{db: db}
	got, err := r.ListUpstreamCacheStats(ctx, []int64{1, 2, 3, 4}, from, to)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, int64(5), got[1].RequestCount)
	require.Equal(t, int64(3), got[1].ReportedCount)
	require.Equal(t, int64(10100), got[1].PromptTokens)
	require.Equal(t, int64(8000), got[1].CacheReadTokens)
	require.NotNil(t, got[1].LastReportedAt)
	require.True(t, from.Add(4*time.Minute).Equal(*got[1].LastReportedAt))
	require.Equal(t, int64(1), got[2].ReportedCount)
	require.Equal(t, int64(200), got[2].PromptTokens)
	require.Zero(t, got[2].CacheReadTokens)
	exec(`UPDATE upstream_targets SET api_key_fingerprint='replacement' WHERE id=1`)
	got, err = r.ListUpstreamCacheStats(ctx, []int64{1, 2}, from, to)
	require.NoError(t, err)
	require.NotContains(t, got, int64(1), "old credential's traffic is not a cache sample of the new Key")
	require.Contains(t, got, int64(2))
}

// Exercise the real insert statements against all deployed usage_logs columns,
// FKs, uniqueness constraints and attribution triggers. The service keeps its
// raw observation private so other packages cannot manufacture one; supply the
// three already-prepared raw bindings explicitly for the populated batch case.
func assertUpgradedRawCacheUsageInserts(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	const id int64 = 93001 // bound Key, account and user from the upgrade fixture
	now := time.Now().UTC().Truncate(time.Microsecond)
	logFor := func(request string) *service.UsageLog {
		return &service.UsageLog{UserID: id, APIKeyID: id, AccountID: id, GroupID: new(id), Model: "cache-usage-fixture", RequestID: request, CreatedAt: now}
	}
	r := &usageLogRepository{sql: db}
	inserted, err := r.createSingle(ctx, db, logFor("cache.single.null"))
	require.NoError(t, err)
	require.True(t, inserted)
	marked := func(req string, prompt, hit any) usageLogInsertPrepared {
		prepared := prepareUsageLogInsert(logFor(req))
		prepared.args[58], prepared.args[59], prepared.args[60] = true, prompt, hit
		return prepared
	}
	batch := map[string]usageLogInsertPrepared{}
	keys := make([]string, 0, 2)
	for _, prepared := range []usageLogInsertPrepared{marked("cache.batch.hit", int64(300), int64(250)), marked("cache.batch.missing", nil, nil)} {
		key := usageLogBatchKey(prepared.requestID, id)
		keys = append(keys, key)
		batch[key] = prepared
	}
	written, _, _, err := r.batchInsertUsageLogs(db, keys, batch)
	require.NoError(t, err)
	require.Len(t, written, 2)
	for _, key := range keys {
		require.True(t, written[key])
	}
	best := marked("cache.best-effort.miss", int64(100), int64(0))
	query, args := buildUsageLogBestEffortInsertQuery([]usageLogInsertPrepared{best})
	_, err = db.ExecContext(ctx, query, args...)
	require.NoError(t, err)
	require.NoError(t, execUsageLogInsertNoResult(ctx, db, marked("cache.no-result.hit", int64(600), int64(100))))
	// Replay must not duplicate either the observation or its ledger row.
	inserted, err = r.createSingle(ctx, db, logFor("cache.single.null"))
	require.NoError(t, err)
	require.False(t, inserted)
	var empty, missing, actualZero bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT
  EXISTS(SELECT 1 FROM usage_logs WHERE request_id='cache.single.null' AND upstream_cache_business IS NULL AND upstream_prompt_tokens IS NULL AND upstream_cache_read_tokens IS NULL),
  EXISTS(SELECT 1 FROM usage_logs WHERE request_id='cache.batch.missing' AND upstream_cache_business IS TRUE AND upstream_prompt_tokens IS NULL AND upstream_cache_read_tokens IS NULL),
  EXISTS(SELECT 1 FROM usage_logs WHERE request_id='cache.best-effort.miss' AND upstream_cache_business IS TRUE AND upstream_prompt_tokens=100 AND upstream_cache_read_tokens=0)`).Scan(&empty, &missing, &actualZero))
	require.True(t, empty && missing && actualZero)
	stats, err := (&upstreamCenterRepository{db: db}).ListUpstreamCacheStats(ctx, []int64{id}, now.Add(-time.Minute), now.Add(time.Second))
	require.NoError(t, err)
	require.Equal(t, int64(4), stats[id].RequestCount)
	require.Equal(t, int64(3), stats[id].ReportedCount)
	require.Equal(t, int64(1000), stats[id].PromptTokens)
	require.Equal(t, int64(350), stats[id].CacheReadTokens)
}
