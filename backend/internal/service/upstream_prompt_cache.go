package service

import (
	"bytes"
	"context"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Internal, diagnostic-only fields. No request or response content, billing
// counters, estimates, or provider prices are retained by this observer.
type upstreamPromptCacheSample struct {
	business bool
	reported bool
	prompt   int64
	read     int64
}

type promptCacheCounter struct {
	value int64
	set   bool
}

type upstreamPromptCacheObservation struct {
	total, input, creation, read promptCacheCounter
	invalid                      bool
}

// 2^53-1 is an exact JSON number and leaves ample room for summing all three
// Anthropic input buckets without overflowing a BIGINT.
const maxPromptCacheCounter = 1<<53 - 1

func (o *upstreamPromptCacheObservation) counter(dst *promptCacheCounter, usage gjson.Result, names ...string) {
	for _, path := range names {
		value := usage.Get(path)
		if !value.Exists() {
			continue
		}
		n, err := strconv.ParseInt(value.Raw, 10, 64)
		if value.Type != gjson.Number || err != nil || n < 0 || n > maxPromptCacheCounter {
			o.invalid = true
			return
		}
		// Usage updates are cumulative, not token deltas. Anthropic-compatible
		// gateways sometimes repeat zero placeholders in the final SSE event.
		if n > 0 || !dst.set {
			*dst = promptCacheCounter{value: n, set: true}
		}
		return
	}
}

func (o *upstreamPromptCacheObservation) openAI(payload []byte, eventType string) {
	if o == nil || (eventType != "" && !isUpstreamResponseModelTerminalEvent(eventType)) || !bytes.Contains(payload, []byte(`"usage"`)) {
		return
	}
	u := gjson.GetBytes(payload, "response.usage")
	if !u.IsObject() {
		u = gjson.GetBytes(payload, "usage")
	}
	o.openAIUsage(u)
}

// CC stream parsing already located usage. Normal content chunks perform no
// additional scan, parse, allocation, or observer update for this metric.
func (o *upstreamPromptCacheObservation) openAIUsage(u gjson.Result) {
	if o == nil || !u.IsObject() {
		return
	}
	o.counter(&o.total, u, "input_tokens", "prompt_tokens")
	o.counter(&o.read, u, "input_tokens_details.cached_tokens", "prompt_tokens_details.cached_tokens", "prompt_cache_hit_tokens", "cached_tokens", "cache_read_input_tokens", "cache_read_tokens")
}

func (o *upstreamPromptCacheObservation) anthropic(payload []byte) {
	if o == nil || !bytes.Contains(payload, []byte(`"usage"`)) {
		return
	}
	u := gjson.GetBytes(payload, "message.usage")
	if !u.IsObject() {
		u = gjson.GetBytes(payload, "usage")
	}
	if !u.IsObject() {
		return
	}
	o.counter(&o.total, u, "prompt_tokens") // some compatible relays expose an inclusive total
	o.counter(&o.input, u, "prompt_cache_miss_tokens", "input_tokens")
	o.counter(&o.read, u, "cache_read_input_tokens", "prompt_cache_hit_tokens", "cached_tokens", "prompt_tokens_details.cached_tokens")
	o.counter(&o.creation, u, "cache_creation_input_tokens")
	if !o.creation.set && u.Get("cache_creation").IsObject() {
		var short, long promptCacheCounter
		o.counter(&short, u, "cache_creation.ephemeral_5m_input_tokens")
		o.counter(&long, u, "cache_creation.ephemeral_1h_input_tokens")
		o.creation = promptCacheCounter{value: short.value + long.value, set: short.set || long.set}
	}
}

func (o *upstreamPromptCacheObservation) gemini(payload []byte) {
	if o == nil || !bytes.Contains(payload, []byte(`"usageMetadata"`)) {
		return
	}
	u := gjson.GetBytes(payload, "usageMetadata")
	if !u.IsObject() {
		u = gjson.GetBytes(payload, "response.usageMetadata")
	}
	if !u.IsObject() {
		u = gjson.GetBytes(payload, "response.response.usageMetadata")
	}
	if !u.IsObject() {
		return
	}
	o.counter(&o.total, u, "promptTokenCount")
	o.counter(&o.read, u, "cachedContentTokenCount")
}

func (o *upstreamPromptCacheObservation) sample() upstreamPromptCacheSample {
	if o == nil {
		return upstreamPromptCacheSample{}
	}
	sample := upstreamPromptCacheSample{business: true}
	if o.invalid || !o.read.set || (!o.total.set && !o.input.set) {
		return sample
	}
	total := o.total.value
	if !o.total.set {
		total = o.input.value + o.creation.value + o.read.value
	}
	if total >= o.read.value {
		sample.reported, sample.prompt, sample.read = true, total, o.read.value
	}
	return sample
}

func newBusinessPromptCacheObservation(ctx context.Context, account *Account) *upstreamPromptCacheObservation {
	if account == nil || account.Type != AccountTypeAPIKey || IsIntelligenceLocalRequest(ctx) {
		return nil
	}
	return &upstreamPromptCacheObservation{}
}

// Starts one attempt, not one HTTP connection, so a resumed/failover stream
// never attributes the previous account's counters to the replacement.
func beginBusinessResponseObservation(c *gin.Context, ctx context.Context, account *Account) *upstreamPromptCacheObservation {
	o := beginUpstreamResponseModelObservation(c)
	o.promptCache = newBusinessPromptCacheObservation(ctx, account)
	return o.promptCache
}

func (o *upstreamPromptCacheObservation) finishGateway(result *ForwardResult, err error) {
	if result != nil && err == nil && !result.ClientDisconnect && !result.ImageEndpoint && result.ImageCount == 0 && result.AudioUsage == nil && !isCacheStorageOnlyResult(result) {
		result.promptCache = o.sample()
	}
}

func (o *upstreamPromptCacheObservation) finishOpenAI(result *OpenAIForwardResult, err error) {
	if result != nil && err == nil && result.SucceededForScheduling() && !result.ClientDisconnect && !result.ImageEndpoint && result.ImageCount == 0 && result.VideoCount == 0 && !result.AudioSpeech && result.AudioUsage == nil && result.WebSearchCalls == 0 && result.DeepSeekToolUsage == nil {
		result.promptCache = o.sample()
	}
}
