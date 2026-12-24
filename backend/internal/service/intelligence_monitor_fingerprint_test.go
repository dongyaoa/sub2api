//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/Wei-Shaw/sub2api/internal/pkg/modelfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Published holdout replies, not the samples used to train the detector.
func fingerprintHoldout(t *testing.T) []lmfpd.Output {
	t.Helper()
	raw, err := os.ReadFile("testdata/dubias_sonnet_5_5.json")
	require.NoError(t, err)
	var samples []lmfpd.Output
	require.NoError(t, json.Unmarshal(raw, &samples))
	require.Len(t, samples, 3)
	return samples
}

func TestIntelligenceFingerprintOfflineDetector(t *testing.T) {
	d, err := modelfingerprint.Load()
	require.NoError(t, err)
	require.Equal(t, 89, d.Size())
	require.True(t, strings.HasPrefix(d.BuiltAt(), "2026-12-22"))
	for _, id := range []string{IntelligenceMonitorModel, IntelligenceMonitorSolModel, IntelligenceMonitorSol62Model, IntelligenceMonitorAstra62Model, IntelligenceMonitorAstra63Model, IntelligenceMonitorClaudeDefault, "claude-sonnet-5-5-20261001", "claude-fable-5-2", "claude-opus-5.6"} {
		require.True(t, d.Includes(intelligenceFingerprintID(id)), id)
	}
	require.False(t, d.Includes(intelligenceFingerprintID("claude-opus-5-5-custom")))
	a, err := d.Analyze(fingerprintHoldout(t), true)
	require.NoError(t, err)
	require.Equal(t, "scored", a.Decision)
	require.Len(t, a.Results, d.Size())
	require.NotNil(t, a.Probability)
	t.Logf("Dubias holdout: %s %.4f", a.Prediction, *a.Probability)
	require.Equal(t, "claude-sonnet-5.5", a.Prediction)
	for model, verdict := range map[string]string{"claude-sonnet-5-5": "match", "gpt-6.3-astra": "mismatch", "claude-unlisted": "unknown"} {
		summary, detail := &IntelligenceFingerprint{Verdict: "unknown"}, &IntelligenceFingerprintDetail{}
		applyIntelligenceFingerprint(intelligenceFingerprintID(model), a, summary, detail)
		require.Equal(t, verdict, summary.Verdict, model)
		require.Len(t, detail.Candidates, 3)
		require.Equal(t, a.Prediction, detail.Candidates[0].Model)
		if verdict == "match" {
			require.Equal(t, 1, detail.RequestedRank)
		}
	}
}

func TestIntelligenceFingerprintEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, model, decision, reason string
		probability                   float64
	}{
		{"pooled sol", IntelligenceMonitorSolModel, "scored", "shared_profile", .99},
		{"pooled astra", IntelligenceMonitorModel, "scored", "shared_profile", .99},
		{"uncertain", IntelligenceMonitorSolModel, "scored", "low_confidence", .799},
		{"no calibration", IntelligenceMonitorModel, "scored", "uncalibrated", 0},
		{"incomplete", IntelligenceMonitorModel, "partial", "insufficient_samples", .99},
		{"algorithmic", IntelligenceMonitorModel, "not_model", "not_model", .99},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &lmfpd.Analysis{Decision: tc.decision, UsedOutputs: 3, Results: []lmfpd.AnalysisResult{{Model: IntelligenceMonitorModel, DisplayName: "gpt-6-astra/6.1-sol"}}}
			if tc.probability > 0 {
				a.ProbabilityStatus = "reference_calibrated"
				a.Results[0].Probability = &tc.probability
			}
			summary := &IntelligenceFingerprint{Verdict: "unknown"}
			applyIntelligenceFingerprint(intelligenceFingerprintID(tc.model), a, summary, &IntelligenceFingerprintDetail{})
			require.Equal(t, "unknown", summary.Verdict)
			require.Equal(t, tc.reason, summary.Reason)
		})
	}
}

