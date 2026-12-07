package service

import (
	"context"
	"sync"
	"time"
)

const upstreamCacheWindow = 15 * time.Minute
const upstreamCacheRefresh = 30 * time.Second

// UpstreamCacheStats reflects only attributable business requests in [AsOf-15m, AsOf).
// The two sums cover the same set of requests that provided usable native usage.
type UpstreamCacheStats struct {
	WindowMinutes   int        `json:"window_minutes"`
	RequestCount    int64      `json:"request_count"`
	ReportedCount   int64      `json:"reported_count"`
	PromptTokens    int64      `json:"prompt_tokens"`
	CacheReadTokens int64      `json:"cache_read_tokens"`
	LastReportedAt  *time.Time `json:"last_reported_at"`
	AsOf            time.Time  `json:"as_of"`
}

type upstreamCacheStatsReader interface {
	ListUpstreamCacheStats(context.Context, []int64, time.Time, time.Time) (map[int64]UpstreamCacheStats, error)
}

type upstreamCacheScope struct {
	targetID      int64
	fingerprint   string
	identitySince time.Time
}

// Each instance runs at most one bounded local read per refresh interval, only
// while an administrator is requesting the overview. Results are immutable.
type upstreamCacheStatsCache struct {
	mu       sync.Mutex
	loading  bool
	nextRead time.Time
	values   map[upstreamCacheScope]*UpstreamCacheStats
}

// Use the verified identities already loaded by the finance overview. Source
// monitors have their own target ID but can display their referenced Key's
// business traffic only while the copied upstream credentials still match.
func (s *UpstreamCenterService) attachUpstreamCacheStats(targets []*UpstreamTarget, finance *UpstreamFinanceOverviewData, now time.Time) {
	reader, ok := s.repo.(upstreamCacheStatsReader)
	if !ok || finance == nil || len(targets) == 0 {
		return
	}
	now = now.UTC()
	cache := &s.cacheStats
	cache.mu.Lock()
	refresh := !cache.loading && !now.Before(cache.nextRead)
	var scopes map[int64]upstreamCacheScope
	if refresh {
		scopes = make(map[int64]upstreamCacheScope, len(targets))
	}
	for _, t := range targets {
		t.CacheStats = nil
		identity := finance.BalanceTargets[t.ID]
		if identity == nil || identity.APIKeyFingerprint == "" || t.Provider != identity.Provider || t.APIKeyEncrypted != identity.APIKeyEncrypted || t.Endpoint != identity.Endpoint {
			continue
		}
		if t.SupplierID == nil && t.SourceTargetID != nil {
			source := finance.BalanceTargets[*t.SourceTargetID]
			if source == nil || source.SupplierID == nil || source.Provider != identity.Provider || source.APIKeyFingerprint != identity.APIKeyFingerprint || source.Endpoint != identity.Endpoint {
				continue
			}
			identity = source
		}
		scope := upstreamCacheScope{identity.ID, identity.APIKeyFingerprint, identity.ProfitIdentitySince}
		if refresh {
			scopes[identity.ID] = scope
		}
		// Show the previous window for at most one refresh cycle while a new
		// snapshot is loading. After inactivity return unavailable until refreshed.
		if old := cache.values[scope]; old != nil && now.Sub(old.AsOf) <= 2*upstreamCacheRefresh {
			t.CacheStats = old
		}
	}
	if !refresh || len(scopes) == 0 {
		cache.mu.Unlock()
		return
	}
	cache.loading = true
	cache.nextRead = now.Add(upstreamCacheRefresh)
	cache.mu.Unlock()

	// Stop cannot race the WaitGroup registration. A request cancellation
	// should not cancel a refresh shared by other open dashboards.
	s.lifecycleMu.Lock()
	if s.stopped {
		s.lifecycleMu.Unlock()
		return
	}
	s.wg.Add(1)
	s.lifecycleMu.Unlock()
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
		defer cancel()
		ids := make([]int64, 0, len(scopes))
		for id := range scopes {
			ids = append(ids, id)
		}
		rows, err := reader.ListUpstreamCacheStats(ctx, ids, now.Add(-upstreamCacheWindow), now)
		var values map[upstreamCacheScope]*UpstreamCacheStats
		if err == nil {
			values = make(map[upstreamCacheScope]*UpstreamCacheStats, len(scopes))
			for id, scope := range scopes {
				stat := rows[id]
				stat.AsOf, stat.WindowMinutes = now, int(upstreamCacheWindow/time.Minute)
				values[scope] = &stat
			}
		}
		cache.mu.Lock()
		cache.values, cache.loading = values, false
		cache.mu.Unlock()
	}()
}
