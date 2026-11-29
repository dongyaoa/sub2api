package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNewAPILogWindowAvoidsDeepOffsetsAndShrinksRejectedPages(t *testing.T) {
	for _, tc := range []struct {
		name        string
		rows, maxP  int
		rejection   int
		clampedPage bool
		truncated   bool
	}{
		{name: "large exact total split before an offset cap", rows: 3102, maxP: 16, rejection: 400},
		{name: "aligned terminal page leaves headroom for verification", rows: 1600, maxP: 16, rejection: 400},
		{name: "first-page-only fork", rows: 478, maxP: 1, rejection: 422},
		{name: "silently clamps the page number", rows: 478, maxP: 1, clampedPage: true},
		{name: "serves empty pages despite an exact count", rows: 478, maxP: 1, truncated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, now := newAPICacheFixture(t)
			from, until := *now, now.Add(time.Duration(tc.rows)*time.Second)
			var rejected atomic.Int64
			svc.client.Transport = financeRoundTrip(func(req *http.Request) (*http.Response, error) {
				q := req.URL.Query()
				start, _ := strconv.ParseInt(q.Get("start_timestamp"), 10, 64)
				end, _ := strconv.ParseInt(q.Get("end_timestamp"), 10, 64)
				p, _ := strconv.Atoi(q.Get("p"))
				total := end - start + 1
				items := []newAPIUsageLog{}
				if p > tc.maxP {
					rejected.Add(1)
					switch {
					case tc.clampedPage:
						p = tc.maxP
					case tc.truncated:
						return newAPICacheResponse(req, 200, newAPIUsagePageBody(p, 100, total, items)), nil
					default:
						return newAPICacheResponse(req, tc.rejection, "page out of range"), nil
					}
				}
				for i := (p - 1) * 100; i < min(p*100, int(total)); i++ {
					at := end - int64(i)
					items = append(items, newAPIUsageLog{42, 13 + (at-from.Unix())%2, at, 2, financeFloat(1)})
				}
				return newAPICacheResponse(req, 200, newAPIUsagePageBody(p, 100, total, items)), nil
			})
			got, code := svc.scanNewAPIAccountLogs(context.Background(), "https://relay.test", "console-key", 42, from, until)
			require.Empty(t, code)
			require.Equal(t, map[int64]float64{13: float64(tc.rows / 2), 14: float64(tc.rows / 2)}, got.used)
			require.Equal(t, map[int64]float64{13: 15, 14: 15}, got.tail)
			if tc.maxP == 16 {
				require.Zero(t, rejected.Load(), "large ranges must be split before hitting the provider's deep-offset restriction")
			} else {
				require.Positive(t, rejected.Load())
			}
		})
	}
}

func TestNewAPILogWindowHandlesExplicitLimitsInFailedEnvelopes(t *testing.T) {
	for _, tc := range []struct {
		message  string
		pageOnly bool
		recover  bool
	}{
		{"The time range cannot exceed 1 day", false, true},
		{"查询时间范围不能超过 1 天", false, true},
		{"Page cannot exceed 1", true, true},
		{"Maximum page number is 1", true, true},
		{"页码过大", true, true},
		{"Too many requests. Please try again later", true, false},
		{"Permission denied", false, false},
		{"Page rate limit exceeded", true, false},
		{"请求过于频繁", false, false},
	} {
		t.Run(tc.message, func(t *testing.T) {
			svc, _, now := newAPICacheFixture(t)
			from, until := *now, now.Add(302*time.Second)
			var shrunk atomic.Bool
			svc.client.Transport = financeRoundTrip(func(req *http.Request) (*http.Response, error) {
				q := req.URL.Query()
				start, _ := strconv.ParseInt(q.Get("start_timestamp"), 10, 64)
				end, _ := strconv.ParseInt(q.Get("end_timestamp"), 10, 64)
				page, _ := strconv.Atoi(q.Get("p"))
				total := end - start + 1
				if total < 302 {
					shrunk.Store(true)
				}
				reject := total > 100
				if tc.pageOnly {
					reject = page > 1
				}
				if reject {
					body, _ := json.Marshal(map[string]any{"success": false, "message": tc.message + " secret-echo"})
					return newAPICacheResponse(req, 200, string(body)), nil
				}
				logs := []newAPIUsageLog{}
				for i := (page - 1) * 100; i < min(page*100, int(total)); i++ {
					logs = append(logs, newAPIUsageLog{42, 13, end - int64(i), 2, financeFloat(1)})
				}
				return newAPICacheResponse(req, 200, newAPIUsagePageBody(page, 100, total, logs)), nil
			})
			got, code := svc.scanNewAPIAccountLogs(context.Background(), "https://relay.test", "console-key", 42, from, until)
			require.Equal(t, tc.recover, shrunk.Load(), "do not subdivide ordinary authentication or transient errors")
			if tc.recover {
				require.Empty(t, code)
				require.Equal(t, 302.0, got.used[13])
			} else {
				require.Nil(t, got)
				require.NotEmpty(t, code)
				require.NotContains(t, code, "secret-echo")
			}
		})
	}
}

