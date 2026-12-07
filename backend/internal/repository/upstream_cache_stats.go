package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Keep both time restrictions explicit so PostgreSQL can prune partitions on
// either side and use the existing ledger target/time and usage-log indexes.
// The ledger records the upstream used at the time of the call; matching the
// current supplier and identity prevents a replaced Key from inheriting hits.
const upstreamCacheStatsSQL = `WITH samples AS (
 SELECT l.target_id, ul.created_at, ul.upstream_prompt_tokens AS prompt,
        ul.upstream_cache_read_tokens AS hits,
        ul.upstream_prompt_tokens >= 0 AND ul.upstream_cache_read_tokens BETWEEN 0 AND ul.upstream_prompt_tokens AS reported
 FROM upstream_finance_ledger l
 JOIN upstream_targets t ON t.id=l.target_id AND t.deleted_at IS NULL
   AND l.supplier_id IS NOT DISTINCT FROM t.supplier_id AND l.created_at>=t.profit_identity_since
 JOIN usage_logs ul ON ul.id=l.usage_id AND ul.created_at=l.created_at
 WHERE l.target_id=ANY($1::bigint[]) AND l.created_at >= $2 AND l.created_at < $3
   AND ul.created_at >= $2 AND ul.created_at < $3 AND ul.upstream_cache_business IS TRUE
)
SELECT target_id, COUNT(*), COUNT(*) FILTER (WHERE reported),
       COALESCE(SUM(prompt) FILTER (WHERE reported),0),
       COALESCE(SUM(hits) FILTER (WHERE reported),0),
       MAX(created_at) FILTER (WHERE reported)
FROM samples GROUP BY target_id`

func (r *upstreamCenterRepository) ListUpstreamCacheStats(ctx context.Context, targetIDs []int64, from, to time.Time) (map[int64]service.UpstreamCacheStats, error) {
	result := make(map[int64]service.UpstreamCacheStats)
	if len(targetIDs) == 0 {
		return result, nil
	}
	if d := to.Sub(from); d <= 0 || d > 15*time.Minute {
		return nil, fmt.Errorf("upstream cache stats window must be at most 15 minutes")
	}
	rows, err := r.db.QueryContext(ctx, upstreamCacheStatsSQL, pq.Array(targetIDs), from, to)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var stats service.UpstreamCacheStats
		if err := rows.Scan(&id, &stats.RequestCount, &stats.ReportedCount, &stats.PromptTokens, &stats.CacheReadTokens, &stats.LastReportedAt); err != nil {
			return nil, err
		}
		result[id] = stats
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
