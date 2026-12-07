package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type cacheStatsTestRepo struct {
	UpstreamCenterRepository
	entered chan []int64
	release chan struct{}
	fail    atomic.Bool
}

func (r *cacheStatsTestRepo) ListUpstreamCacheStats(ctx context.Context, ids []int64, from, to time.Time) (map[int64]UpstreamCacheStats, error) {
	if to.Sub(from) != upstreamCacheWindow {
		return nil, errors.New("incorrect window")
	}
	select {
	case r.entered <- ids:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case <-r.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if r.fail.Load() {
		return nil, errors.New("database unavailable")
	}
	return map[int64]UpstreamCacheStats{1: {RequestCount: 5, ReportedCount: 4, PromptTokens: 400, CacheReadTokens: 80}}, nil
}

func TestUpstreamCacheStatsReadsDoNotBlockOverviewAndRespectSourceIdentity(t *testing.T) {
	repo := &cacheStatsTestRepo{entered: make(chan []int64, 100), release: make(chan struct{})}
	s := NewUpstreamCenterService(repo, nil, nil, nil)
	defer s.Stop()
	id, supplier := int64(1), int64(3)
	now := time.Now().UTC()
	targets := []*UpstreamTarget{
		{ID: 1, SupplierID: &supplier, Provider: "openai", Endpoint: "site", APIKeyEncrypted: "cipher1"},
		{ID: 2, SourceTargetID: &id, Provider: "openai", Endpoint: "site", APIKeyEncrypted: "cipher2"},
		{ID: 3, SourceTargetID: &id, Provider: "openai", Endpoint: "site", APIKeyEncrypted: "cipher3"},
		{ID: 4, Provider: "openai", Endpoint: "site", APIKeyEncrypted: "cipher4"},
	}
	data := &UpstreamFinanceOverviewData{BalanceTargets: map[int64]*UpstreamFinanceTarget{}}
	for _, target := range targets {
		hash := "key1"
		if target.ID == 3 {
			hash = "changed-key"
		}
		data.BalanceTargets[target.ID] = &UpstreamFinanceTarget{ID: target.ID, SupplierID: target.SupplierID, Endpoint: target.Endpoint, Provider: target.Provider, APIKeyEncrypted: target.APIKeyEncrypted, APIKeyFingerprint: hash, ProfitIdentitySince: now.Add(-time.Hour)}
	}
	s.attachUpstreamCacheStats(targets, data, now)
	select {
	case batch := <-repo.entered:
		require.ElementsMatch(t, []int64{1, 4}, batch)
	case <-time.After(time.Second):
		t.Fatal("missing batched read")
	}
	for range 20 {
		s.attachUpstreamCacheStats(targets, data, now)
	}
	require.Nil(t, targets[0].CacheStats, "cold polls never wait for the blocked database")
	select {
	case <-repo.entered:
		t.Fatal("duplicate refresh")
	default:
	}
	close(repo.release)
	wait := func() {
		require.Eventually(t, func() bool { s.cacheStats.mu.Lock(); defer s.cacheStats.mu.Unlock(); return !s.cacheStats.loading }, time.Second, time.Millisecond)
	}
	wait()
	s.attachUpstreamCacheStats(targets, data, now)
	require.Equal(t, int64(80), targets[0].CacheStats.CacheReadTokens)
	require.Equal(t, now, targets[0].CacheStats.AsOf)
	require.Same(t, targets[0].CacheStats, targets[1].CacheStats)
	require.Nil(t, targets[2].CacheStats, "a copied monitor must not inherit metrics from a different Key")
	require.Zero(t, targets[3].CacheStats.RequestCount)
	data.BalanceTargets[1].ProfitIdentitySince = now
	s.attachUpstreamCacheStats(targets, data, now.Add(time.Second))
	require.Nil(t, targets[0].CacheStats, "editing target identity immediately suppresses the old sample")
	repo.fail.Store(true)
	s.attachUpstreamCacheStats(targets, data, now.Add(upstreamCacheRefresh))
	wait()
	s.attachUpstreamCacheStats(targets, data, now.Add(upstreamCacheRefresh))
	require.Nil(t, targets[3].CacheStats, "an unsuccessful refresh is not a new zero")
}
