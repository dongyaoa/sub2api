//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUpstreamPromptCacheSourceCounters(t *testing.T) {
	for _, tc := range []struct {
		name, protocol string
		payloads       []string
		prompt, read   int64
		reported       bool
	}{
		{"unreported", "openai", []string{`{"response":{"usage":{"input_tokens":100}}}`}, 0, 0, false},
		{"explicit miss", "openai", []string{`{"response":{"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":0}}}}`}, 100, 0, true},
		{"chat inclusive", "openai", []string{`{"choices":[],"usage":{"prompt_tokens":150,"prompt_tokens_details":{"cached_tokens":40}}}`}, 150, 40, true},
		{"invalid nesting", "openai", []string{`{"choices":[{"message":{"content":"usage"}}],"other":{"usage":{"prompt_tokens":123,"cached_tokens":99}}}`}, 0, 0, false},
		{"malformed number", "openai", []string{`{"usage":{"prompt_tokens":150,"cached_tokens":null}}`}, 0, 0, false},
		{"inconsistent", "openai", []string{`{"usage":{"prompt_tokens":5,"cached_tokens":9}}`}, 0, 0, false},
		{"missing prompt", "openai", []string{`{"usage":{"cached_tokens":0}}`}, 0, 0, false},
		{"zero prompt", "gemini", []string{`{"usageMetadata":{"promptTokenCount":0,"cachedContentTokenCount":0}}`}, 0, 0, true},
		{"gemini inclusive", "gemini", []string{`{"usageMetadata":{"promptTokenCount":84,"cachedContentTokenCount":9,"candidatesTokenCount":77}}`}, 84, 9, true},
		{"gemini missing", "gemini", []string{`{"usageMetadata":{"promptTokenCount":84,"candidatesTokenCount":77}}`}, 0, 0, false},
		{"anthropic input excludes reads and writes", "anthropic", []string{`{"message":{"usage":{"input_tokens":20,"cache_creation_input_tokens":30,"cache_read_input_tokens":50}}}`, `{"usage":{"output_tokens":19}}`}, 100, 50, true},
		{"anthropic native explicit zero", "anthropic", []string{`{"usage":{"input_tokens":60,"cache_read_input_tokens":0,"cache_creation":{"ephemeral_5m_input_tokens":4,"ephemeral_1h_input_tokens":6}}}`}, 70, 0, true},
		{"compat authoritative total", "anthropic", []string{`{"usage":{"input_tokens":60,"prompt_tokens":80,"prompt_cache_hit_tokens":20}}`}, 80, 20, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observation := new(upstreamPromptCacheObservation)
			observer := upstreamResponseModelObserver{promptCache: observation}
			for _, raw := range tc.payloads {
				switch tc.protocol {
				case "openai":
					observer.ObserveOpenAI([]byte(raw), "")
				case "anthropic":
					observer.ObserveAnthropic([]byte(raw))
				case "gemini":
					observer.ObserveGemini([]byte(raw))
				}
			}
			require.Equal(t, upstreamPromptCacheSample{business: true, reported: tc.reported, prompt: tc.prompt, read: tc.read}, observation.sample())
		})
	}
}

func TestUpstreamPromptCacheExcludesNonBusinessAndIndependentOfForceBilling(t *testing.T) {
	ctx := context.Background()
	account := &Account{ID: 5, Type: AccountTypeAPIKey, Platform: PlatformAnthropic}
	c := &gin.Context{}
	body := []byte(`{"usage":{"input_tokens":100,"cache_read_input_tokens":0,"output_tokens":21}}`)
	observation := beginBusinessResponseObservation(c, ctx, account)
	upstreamResponseModelObserverFromContext(c).ObserveAnthropic(body)
	result := &ForwardResult{Model: "claude-sonnet-4", RequestID: "model-cache-miss", Usage: *parseClaudeUsageFromResponseBody(body)}
	observation.finishGateway(result, nil)
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	svc := newGatewayRecordUsageServiceForTest(logs, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
	require.NoError(t, svc.RecordUsage(ctx, &RecordUsageInput{Result: result, APIKey: &APIKey{ID: 6}, User: &User{ID: 7}, Account: account, ForceCacheBilling: true}))
	require.Equal(t, 100, logs.lastLog.CacheReadTokens, "billing retains its own force-cache policy")
	business, prompt, read := logs.lastLog.UpstreamPromptCacheInsertValues()
	require.Equal(t, true, business)
	require.Equal(t, int64(100), prompt)
	require.Equal(t, int64(0), read, "report the upstream miss, not billing's 100 synthetic cache hits")

	require.Nil(t, newBusinessPromptCacheObservation(context.WithValue(ctx, intelligenceGenerationContextKey{}, true), account))
	require.Nil(t, newBusinessPromptCacheObservation(ctx, &Account{Type: AccountTypeOAuth}))
	failed := &OpenAIForwardResult{}
	observation.finishOpenAI(failed, errors.New("truncated stream"))
	require.False(t, failed.promptCache.business)
	media := &OpenAIForwardResult{ImageEndpoint: true}
	observation.finishOpenAI(media, nil)
	require.False(t, media.promptCache.business)
	// Starting the next upstream attempt resets all evidence.
	next := beginBusinessResponseObservation(c, ctx, account)
	success := &OpenAIForwardResult{}
	next.finishOpenAI(success, nil)
	require.Equal(t, upstreamPromptCacheSample{business: true}, success.promptCache)
}

// Microbenchmarks measure only the incremental observer, not model latency or
// end-to-end gateway throughput. Untyped CC content chunks reuse their
// existing usage lookup and don't call the observer at all.
func BenchmarkRawUpstreamPromptCacheObserver(b *testing.B) {
	b.Run("responses_text_delta", func(b *testing.B) {
		o := &upstreamPromptCacheObservation{}
		data := []byte(`{"type":"response.output_text.delta","delta":"hello"}`)
		b.ReportAllocs()
		for b.Loop() {
			o.openAI(data, "response.output_text.delta")
		}
	})
	b.Run("anthropic_text_delta", func(b *testing.B) {
		o := &upstreamPromptCacheObservation{}
		data := []byte(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}`)
		b.ReportAllocs()
		for b.Loop() {
			o.anthropic(data)
		}
	})
	b.Run("responses_terminal_usage", func(b *testing.B) {
		o := &upstreamPromptCacheObservation{}
		data := []byte(`{"type":"response.completed","response":{"id":"resp","model":"gpt","usage":{"input_tokens":16000,"input_tokens_details":{"cached_tokens":12000},"output_tokens":12}}}`)
		b.ReportAllocs()
		for b.Loop() {
			o.openAI(data, "response.completed")
		}
	})
}
