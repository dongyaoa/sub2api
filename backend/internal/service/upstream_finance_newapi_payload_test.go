package service

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNewAPIUsageSplitsOversizedPagesWithoutLosingKeyCosts(t *testing.T) {
	const n = 180
	for _, bulkyPage := range []int{1, 2} {
		t.Run(strconv.Itoa(bulkyPage), func(t *testing.T) {
			svc, _, clock := newAPICacheFixture(t)
			from, until := *clock, clock.Add(n*time.Second)
			padding := strings.Repeat("x", 28*1024)
			var oversized atomic.Int64
			svc.client.Transport = financeRoundTrip(func(req *http.Request) (*http.Response, error) {
				query := req.URL.Query()
				start, _ := strconv.ParseInt(query.Get("start_timestamp"), 10, 64)
				end, _ := strconv.ParseInt(query.Get("end_timestamp"), 10, 64)
				page, _ := strconv.Atoi(query.Get("p"))
				size, _ := strconv.Atoi(query.Get("page_size"))
				require.Equal(t, "/prefix/api/log/self", req.URL.Path)
				if size < 1 || page < 1 || start < from.Unix() || end >= until.Unix() || end < start {
					return newAPICacheResponse(req, 400, "{}"), nil
				}
				total := end - start + 1
				items := make([]map[string]any, 0, size)
				for stamp := end - int64((page-1)*size); stamp >= start && len(items) < size; stamp-- {
					i := int(stamp - from.Unix())
					meta := ""
					if (bulkyPage == 1 && i >= 80) || (bulkyPage == 2 && i < 80) {
						meta = padding
					}
					items = append(items, map[string]any{"user_id": 42, "token_id": 13 + i%2, "type": 2, "created_at": stamp, "quota": i + 1, "other": meta})
				}
				body, err := json.Marshal(map[string]any{"success": true, "data": map[string]any{"page": page, "page_size": size, "total": total, "items": items}})
				require.NoError(t, err)
				if len(body) > upstreamBalanceMaxBody {
					oversized.Add(1)
				}
				return newAPICacheResponse(req, 200, string(body)), nil
			})
			result, code := svc.scanNewAPIAccountLogs(context.Background(), "https://example.com/prefix", "console-key", 42, from, until)
			require.Empty(t, code)
			require.Positive(t, oversized.Load(), "exercise actual byte limit rather than the reported count")
			require.Equal(t, map[int64]float64{13: 8100, 14: 8190}, result.used)
			require.Equal(t, map[int64]float64{13: 2475, 14: 2490}, result.tail)
		})
	}
}

func TestNewAPIUsageBodyLimitKeepsOtherEndpointsAndIrreducibleLogsFailClosed(t *testing.T) {
	svc, _, clock := newAPICacheFixture(t)
	body := strings.Repeat("x", upstreamBalanceMaxBody+1)
	svc.client.Transport = financeRoundTrip(func(req *http.Request) (*http.Response, error) {
		return newAPICacheResponse(req, 200, body), nil
	})
	raw, code := svc.newAPIGet(context.Background(), "https://example.com", "/api/status", "", 0, nil)
	require.Nil(t, raw)
	require.Equal(t, "newapi_response_unsupported", code)
	got, code := svc.scanNewAPIAccountLogs(context.Background(), "https://example.com", "console-key", 42, *clock, clock.Add(time.Second))
	require.Nil(t, got)
	require.Equal(t, "newapi_usage_incomplete", code)
}
