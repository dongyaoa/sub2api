package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func deepSeekTestAccount(platform string) *Account {
	return &Account{ID: 42, Platform: platform, Type: AccountTypeAPIKey, Schedulable: true, Status: StatusActive,
		Credentials: map[string]any{"api_key": "upstream-test-key", "base_url": "https://relay.example/proxy/v1"}}
}

func TestDeepSeekToolBothSchedulers(t *testing.T) {
	ctx := context.Background()
	acct := deepSeekTestAccount(PlatformDeepseek)
	model := "deepseek-tools-search"
	scheduler := &defaultOpenAIAccountScheduler{}
	req := OpenAIAccountScheduleRequest{RequestedModel: model, RequiredCapability: OpenAIEndpointCapabilityDeepSeekTools}
	require.False(t, acct.IsModelSupported(model))
	require.True(t, scheduler.isAccountRequestCompatible(ctx, acct, req))
	require.True(t, isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, acct, PlatformDeepseek, model, false, req.RequiredCapability))
	req.RequiredCapability = OpenAIEndpointCapabilityChatCompletions
	require.False(t, scheduler.isAccountRequestCompatible(ctx, acct, req))
	require.False(t, isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, acct, PlatformDeepseek, model, false, req.RequiredCapability))
	acct.Credentials["model_mapping"] = map[string]any{"deepseek-flash": "deepseek-flash"}
	req.RequiredCapability = OpenAIEndpointCapabilityDeepSeekTools
	require.False(t, scheduler.isAccountRequestCompatible(ctx, acct, req))
	require.False(t, isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, acct, PlatformDeepseek, model, false, req.RequiredCapability))
	acct = deepSeekTestAccount(PlatformOpenAI)
	require.True(t, SupportsDeepSeekToolAccount(acct))
	acct.Credentials[openAIEndpointCapabilitiesCredentialKey] = map[string]any{"chat_completions": true, "deepseek_tools": false}
	require.False(t, SupportsDeepSeekToolAccount(acct))
	delete(acct.Credentials, openAIEndpointCapabilitiesCredentialKey)
	acct.Credentials["base_url"] = "https://api.openai.com/v1"
	require.False(t, SupportsDeepSeekToolAccount(acct))
	acct = deepSeekTestAccount(PlatformDeepseek)
	acct.Type = AccountTypeOAuth
	require.False(t, SupportsDeepSeekToolAccount(acct))
}

func TestDeepSeekToolAliasScheduling(t *testing.T) {
	ctx := context.Background()
	scheduler := &defaultOpenAIAccountScheduler{}
	for _, tariff := range ListDeepSeekToolTariffs() {
		t.Run(tariff.Tool, func(t *testing.T) {
			canonical, short := "deepseek-tools-"+tariff.Tool, "deepseek-"+tariff.Tool
			for _, platform := range []string{PlatformDeepseek, PlatformOpenAI} {
				acct := deepSeekTestAccount(platform)
				acct.Credentials["model_mapping"] = map[string]any{short: short}
				req := OpenAIAccountScheduleRequest{RequestedModel: canonical, RequiredCapability: OpenAIEndpointCapabilityDeepSeekTools}
				require.True(t, scheduler.isAccountRequestCompatible(ctx, acct, req))
				require.True(t, isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, acct, platform, canonical, false, req.RequiredCapability))
				require.False(t, acct.IsModelSupported(canonical), "no new chat alias")
				require.Equal(t, short, deepSeekToolUpstreamModel(acct, canonical))
				require.Equal(t, canonical, DeepSeekToolInflightEstimate(tariff.Tool, nil).Model)
				require.True(t, IsDeepSeekToolCatalogEntry(short))
				require.True(t, IsDeepSeekToolCatalogEntry(canonical))
				require.False(t, IsDeepSeekToolCatalogEntry(short+"-chat"))

				acct.Credentials["model_mapping"] = map[string]any{canonical: short}
				require.True(t, supportsOpenAIScheduledRequestModel(acct, short, false, req.RequiredCapability))
				require.Equal(t, short, deepSeekToolUpstreamModel(acct, canonical))
				acct.Credentials["model_mapping"] = map[string]any{"deepseek-*": "*", short: short}
				require.Equal(t, short, deepSeekToolUpstreamModel(acct, canonical))
				acct.Credentials["model_mapping"] = map[string]any{short + "-chat": short}
				require.False(t, scheduler.isAccountRequestCompatible(ctx, acct, req), "only source keys grant access")
			}
		})
	}
	require.False(t, IsDeepSeekToolCatalogEntry("deepseek-*"))
	require.False(t, IsDeepSeekToolCatalogEntry("deepseek-tools-unknown"))
	require.True(t, IsDeepSeekToolCatalogEntry(" DeepSeek/DEEPSEEK-SEARCH "))
}

