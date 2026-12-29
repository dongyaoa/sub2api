package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"time"
)

// A public endpoint can route back to a different replica. Only an opaque,
// single-use reference crosses HTTP. The gateway authenticates the key as usual.
const monitorProbeHeader = "X-Sub2api-Monitor-Probe"

type ChannelMonitorProbeCache interface {
	StoreMonitorProbe(context.Context, string, []int64, time.Duration) error
	ConsumeMonitorProbe(context.Context, string) ([]int64, error)
}

type monitorProbePermit struct {
	cache   ChannelMonitorProbeCache
	keyID   int64
	groupID int64
	ids     []int64
}

func monitorProbeCacheKey(keyID, groupID int64, token string) string {
	return fmt.Sprintf("%d:%d:%s", keyID, groupID, token)
}

func (p *monitorProbePermit) issue(ctx context.Context, headers map[string]string) error {
	token := rand.Text()
	if p.cache == nil || p.cache.StoreMonitorProbe(ctx, monitorProbeCacheKey(p.keyID, p.groupID, token), p.ids, monitorRequestTimeout) != nil {
		return errors.New("unable to register monitor probe exclusions")
	}
	headers[monitorProbeHeader] = token
	return nil
}

// BindMonitorProbe consumes the reference before any upstream request is built.
// A presented but expired or invalid permit must not fall back to normal routing.
func (s *APIKeyService) BindMonitorProbe(req *http.Request, key *APIKey) (context.Context, bool) {
	token := req.Header.Get(monitorProbeHeader)
	if token == "" {
		return req.Context(), true
	}
	req.Header.Del(monitorProbeHeader)
	cache, ok := s.cache.(ChannelMonitorProbeCache)
	if !ok || req.Method != http.MethodPost || len(token) < 26 || len(token) > 64 || key.GroupID == nil {
		return nil, false
	}
	ids, err := cache.ConsumeMonitorProbe(req.Context(), monitorProbeCacheKey(key.ID, *key.GroupID, token))
	if err != nil || len(ids) == 0 {
		return nil, false
	}
	return withMonitorProbeExclusions(req.Context(), *key.GroupID, ids), true
}

type monitorProbeContextKey struct{}
type monitorProbeExclusions struct {
	groupID int64
	ids     []int64
}

func withMonitorProbeExclusions(ctx context.Context, groupID int64, ids []int64) context.Context {
	return context.WithValue(ctx, monitorProbeContextKey{}, monitorProbeExclusions{groupID, ids})
}

func mergeMonitorProbeExclusions(ctx context.Context, groupID *int64, failed map[int64]struct{}) map[int64]struct{} {
	probe, ok := ctx.Value(monitorProbeContextKey{}).(monitorProbeExclusions)
	if !ok || groupID == nil || *groupID != probe.groupID {
		return failed
	}
	// Retry state only records real failures. Reapply probe exclusions on every pass.
	excluded := make(map[int64]struct{}, len(probe.ids)+len(failed))
	maps.Copy(excluded, failed)
	for _, id := range probe.ids {
		excluded[id] = struct{}{}
	}
	return excluded
}
