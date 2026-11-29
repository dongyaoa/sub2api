package service

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A real-time stream at three charges/minute grows to 4,320 account logs per
// day. A slow historical endpoint must not starve new, verifiable Key charges.
func TestNewAPIContinuousDaySpendSurvivesAfternoonHistoryFailuresAndMidnight(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	start := time.Date(2026, 11, 29, 0, 0, 0, 0, loc)
	svc, target, _ := newAPICacheFixture(t)
	var clock atomic.Int64
	svc.now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	type charge struct {
		id     int64
		second int
		quota  float64
	}
	// Key 99 is not bound to a local target. Its higher spend exposes any
	// accidental use of the account total as either registered Key's cost.
	charges := []charge{{13, 1, 2}, {14, 15, 3}, {99, 33, 47}}
	var logs []newAPIUsageLog
	for minute := 0; minute < 24*60+2; minute++ {
		for _, c := range charges {
			stamp := start.Add(time.Duration(minute)*time.Minute + time.Duration(c.second)*time.Second)
			logs = append(logs, newAPIUsageLog{UserID: 42, TokenID: c.id, CreatedAt: stamp.Unix(), Type: 2, Quota: financeFloat(c.quota)})
		}
	}
	svc.client.Transport = financeRoundTrip(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query()
		param := func(name string) (int64, error) { return strconv.ParseInt(q.Get(name), 10, 64) }
		from, err1 := param("start_timestamp")
		to, err2 := param("end_timestamp")
		page, err3 := param("p")
		size, err4 := param("page_size")
		if req.URL.Path != "/prefix/api/log/self" || q.Get("type") != "2" ||
			err1 != nil || err2 != nil || err3 != nil || err4 != nil || page <= 0 || size <= 0 || to < from || to >= clock.Load() {
			return nil, fmt.Errorf("unexpected log query: %v", q)
		}
		now := time.Unix(clock.Load(), 0).In(loc)
		// Page 1 still succeeds. The original implementation replayed the
		// failing deeper pages indefinitely and reported "usage incomplete".
		if now.Hour() >= 12 && page > 1 && from < now.Add(-2*time.Hour).Unix() {
			return newAPICacheResponse(req, http.StatusTooManyRequests, "older range rate limited"), nil
		}
		lo := sort.Search(len(logs), func(i int) bool { return logs[i].CreatedAt >= from })
		hi := sort.Search(len(logs), func(i int) bool { return logs[i].CreatedAt > to })
		n := int64(hi - lo)
		items := make([]newAPIUsageLog, 0, size)
		for j := (page - 1) * size; j < min(n, page*size); j++ {
			items = append(items, logs[hi-1-int(j)])
		}
		return newAPICacheResponse(req, 200, newAPIUsagePageBody(int(page), int(size), n, items)), nil
	})
	check := func(at time.Time, force bool) {
		t.Helper()
		clock.Store(at.Unix())
		y, m, d := at.In(loc).Date()
		day := time.Date(y, m, d, 0, 0, 0, 0, loc)
		sec := int64(at.Sub(day) / time.Second)
		for i, c := range charges[:2] {
			ctx := context.Background()
			if force && i == 0 {
				ctx = context.WithValue(ctx, newAPIUsageForceKey{}, true)
			}
			snapshot := &UpstreamBalanceSnapshot{}
			code := svc.fetchNewAPIAccountUsage(ctx, "https://example.com/prefix", "console-key", target, c.id, snapshot, day)
			require.Emptyf(t, code, "today's validated delta should be current at %s for key %d", at, c.id)
			require.NotNil(t, snapshot.DayUsed)
			n := sec / 60
			if sec%60 > int64(c.second) {
				n++
			}
			require.Equalf(t, float64(n)*c.quota, *snapshot.DayUsed, "key %d at %s", c.id, at)
			require.NotNil(t, snapshot.DaySyncedAt)
			require.True(t, snapshot.DaySyncedAt.Equal(at), "use the proven cutoff, not the wallet refresh time")
			require.True(t, snapshot.DayStart.Equal(day) && snapshot.DayEnd.Equal(day.AddDate(0, 0, 1)))
		}
	}
	for minute := 0; minute < 24*60; minute += 5 {
		at := start.Add(time.Duration(minute)*time.Minute + 56*time.Second)
		check(at, false)
		if minute == 12*60 || minute == 18*60 {
			// Force within the 30-second TTL; the first Key gained a charge in
			// the meantime, and the second must share the newly verified total.
			check(at.Add(10*time.Second), true)
		}
	}
	check(start.Add(24*time.Hour-time.Second), false)
	check(start.Add(24*time.Hour+time.Minute), false)
}