func fingerprintResponse(t *testing.T, mode, reply string) *http.Response {
	t.Helper()
	var payload any = map[string]string{"status": "completed", "output_text": reply}
	switch mode {
	case MonitorAPIModeChatCompletions:
		payload = map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": reply}, "finish_reason": "stop"}}}
	case IntelligenceMonitorAPIModeMessages:
		payload = map[string]any{"type": "message", "stop_reason": "end_turn", "content": []any{map[string]string{"type": "thinking", "thinking": "ignore me"}, map[string]string{"type": "text", "text": reply}}}
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body))}
}

func TestIntelligenceFingerprintProbesUseExistingTransport(t *testing.T) {
	samples := fingerprintHoldout(t)
	for _, mode := range []string{MonitorAPIModeResponses, MonitorAPIModeChatCompletions, IntelligenceMonitorAPIModeMessages} {
		t.Run(mode, func(t *testing.T) {
			repo := &intelligenceTestRepository{}
			svc := NewIntelligenceMonitorService(repo, upstreamTestEncryptor{}, nil, nil, nil, nil, nil)
			defer svc.Stop()
			model := IntelligenceMonitorAstra63Model
			if mode == IntelligenceMonitorAPIModeMessages {
				model = "claude-sonnet-5-5"
			}
			run := &IntelligenceMonitorRun{TestKind: IntelligenceMonitorTestFingerprint, Model: model, ReasoningEffort: "low", SourceType: "external", SourceEndpoint: "https://8.8.8.8", APIMode: mode, TimeoutSeconds: 300, RequestKeyEncrypted: "encrypted:fixture-secret", Prompt: "custom artwork"}
			seen := map[string]bool{}
			svc.externalClient = &http.Client{Transport: upstreamModelsTransport(func(req *http.Request) (*http.Response, error) {
				raw, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				body := gjson.ParseBytes(raw)
				require.Equal(t, model, body.Get("model").String())
				require.Equal(t, "8.8.8.8", req.URL.Hostname())
				require.False(t, body.Get("tools").Exists())
				require.False(t, body.Get("system").Exists())
				prompt := body.Get("messages.0.content").String()
				switch mode {
				case MonitorAPIModeResponses:
					prompt = body.Get("input").String()
					require.Equal(t, "low", body.Get("reasoning.effort").String())
					require.Equal(t, int64(8192), body.Get("max_output_tokens").Int())
				case MonitorAPIModeChatCompletions:
					require.Equal(t, "low", body.Get("reasoning_effort").String())
					require.Equal(t, int64(8192), body.Get("max_completion_tokens").Int())
				case IntelligenceMonitorAPIModeMessages:
					require.Equal(t, "low", body.Get("output_config.effort").String())
					require.Equal(t, int64(8192), body.Get("max_tokens").Int())
					require.Equal(t, "fixture-secret", req.Header.Get("x-api-key"))
				}
				require.NotEmpty(t, prompt)
				require.NotEqual(t, run.Prompt, prompt)
				require.False(t, seen[prompt])
				seen[prompt] = true
				return fingerprintResponse(t, mode, samples[len(seen)-1].Text), nil
			})}
			svc.execute(run)
			require.Len(t, seen, 3)
			for prompt := range seen {
				require.Contains(t, run.Prompt, prompt)
			}
			require.Equal(t, "succeeded", repo.completed.Status, run.Error)
			require.Equal(t, 3, run.Fingerprint.ValidSamples)
			require.Len(t, run.FingerprintDetail.Samples, 3)
			require.Len(t, run.FingerprintDetail.Candidates, 3)
			require.Empty(t, run.HTML)
			require.Empty(t, run.RawText)
			raw, err := json.Marshal(repo.completed)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "fixture-secret")
			require.NotContains(t, string(raw), samples[0].Text[:32])
		})
	}
}