func TestDeepSeekToolCompositeOwnership(t *testing.T) {
	const canonical, short = "deepseek-tools-search", "deepseek-search"
	longAccount, shortAccount := deepSeekTestAccount(PlatformOpenAI), deepSeekTestAccount(PlatformDeepseek)
	longAccount.Credentials["model_mapping"] = map[string]any{canonical: canonical}
	require.Equal(t, CompositeClaimExplicit, CompositeAccountClaimStrength(shortAccount, canonical), "native empty mapping")
	shortAccount.Credentials["model_mapping"] = map[string]any{short: short, "*": "*"}
	require.Equal(t, CompositeClaimExplicit, CompositeAccountClaimStrength(shortAccount, canonical))
	require.Equal(t, CompositeClaimWildcard, CompositeAccountClaimStrength(shortAccount, "deepseek-tools-fetch"))
	repo := &compositeOwnershipAccountRepo{accounts: []Account{*longAccount, *shortAccount}}
	gateway := &GatewayService{accountRepo: repo}
	resolver := NewCompositeRouteResolver(nil)
	resolver.SetModelOwnershipResolver(gateway.resolveCompositeModelOwnership)
	decision, err := resolver.Resolve(context.Background(), 1, canonical, CompositeRouteEndpointAny)
	require.NoError(t, err)
	require.Equal(t, CompositeRouteSourceAccountPool, decision.Source)
	require.ElementsMatch(t, []string{PlatformOpenAI, PlatformDeepseek}, decision.CandidatePlatforms)
	require.Equal(t, CompositeClaimExplicit, decision.RequiredClaimStrength)
	route, ok := matchCompositeRoute([]CompositeModelRoute{
		{PublicModel: "deepseek-", MatchType: CompositeRouteMatchPrefix},
		{PublicModel: short, MatchType: CompositeRouteMatchExact},
	}, canonical, CompositeRouteEndpointAny)
	require.True(t, ok)
	require.Equal(t, short, route.PublicModel)
}

func TestDeepSeekToolRelayWithoutEndpointDoesNotCoolChat(t *testing.T) {
	acct := deepSeekTestAccount(PlatformOpenAI)
	acct.Credentials["base_url"] = "https://relay.example/proxy/v1/chat/completions"
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/tools/search", nil)
	upstream := &httpUpstreamRecorder{resp: audioSpeechTestResponse(http.StatusNotFound, "application/json", []byte(`{"error":"Not found"}`))}
	s := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	result, err := s.ForwardDeepSeekTool(c.Request.Context(), c, acct, "search", []byte(`{"query":"test"}`))
	var fail *UpstreamFailoverError
	require.ErrorAs(t, err, &fail)
	require.True(t, fail.ShouldRetryNextAccount())
	require.False(t, fail.ShouldReportAccountScheduleFailure())
	require.False(t, c.Writer.Written())
	require.Nil(t, result)
	require.Equal(t, "https://relay.example/proxy/v1/tools/search", upstream.lastReq.URL.String())
}

