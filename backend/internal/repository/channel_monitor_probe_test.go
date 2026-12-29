//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorProbeRedisPermitConsumedOnceAndExpires(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()
	cache := &apiKeyCache{rdb: client}
	ctx := context.Background()
	require.NoError(t, cache.StoreMonitorProbe(ctx, "first", []int64{12, 13}, time.Minute))
	ids, err := cache.ConsumeMonitorProbe(ctx, "first")
	require.NoError(t, err)
	require.Equal(t, []int64{12, 13}, ids)
	_, err = cache.ConsumeMonitorProbe(ctx, "first")
	require.ErrorIs(t, err, redis.Nil)
	require.NoError(t, cache.StoreMonitorProbe(ctx, "second", []int64{13}, time.Minute))
	mr.FastForward(time.Minute)
	_, err = cache.ConsumeMonitorProbe(ctx, "second")
	require.ErrorIs(t, err, redis.Nil)
}
