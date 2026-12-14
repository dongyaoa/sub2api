package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestProxyOpenAIWSHTTPBridgeTurn_RestoresCompletedResponseID(t *testing.T) {
	body := `data: {"type":"response.created","response":{"id":"resp_bridge","status":"in_progress"}}` + "\n\n" +
		`data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":2,"output_tokens":1}}}` + "\n\n"
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{},
		httpUpstream: &httpUpstreamRecorder{resp: newJSONBodyWithSSEContentTypeResponse(body)},
	}
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	payload := []byte(`{"type":"response.create","model":"gpt-5","input":"hi"}`)
	var events []string
	result, err := svc.proxyOpenAIWSHTTPBridgeTurn(
		t.Context(), c, account, "test-token", payload, len(payload), "gpt-5", "", "", "", "", 1, nil,
		func(message []byte) error {
			events = append(events, string(message))
			return nil
		},
	)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, events, 2)
	require.Equal(t, "response.completed", gjson.Get(events[1], "type").String())
	require.Equal(t, "resp_bridge", gjson.Get(events[1], "response.id").String())
	require.Equal(t, "resp_bridge", result.RequestID)
	require.EqualValues(t, 1, result.Usage.OutputTokens)
}

func TestOpenAIWSPassthrough_CompletedResponseIDIsTurnLocal(t *testing.T) {
	upstream := newStagedPassthroughConn()
	conn := &openAIWSPassthroughFirstOutputFrameConn{inner: upstream}
	read := func(frame string) []byte {
		t.Helper()
		upstream.Send(frame)
		_, payload, err := conn.ReadFrame(t.Context())
		require.NoError(t, err)
		return payload
	}

	const completed = `{"type":"response.completed","response":{"status":"completed"}}`
	read(`{"type":"response.created","response":{"id":"resp_first"}}`)
	require.Equal(t, "resp_first", gjson.GetBytes(read(completed), "response.id").String())

	// The next turn may omit response.created entirely.
	require.JSONEq(t, completed, string(read(completed)))

	read(`{"type":"response.created","response":{"id":"resp_failed"}}`)
	read(`{"type":"error","error":{"message":"upstream error"}}`)
	read(`{"type":"response.created","response":{}}`)
	require.JSONEq(t, completed, string(read(completed)))
}

func TestForwardOpenAIWSV2_RestoresCompletedResponseIDBeforeJSONExtraction(t *testing.T) {
	cfg := newOpenAIWSExecutionScopeTestConfig()
	pool := newOpenAIWSConnPool(cfg)
	defer pool.Close()
	upstream := &openAIWSCaptureConn{events: [][]byte{
		[]byte(`{"type":"response.created","response":{"id":"resp_ws"}}`),
		[]byte(`{"type":"response.completed","id":"evt_end","response":{"status":"completed","usage":{"input_tokens":3,"output_tokens":1}}}`),
	}}
	pool.setClientDialerForTest(&openAIWSCaptureDialer{conn: upstream})
	svc := &OpenAIGatewayService{
		cfg: cfg, cache: &stubGatewayCache{}, openaiWSPool: pool,
		openaiWSResolver: NewOpenAIWSProtocolResolver(cfg),
		toolCorrector:    NewCodexToolCorrector(),
	}
	account := &Account{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1,
		Credentials: map[string]any{"api_key": "sk-test"},
		Extra:       map[string]any{"responses_websockets_v2_enabled": true},
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	result, err := svc.Forward(t.Context(), c, account, []byte(`{"model":"gpt-5.5","stream":false,"input":"hi"}`))
	require.NoError(t, err)
	require.True(t, result.OpenAIWSMode)
	require.Equal(t, "resp_ws", result.ResponseID)
	require.Equal(t, result.ResponseID, gjson.Get(rec.Body.String(), "id").String())
	require.Equal(t, "completed", gjson.Get(rec.Body.String(), "status").String())
}