func TestDeepSeekToolJSONResponses(t *testing.T) {
	for _, test := range []struct {
		tool, response string
		units          float64
		billable       bool
		status         int
	}{
		{"search", `{"results":[{"url":"https://example.org"}]}`, 1, true, 200},
		{"search", `{"results":[]}`, 0, true, 200},
		{"fetch", `{"content":"# Article"}`, 1, true, 200},
		{"fetch", `{"content":""}`, 0, true, 200},
		{"ocr", "\n\n" + `{"page_count":3,"pages":[]}`, 3, true, 200},
		{"ocr", `{"page_count":0}`, 0, true, 200},
		{"ocr", "\n" + `{"error":{"type":"recognition_error"}}`, 0, false, 200},
		{"asr", `{"duration_ms":3200,"text":"hello"}`, 4, true, 200},
		{"asr", `{"duration_ms":10,"text":"hi"}`, 1, true, 200},
		{"asr", `{"text":"missing measurement"}`, 0, false, 502},
		{"ocr", `{"page_count":1.5}`, 0, false, 502},
		{"search", "<html>Login</html>", 0, false, 502},
	} {
		t.Run(test.tool+"/"+test.response, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			reqBody := []byte("raw request bytes")
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/tools/"+test.tool, bytes.NewReader(reqBody))
			c.Request.Header.Set("Authorization", "Bearer downstream-key")
			c.Request.Header.Set("Cookie", "downstream=session")
			c.Request.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
			upstream := &httpUpstreamRecorder{resp: audioSpeechTestResponse(200, "application/json", []byte(test.response))}
			s := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
			result, err := s.ForwardDeepSeekTool(c.Request.Context(), c, deepSeekTestAccount(PlatformDeepseek), test.tool, reqBody)
			require.Equal(t, test.status, rec.Code)
			if test.status == 200 {
				require.NoError(t, err)
				require.Equal(t, test.response, rec.Body.String())
			} else {
				require.Error(t, err)
			}
			if test.billable {
				require.Equal(t, &DeepSeekToolUsage{Tool: test.tool, Units: test.units}, result.DeepSeekToolUsage)
				require.Equal(t, "deepseek-tools-"+test.tool, result.BillingModel)
			} else {
				require.Nil(t, result)
			}
			require.Equal(t, "https://relay.example/proxy/v1/tools/"+test.tool, upstream.lastReq.URL.String())
			require.Equal(t, "Bearer upstream-test-key", upstream.lastReq.Header.Get("Authorization"))
			require.Equal(t, "multipart/form-data; boundary=abc", upstream.lastReq.Header.Get("Content-Type"))
			require.Empty(t, upstream.lastReq.Header.Get("Cookie"))
			require.Equal(t, reqBody, upstream.lastBody)
		})
	}
}

// notifyFlush lets the fake provider wait for an observed downstream flush.
// Waiting for the complete response before writing any bytes would deadlock.
type deepSeekFlushWriter struct {
	*httptest.ResponseRecorder
	flushed chan struct{}
}

func (w *deepSeekFlushWriter) Flush() {
	w.ResponseRecorder.Flush()
	select {
	case <-w.flushed:
	default:
		close(w.flushed)
	}
}

func TestDeepSeekToolProgressAndDisconnects(t *testing.T) {
	for _, test := range []struct {
		tool, media, prefix, rest string
		cancel, interrupt         bool
		units                     float64
	}{
		{"tts", "audio/pcm", "\x01\x00", "\xff\x7f", false, false, 6},
		{"tts", "audio/pcm", "\x01\x00", "", false, true, 0},
		{"ocr", "application/json", "\n\n", `{"page_count":2}`, false, false, 2},
		{"ocr", "application/json", "\n", `{"page_count":2}`, true, false, 2},
		{"ocr", "application/json", "\n", "", false, true, 0},
	} {
		t.Run(test.tool+test.prefix+test.rest, func(t *testing.T) {
			writer := &deepSeekFlushWriter{httptest.NewRecorder(), make(chan struct{})}
			c, _ := gin.CreateTestContext(writer)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			body := []byte(`{"text":"你好 A"}`)
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/tools/"+test.tool, bytes.NewReader(body))
			reader, output := io.Pipe()
			resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{test.media}}, Body: reader, ContentLength: -1}
			upstream := &httpUpstreamRecorder{resp: resp}
			s := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
			type outcome struct {
				result *OpenAIForwardResult
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				r, err := s.ForwardDeepSeekTool(ctx, c, deepSeekTestAccount(PlatformDeepseek), test.tool, body)
				done <- outcome{r, err}
			}()
			defer func() { _ = output.Close() }()
			_, err := io.WriteString(output, test.prefix)
			require.NoError(t, err)
			select {
			case <-writer.flushed:
			case <-time.After(3 * time.Second):
				t.Fatal("did not forward an upstream chunk before completion")
			}
			if test.cancel {
				cancel()
				require.NoError(t, upstream.lastReq.Context().Err(), "OCR must continue on client disconnect")
			}
			if test.interrupt {
				require.NoError(t, output.CloseWithError(io.ErrUnexpectedEOF))
			} else {
				_, err = io.WriteString(output, test.rest)
				require.NoError(t, err)
				require.NoError(t, output.Close())
			}
			var got outcome
			select {
			case got = <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("forwarder did not finish")
			}
			if test.interrupt {
				require.ErrorIs(t, got.err, ErrDeepSeekToolStreamInterrupted)
				require.Nil(t, got.result)
				return
			}
			require.NotNil(t, got.result)
			require.Equal(t, test.units, got.result.DeepSeekToolUsage.Units)
			if test.cancel {
				require.True(t, errors.Is(got.err, context.Canceled))
				require.True(t, got.result.ClientDisconnect)
			} else {
				require.NoError(t, got.err)
				require.Equal(t, test.prefix+test.rest, writer.Body.String())
			}
		})
	}
}