func TestNewAPILogWindowResumesTransientFailureWithoutSplitting(t *testing.T) {
	for _, status := range []int{429, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			svc, _, now := newAPICacheFixture(t)
			from, until := *now, now.Add(time.Hour)
			var alreadyFailed atomic.Bool
			svc.client.Transport = financeRoundTrip(func(req *http.Request) (*http.Response, error) {
				p, _ := strconv.Atoi(req.URL.Query().Get("p"))
				if p == 2 && alreadyFailed.CompareAndSwap(false, true) {
					return newAPICacheResponse(req, status, "temporary"), nil
				}
				logs := []newAPIUsageLog{}
				for i := (p - 1) * 100; i < min(p*100, 101); i++ {
					logs = append(logs, newAPIUsageLog{42, 13, from.Add(time.Minute).Unix(), 2, financeFloat(3)})
				}
				return newAPICacheResponse(req, 200, newAPIUsagePageBody(p, 100, 101, logs)), nil
			})
			s := &newAPIUsageScan{from: from, until: until, nextPage: 1}
			got, code := svc.resumeNewAPIAccountLogs(context.Background(), "https://relay.test", "console-key", 42, s)
			require.Nil(t, got)
			require.Equal(t, "newapi_usage_incomplete", code)
			require.Nil(t, s.parts)
			require.Equal(t, 2, s.nextPage)
			got, code = svc.resumeNewAPIAccountLogs(context.Background(), "https://relay.test", "console-key", 42, s)
			require.Empty(t, code)
			require.Equal(t, 303.0, got.used[13])
		})
	}
}

func TestNewAPILogWindowRequiresAttributableCharges(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		quota       int
		valid       bool
	}{
		{"explicitly unkeyed no-cost notice", `"token_id":0,`, 0, true},
		{"cannot attribute unkeyed charge", `"token_id":0,`, 7, false},
		{"missing ID", "", 0, false},
		{"missing ID for charge", "", 7, false},
		{"null ID", `"token_id":null,`, 0, false},
		{"negative ID", `"token_id":-1,`, 7, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, now := newAPICacheFixture(t)
			at := now.Unix()
			svc.client.Transport = financeRoundTrip(func(req *http.Request) (*http.Response, error) {
				body := fmt.Sprintf(`{"success":true,"data":{"page":1,"page_size":100,"total":2,"items":[{"user_id":42,"token_id":13,"created_at":%d,"type":2,"quota":5},{"user_id":42,%s"created_at":%d,"type":2,"quota":%d}]}}`, at, tc.extra, at, tc.quota)
				return newAPICacheResponse(req, http.StatusOK, body), nil
			})
			got, code := svc.scanNewAPIAccountLogs(context.Background(), "https://relay.test", "console-key", 42, *now, now.Add(time.Minute))
			if tc.valid {
				require.Empty(t, code)
				require.Equal(t, map[int64]float64{13: 5}, got.used)
			} else {
				require.NotEmpty(t, code)
				require.Nil(t, got)
			}
		})
	}
}
