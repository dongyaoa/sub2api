package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

// Resolve current membership in one query, including temporarily disabled accounts.
// Never load upstream credentials or include the local key in the result.
func (r *channelMonitorRepository) ResolveProbeGroup(ctx context.Context, apiKey string) (*service.MonitorProbeGroup, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT k.id, g.id, g.name, COALESCE(a.id,0), COALESCE(a.name,''), COALESCE(a.platform,'')
		FROM api_keys k JOIN groups g ON g.id=k.group_id AND g.deleted_at IS NULL
		LEFT JOIN account_groups ag ON ag.group_id=g.id
		LEFT JOIN accounts a ON a.id=ag.account_id AND a.deleted_at IS NULL
		WHERE k.key=$1 AND k.deleted_at IS NULL
		ORDER BY ag.priority, a.priority, a.id`, apiKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	group := &service.MonitorProbeGroup{Accounts: []service.MonitorProbeAccount{}}
	for rows.Next() {
		var a service.MonitorProbeAccount
		if err := rows.Scan(&group.KeyID, &group.GroupID, &group.GroupName, &a.AccountID, &a.Name, &a.Platform); err != nil {
			return nil, err
		}
		if a.AccountID > 0 {
			group.Accounts = append(group.Accounts, a)
		}
	}
	return group, rows.Err()
}

var _ service.ChannelMonitorProbeCache = (*apiKeyCache)(nil)

const monitorProbePrefix = "channel_monitor:probe:"

func (c *apiKeyCache) StoreMonitorProbe(ctx context.Context, key string, ids []int64, ttl time.Duration) error {
	payload, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, monitorProbePrefix+key, payload, ttl).Err()
}

// Atomic consume also on Redis versions predating GETDEL.
var consumeMonitorProbe = redis.NewScript(`
	local value = redis.call('GET', KEYS[1])
	if value then redis.call('DEL', KEYS[1]) end
	return value`)

func (c *apiKeyCache) ConsumeMonitorProbe(ctx context.Context, key string) ([]int64, error) {
	raw, err := consumeMonitorProbe.Run(ctx, c.rdb, []string{monitorProbePrefix + key}).Text()
	if err != nil {
		return nil, err
	}
	var ids []int64
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, err
	}
	return ids, nil
}
