package service

import (
	"io"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIStreamingCompletedResponseID(t *testing.T) {
	created := `{"type":"response.created","id":"evt_start","response":{"id":"resp_start","created_at":1700000000}}`
	delta := `{"type":"response.output_text.delta","id":"evt_delta","item_id":"msg_1","delta":"ok"}`
	for _, tc := range []struct {
		name, fields, want string
	}{
		{"missing", "", "resp_start"},
		{"null", `"id":null,`, "resp_start"},
		{"blank", `"id":" ",`, "resp_start"},
		{"authoritative terminal", `"id":"resp_end",`, "resp_end"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			completed := `{"type":"response.completed","id":"evt_end","response":{` + tc.fields +
				`"created_at":1700000000,"status":"completed","model":"gpt-6.3-astra","output":[{"type":"message","id":"msg_1","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10,"output_tokens":4,"total_tokens":14}}}`
			body := "data: " + created + "\n\ndata: " + delta + "\n\nevent: response.completed\ndata: " + completed + "\n\n"
			check := func(t *testing.T, got, responseID string, usage *OpenAIUsage) {
				t.Helper()
				events := sseDataPayloads(got)
				require.Len(t, events, 3)
				require.Equal(t, created, events[0])
				require.Equal(t, delta, events[1])
				require.Equal(t, tc.want, gjson.Get(events[2], "response.id").String())
				require.Equal(t, tc.want, responseID)
				require.Equal(t, "evt_end", gjson.Get(events[2], "id").String())
				require.Equal(t, "ok", gjson.Get(events[2], "response.output.0.content.0.text").String())
				require.Equal(t, 10, usage.InputTokens)
				require.Equal(t, 4, usage.OutputTokens)
				if tc.want == "resp_end" {
					require.Equal(t, completed, events[2])
				}
			}
			t.Run("standard", func(t *testing.T) {
				rec := newOpenAIResponseFlushRecorder()
				result, err := runOpenAIResponseFlushTest(rec, io.NopCloser(strings.NewReader(body)), config.GatewayConfig{})
				require.NoError(t, err)
				got, _ := rec.snapshot()
				check(t, got, result.responseID, result.usage)
			})
			t.Run("passthrough", func(t *testing.T) {
				result, rec, _, err := runPassthroughFlushTest(t, io.NopCloser(strings.NewReader(body)), -1)
				require.NoError(t, err)
				check(t, rec.Body.String(), result.responseID, result.usage)
			})
		})
	}
}

func TestExtractCodexFinalResponseRecoversID(t *testing.T) {
	body := "event: response.in_progress\ndata: {\"response\":{\"id\":\"resp_progress\"}}\n\n" +
		"event: response.done\ndata: {\"id\":\"evt_done\",\"response\":{\"output\":[]}}\n\n"
	final, ok := extractCodexFinalResponse(body)
	require.True(t, ok)
	require.JSONEq(t, `{"id":"resp_progress","output":[]}`, string(final))
}

func TestResponsesIDTrackerSources(t *testing.T) {
	for _, tc := range []struct {
		name, first, terminal, want string
	}{
		{"delta only", `{"type":"response.output_text.delta","response_id":"resp_delta","item_id":"msg_1"}`,
			`{"response":{}}`, "resp_delta"},
		{"flattened terminal", `{"type":"response.output_item.done","item":{"id":"msg_1"}}`,
			`{"id":"resp_flat","response":{}}`, "resp_flat"},
		{"explicit terminal", `{"type":"response.created","response":{"id":"resp_start"}}`,
			`{"response_id":"resp_end","response":{}}`, "resp_end"},
		{"event and item ids only", `{"type":"response.output_item.done","id":"evt_1","item":{"id":"msg_1"}}`,
			`{"id":"evt_end","response":{}}`, ""},
		{"no fabricated id", `{"type":"response.created","response":{"id":123}}`,
			`{"id":"msg_1","response":{}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ids responsesIDTracker
			first, changed := ids.Normalize([]byte(tc.first), gjson.Get(tc.first, "type").String())
			require.False(t, changed)
			require.Equal(t, tc.first, string(first))
			payload, changed := ids.Normalize([]byte(tc.terminal), "response.completed")
			require.Equal(t, tc.want != "", changed)
			require.Equal(t, tc.want, ids.id)
			require.Equal(t, tc.want, gjson.GetBytes(payload, "response.id").String())
			if !changed {
				require.Equal(t, tc.terminal, string(payload))
			}
		})
	}
}

func TestResponsesIDTrackerDoesNotRewriteFailuresOrMalformedData(t *testing.T) {
	for _, input := range []struct{ event, payload string }{
		{"response.failed", `{"response":{"error":{"message":"failed"}}}`},
		{"response.incomplete", `{"response":{"status":"incomplete"}}`},
		{"response.completed", `{"response":null}`},
		{"response.completed", `{"response":{}`},
		{"response.done", `[DONE]`},
	} {
		ids := responsesIDTracker{id: "resp_known"}
		payload, changed := ids.Normalize([]byte(input.payload), input.event)
		require.False(t, changed)
		require.Equal(t, input.payload, string(payload))
	}
}