func TestNewAPIDeferredHistoryCorrectionKeepsNewKeysAndLiveOverlap(t *testing.T) {
	svc, _, now := newAPICacheFixture(t)
	day := *now
	initial := day.Add(12 * time.Hour)
	due := initial.Add(16 * time.Minute)
	var logs []newAPIUsageLog
	charge := func(id int64, at time.Time, quota float64) {
		logs = append(logs, newAPIUsageLog{UserID: 42, TokenID: id, Type: 2, CreatedAt: at.Unix(), Quota: financeFloat(quota)})
		sort.Slice(logs, func(i, j int) bool { return logs[i].CreatedAt > logs[j].CreatedAt })
	}
	// The first authoritative scan sees 100, of which 4 is in its live overlap.
	charge(13, day.Add(time.Hour), 96)
	charge(13, initial.Add(-10*time.Second), 4)
	blockAudit := false
	var auditEnds []int64
	svc.client.Transport = financeRoundTrip(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query()
		from, err := strconv.ParseInt(q.Get("start_timestamp"), 10, 64)
		if err != nil {
			return nil, err
		}
		to, err := strconv.ParseInt(q.Get("end_timestamp"), 10, 64)
		if err != nil {
			return nil, err
		}
		if from == day.Unix() && !now.Before(due) {
			auditEnds = append(auditEnds, to)
			if blockAudit {
				return newAPICacheResponse(req, 429, "history is currently rate limited"), nil
			}
		}
		items := []newAPIUsageLog{}
		for _, row := range logs {
			if row.CreatedAt >= from && row.CreatedAt <= to {
				items = append(items, row)
			}
		}
		return newAPICacheResponse(req, 200, newAPIUsagePageBody(1, 100, int64(len(items)), items)), nil
	})
	read := func(at time.Time) map[int64]float64 {
		t.Helper()
		*now = at
		total, synced, code := svc.newAPIAccountLogTotals(context.Background(), "https://example.com/prefix", "console-key", 42, day, at)
		require.Empty(t, code)
		require.True(t, synced.Equal(at))
		return total
	}
	before := read(initial)
	require.Equal(t, map[int64]float64{13: 100}, before)
	// Arrives after the first scan but claims an earlier timestamp; only an
	// audit can recover it. The 3-unit charge is inside the live overlap.
	charge(13, day.Add(2*time.Hour), 7)
	charge(13, due.Add(-time.Minute), 10)
	charge(13, due.Add(-10*time.Second), 3)
	blockAudit = true
	pending := read(due)
	require.Equal(t, map[int64]float64{13: 113}, pending)
	require.Len(t, auditEnds, 1)

	charge(14, due.Add(10*time.Second), 11)
	charge(13, due.Add(20*time.Second), 5)
	charge(14, due.Add(50*time.Second), 2)
	blockAudit = false
	repaired := read(due.Add(time.Minute))
	require.Equal(t, map[int64]float64{13: 125, 14: 13}, repaired)
	require.Len(t, auditEnds, 2)
	require.Equal(t, auditEnds[0], auditEnds[1], "resume the frozen prefix without extending its replacement boundary")
	require.Equal(t, map[int64]float64{13: 113}, pending, "corrections cannot mutate a published amount")
	require.Equal(t, map[int64]float64{13: 100}, before)

	charge(13, due.Add(75*time.Second), 1)
	require.Equal(t, map[int64]float64{13: 126, 14: 13}, read(due.Add(2*time.Minute)), "neither the prefix correction nor the overlapping tail can be counted twice")
}
