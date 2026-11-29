package service

import (
	"context"
	"sync/atomic"
	"time"
)

const (
	newAPIUsageOverlap          = 30 * time.Second
	newAPIUsageReconcileEvery   = 15 * time.Minute
	newAPIUsageReconcileTimeout = 2 * time.Second
	newAPIUsageReconcilePages   = 16
)

// Recheck a frozen prefix before the live overlap. Incoming deltas never
// replace any part of this prefix. The reference is an aggregate per Key at
// that exact boundary, not an account total or a copy of individual logs.
type newAPIUsageReconciliation struct {
	scan      *newAPIUsageScan
	reference map[int64]float64
}

type newAPIReconcileBudgetKey struct{}

// Page workers run concurrently. Optional historical checks share the regular
// origin throttle but leave a reserve for present-day deltas and other Keys.
func (s *UpstreamFinanceService) allowNewAPIUsagePage(ctx context.Context, base string) bool {
	if budget, ok := ctx.Value(newAPIReconcileBudgetKey{}).(*atomic.Int32); ok {
		return budget.Add(-1) >= 0 && s.allowNewAPILogReadUpTo(base, 80)
	}
	return s.allowNewAPILogRead(base)
}

// Replace the contribution of one verified interval without mutating maps
// returned to other concurrent callers. Reject impossible/oversized totals.
func replaceNewAPIUsage(all, before, after map[int64]float64) (map[int64]float64, bool) {
	next := make(map[int64]float64, len(all))
	for id, quota := range all {
		next[id] = quota
	}
	for id, quota := range before {
		value := next[id] - quota
		if !newAPIQuota(&value, false) {
			return nil, false
		}
		if value == 0 {
			delete(next, id)
		} else {
			next[id] = value
		}
	}
	for id, quota := range after {
		value := next[id] + quota
		if !newAPIQuota(&value, false) {
			return nil, false
		}
		next[id] = value
	}
	return next, len(next) <= newAPIUsageMaxTokens
}

// Called only by the cache entry's single owner after a live delta succeeded.
// A slow, rate-limited or incomplete historical check can never mark that
// delta as failed. Resume its verified pages on a later successful poll.
func (s *UpstreamFinanceService) reconcileNewAPIUsage(ctx context.Context, base, key string, userID int64, day time.Time, entry *newAPIUsageCacheEntry) {
	live := entry.baseline
	now := s.now()
	if ctx.Err() != nil || now.Sub(live.fullScanAt) < newAPIUsageReconcileEvery {
		return
	}
	if entry.reconciliation == nil {
		boundary := live.until.Add(-newAPIUsageOverlap)
		if !boundary.After(day) {
			return
		}
		reference, ok := replaceNewAPIUsage(live.used, live.tail, nil)
		if !ok {
			return
		}
		entry.reconciliation = &newAPIUsageReconciliation{
			scan: &newAPIUsageScan{from: day, until: boundary, nextPage: 1}, reference: reference,
		}
	}
	work := entry.reconciliation
	budget := &atomic.Int32{}
	budget.Store(newAPIUsageReconcilePages)
	checkCtx, cancel := context.WithTimeout(context.WithValue(ctx, newAPIReconcileBudgetKey{}, budget), newAPIUsageReconcileTimeout)
	defer cancel()
	totals, code := s.resumeNewAPIAccountLogs(checkCtx, base, key, userID, work.scan)
	if code != "" {
		return
	}
	// Foreground may have advanced since this scan started. Replace only the
	// original prefix, keeping both later usage and the current overlap intact.
	if corrected, ok := replaceNewAPIUsage(live.used, work.reference, totals.used); ok {
		live.used = corrected
		live.fullScanAt = s.now()
	}
	entry.reconciliation = nil
}
