package service

import (
	"container/list"
	"encoding/json"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

// Source is the authenticated Sub2API /v1/usage usage.today summary, scoped
// to that remote Key and its reporting day. InputTokens excludes cache use.
type UpstreamKeyDayCacheStats struct {
	InputTokens         int64     `json:"input_tokens"`
	CacheCreationTokens int64     `json:"cache_creation_tokens"`
	CacheReadTokens     int64     `json:"cache_read_tokens"`
	ObservedAt          time.Time `json:"observed_at"`
}

func sub2APIKeyDayCacheStats(today map[string]any) *UpstreamKeyDayCacheStats {
	// A JSON number must be an explicit nonnegative integer; absent/null is
	// unknown. Keep sums exactly representable in both Go and JavaScript.
	const maxSafeInteger = int64(1<<53 - 1)
	sum := int64(0)
	result := &UpstreamKeyDayCacheStats{}
	fields := [...]struct {
		name string
		dest *int64
	}{
		{"input_tokens", &result.InputTokens},
		{"cache_creation_tokens", &result.CacheCreationTokens},
		{"cache_read_tokens", &result.CacheReadTokens},
	}
	for _, field := range fields {
		number, ok := today[field.name].(json.Number)
		if !ok {
			return nil
		}
		n, err := number.Int64()
		if err != nil || n < 0 || n > maxSafeInteger-sum {
			return nil
		}
		*field.dest, sum = n, sum+n
	}
	return result
}

const sub2APIKeyDayCacheLimit = 1024
const sub2APIKeyDayCacheTTL = 150 * time.Second

type sub2APIKeyDayCacheEntry struct {
	targetID int64
	identity string
	stats    UpstreamKeyDayCacheStats
	expires  time.Time
}

// In-process, bounded, O(1) cache. No per-target goroutine, remote poll, or
// extra SQL. Across replicas only the exact committed balance observation can
// get a cached value; if another worker handled it the optional metric is absent.
type sub2APIKeyDayCache struct {
	mu    sync.Mutex
	order list.List
	byID  map[int64]*list.Element
}

func (c *sub2APIKeyDayCache) remember(id int64, identity string, stats *UpstreamKeyDayCacheStats) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.byID[id]; e != nil {
		delete(c.byID, id)
		c.order.Remove(e)
	}
	if stats == nil {
		return
	}
	if c.byID == nil {
		c.byID = make(map[int64]*list.Element)
	}
	if len(c.byID) >= sub2APIKeyDayCacheLimit {
		last := c.order.Back()
		delete(c.byID, last.Value.(sub2APIKeyDayCacheEntry).targetID)
		c.order.Remove(last)
	}
	expires := stats.ObservedAt.Add(sub2APIKeyDayCacheTTL)
	if midnight := timezone.StartOfDay(stats.ObservedAt).AddDate(0, 0, 1); midnight.Before(expires) {
		expires = midnight
	}
	c.byID[id] = c.order.PushFront(sub2APIKeyDayCacheEntry{id, identity, *stats, expires})
}

func (c *sub2APIKeyDayCache) lookup(id int64, identity string, balance *UpstreamBalanceSnapshot, now time.Time) *UpstreamKeyDayCacheStats {
	if balance == nil || balance.Status != "ok" || balance.TargetID != id || balance.SyncedAt == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.byID[id]
	if e == nil {
		return nil
	}
	entry := e.Value.(sub2APIKeyDayCacheEntry)
	if !now.Before(entry.expires) {
		c.order.Remove(e)
		delete(c.byID, id)
		return nil
	}
	// PostgreSQL timestamps use microseconds. Compare the persisted timestamp,
	// not the observation's age alone, to reject a newer different response.
	delta := balance.SyncedAt.Sub(entry.stats.ObservedAt)
	if identity != entry.identity || now.Before(entry.stats.ObservedAt) || delta <= -time.Microsecond || delta >= time.Microsecond {
		return nil
	}
	c.order.MoveToFront(e)
	return &entry.stats
}