func TestIntelligenceFingerprintStopsOnUnusableSamples(t *testing.T) {
	samples := fingerprintHoldout(t)
	for _, tc := range []struct {
		reason string
		calls  int
	}{
		{"unsupported_model", 0}, {"insufficient_samples", 1}, {"duplicate_samples", 2}, {"failed", 2}, {"oversized", 1},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			svc, _, slots := intelligenceOAuthFixture()
			defer svc.Stop()
			svc.repo = &intelligenceTestRepository{}
			run := intelligenceOAuthRun()
			run.TestKind = IntelligenceMonitorTestFingerprint
			if tc.calls == 0 {
				run.Model = "claude-unknown"
				run.SourceType = "external"
				run.RequestKeyEncrypted = "encrypted:fixture-secret"
			}
			calls := 0
			svc.oauthForward = intelligenceOAuthForwardFunc(func(_ context.Context, c *gin.Context, _ *Account, body []byte) (*OpenAIForwardResult, error) {
				calls++
				require.NotEmpty(t, gjson.GetBytes(body, "input.0.content.0.text").String())
				require.False(t, gjson.GetBytes(body, "tools").Exists())
				text := samples[0].Text
				if tc.reason == "insufficient_samples" {
					text = "No numbers."
				}
				if tc.reason == "oversized" {
					text = strings.Repeat("99 ", 24000)
				}
				if calls == 2 && tc.reason == "failed" {
					c.Writer.WriteHeader(http.StatusBadGateway)
				}
				c.JSON(c.Writer.Status(), map[string]string{"output_text": text, "status": "completed"})
				return &OpenAIForwardResult{UpstreamModel: IntelligenceMonitorModel}, nil
			})
			svc.execute(run)
			require.Equal(t, tc.calls, calls)
			require.Equal(t, calls > 0, slots.released)
			require.Empty(t, run.RawText)
			if tc.reason == "failed" || tc.reason == "oversized" {
				require.Equal(t, "failed", run.Status)
				require.NotEmpty(t, run.Error)
				require.Nil(t, run.Fingerprint)
			} else {
				require.Equal(t, "succeeded", run.Status, run.Error)
				require.Equal(t, "unknown", run.Fingerprint.Verdict)
				require.Equal(t, tc.reason, run.Fingerprint.Reason)
				if tc.reason == "duplicate_samples" {
					require.Equal(t, 1, run.Fingerprint.ValidSamples)
					require.False(t, run.FingerprintDetail.Samples[1].Accepted)
				}
			}
		})
	}
}

func TestIntelligenceFingerprintRejectsMixedLocalRoutes(t *testing.T) {
	samples := fingerprintHoldout(t)
	svc, _, keys := newLocalIntelligenceKeyTestService()
	defer svc.Stop()
	key := keys.keys[41]
	calls := 0
	svc.localClient = &http.Client{Transport: upstreamModelsTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		inbound := req.Clone(context.Background())
		inbound.RemoteAddr = "127.0.0.1:54321"
		bound, release := BindIntelligenceLocalRequest(inbound, key)
		defer release()
		RecordIntelligenceExecutionAccount(bound, &Account{ID: int64(calls), Name: "Local"})
		return fingerprintResponse(t, MonitorAPIModeResponses, samples[calls-1].Text), nil
	})}
	run := &IntelligenceMonitorRun{TestKind: IntelligenceMonitorTestFingerprint, Model: IntelligenceMonitorAstra62Model, SourceType: "local_group", SourceSnapshot: map[string]any{"local_api_key_id": key.ID, "group_id": *key.GroupID}, APIMode: MonitorAPIModeResponses}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, _, msg := svc.generateIntelligenceRound(ctx, run, key.Key)
	require.Empty(t, msg)
	require.Equal(t, 2, calls)
	require.Equal(t, "mixed_sources", run.Fingerprint.Reason)
	require.Equal(t, 1, run.Fingerprint.ValidSamples)
	require.Equal(t, int64(1), run.FingerprintDetail.Samples[0].AccountID)
	require.Equal(t, int64(2), run.FingerprintDetail.Samples[1].AccountID)
	require.False(t, run.FingerprintDetail.Samples[1].Accepted)
	require.NotContains(t, run.SourceSnapshot, "execution_account_id")
	require.Equal(t, "unknown", run.Fingerprint.Verdict)
	require.Empty(t, run.FingerprintDetail.Candidates)
}
