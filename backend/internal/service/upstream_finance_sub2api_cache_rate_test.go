//go:build unit

package service

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
)

func TestSub2APIKeyDayCacheReadsTheExistingResponseOnly(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 100, timezone.Location())
	repo := &upstreamScheduledBillingRepo{target: &UpstreamFinanceTarget{
		ID: 7, Provider: "openai", Endpoint: "https://8.8.8.8", APIKeyEncrypted: "test-only", WalletRef: "default",
	}}
	svc := NewUpstreamFinanceService(repo, financeTestCipher{}, nil, nil, nil)
	svc.now = func() time.Time { return now }
	ctx := context.Background()
	today := `"input_tokens": 30, "cache_creation_tokens": 10, "cache_read_tokens": 60`
	calls := 0
	svc.client.Transport = financeRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "/v1/usage", r.URL.Path)
		billing := strings.Replace(remoteBillingFixture(.8, now), "{", `{"group_name":"test",`, 1)
		body := `{"data":{"balance":9,"billing":` + billing + `,"usage":{"today":{` + today + `},"total":{"cache_read_tokens":999}}}}`
		return newAPICacheResponse(r, http.StatusOK, body), nil
	})
	got, err := svc.SyncBalance(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	require.NotNil(t, got.KeyDayCache)
	require.Equal(t, int64(60), got.KeyDayCache.CacheReadTokens)
	require.True(t, got.KeyDayCache.ObservedAt.Equal(now))
	require.Equal(t, 9., *got.Balance)

	// Reading detail after credentials change cannot borrow the still-fresh
	// observation, even when the test repository returns the previous balance.
	repo.target.APIKeyEncrypted = "different-key"
	got, err = svc.LatestBalance(ctx, 7)
	require.NoError(t, err)
	require.Nil(t, got.KeyDayCache)
	require.Equal(t, 1, calls)

	repo.target.APIKeyEncrypted = "test-only"
	now = now.Add(time.Second)
	today = `"input_tokens": 10, "cache_creation_tokens": 2, "cache_read_tokens": 0`
	got, err = svc.SyncBalance(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, int64(0), got.KeyDayCache.CacheReadTokens, "an explicitly reported zero is valid")
	for _, invalid := range []string{
		`"input_tokens": 10, "cache_read_tokens": 7`,
		`"input_tokens": null, "cache_creation_tokens": 0, "cache_read_tokens": 2`,
		`"input_tokens": 1, "cache_creation_tokens": 0, "cache_read_tokens": -5`,
		`"input_tokens": 9007199254740991, "cache_creation_tokens": 0, "cache_read_tokens": 1`,
	} {
		today = invalid
		now = now.Add(time.Second)
		got, err = svc.SyncBalance(ctx, 7)
		require.NoError(t, err)
		require.Equal(t, "ok", got.Status)
		require.Nil(t, got.KeyDayCache, "missing or invalid cache counters must not affect the wallet or reuse old rates")
	}
	require.Equal(t, 6, calls)
}

func TestSub2APIKeyDayCacheExpiresAndMatchesCommittedSnapshot(t *testing.T) {
	var cache sub2APIKeyDayCache
	at := time.Date(2026, 12, 7, 12, 0, 0, 123456789, timezone.Location())
	postgresAt := at.Round(time.Microsecond)
	balance := &UpstreamBalanceSnapshot{TargetID: 1, Status: "ok", SyncedAt: &postgresAt}
	sample := &UpstreamKeyDayCacheStats{InputTokens: 3, CacheCreationTokens: 2, CacheReadTokens: 1, ObservedAt: at}
	cache.remember(1, "key-a", sample)
	require.NotNil(t, cache.lookup(1, "key-a", balance, at))
	require.Nil(t, cache.lookup(1, "key-b", balance, at))
	another := at.Add(time.Second)
	balance.SyncedAt = &another
	require.Nil(t, cache.lookup(1, "key-a", balance, another), "another worker replaced the snapshot")
	balance.SyncedAt = &postgresAt
	require.Nil(t, cache.lookup(1, "key-a", balance, at.Add(sub2APIKeyDayCacheTTL)))
	midnight := timezone.StartOfDay(at).AddDate(0, 0, 1)
	sample.ObservedAt = midnight.Add(-time.Second)
	balance.SyncedAt = &sample.ObservedAt
	cache.remember(1, "key-a", sample)
	require.Nil(t, cache.lookup(1, "key-a", balance, midnight), "do not relabel yesterday's snapshot")
	for id := int64(1); id <= sub2APIKeyDayCacheLimit+1; id++ {
		cache.remember(id, "identity", sample)
	}
	require.Len(t, cache.byID, sub2APIKeyDayCacheLimit)
	require.Nil(t, cache.lookup(1, "identity", balance, sample.ObservedAt))
}
