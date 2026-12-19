//go:build unit

package service

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/binary"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestYYVideoPricingScopedToOfficialGroup(t *testing.T) {
	const model = "seedance-2.5-flash"
	const groupID int64 = 971
	resolver := newOpenAIImageChannelPricingResolverForTest(t, groupID, model, 0.99)
	card := resolver.channelService.cache.Load().(*channelCache).pricingByGroupModel[channelModelKey{groupID: groupID, model: model}]
	low, high := 0.216, 0.264
	card.PerRequestPrice = nil
	card.Intervals = []PricingInterval{{TierLabel: "480p", PerRequestPrice: &low}, {TierLabel: "720P", PerRequestPrice: &high}}
	gateway := &OpenAIGatewayService{resolver: resolver, billingService: resolver.billingService}
	key := &APIKey{GroupID: i64p(groupID), Group: &Group{ID: groupID, RateMultiplier: 1, VideoProvider: GroupVideoProviderYY2Official}}
	_, err := gateway.VideoStudioPricing(context.Background(), key, model)
	require.ErrorIs(t, err, ErrVideoPricingNotConfigured)
	card.BillingMode = BillingModeVideo
	quote, err := gateway.VideoStudioPricing(context.Background(), key, model)
	require.NoError(t, err)
	require.Equal(t, BillingModeVideo, quote.BillingMode)
	require.Len(t, quote.Tiers, 2)
	require.Equal(t, high, quote.Tiers["720p"].UnitPrice)
	require.Equal(t, low, quote.Tiers["480p"].UnitPrice)
	key.User, key.UserID = &User{ID: 11}, 11
	req := InflightEstimateRequest{Model: model, Kind: InflightEstimateVideo, VideoResolution: "720p", VideoDurationSeconds: 6}
	estimate, priced := gateway.EstimateInflightReservation(context.Background(), key, req)
	require.True(t, priced)
	require.InDelta(t, high*6, estimate, 1e-9)
	card.Intervals[0].PerRequestPrice = nil
	quote, err = gateway.VideoStudioPricing(context.Background(), key, model)
	require.NoError(t, err)
	require.NotContains(t, quote.Tiers, "480p")
	key.Group.VideoProvider = ""
	endpoint, err := gateway.videoPricingEndpoint(context.Background(), key, model)
	require.NoError(t, err)
	_, err = gateway.videoTaskPricingForEndpoint(context.Background(), key, model, endpoint)
	require.ErrorIs(t, err, ErrVideoStudioModelNotAllowed)
	card.BillingMode = BillingModePerRequest
	estimate, priced = gateway.EstimateInflightReservation(context.Background(), key, req)
	require.True(t, priced)
	require.InDelta(t, high, estimate, 1e-9, "the Tidegate group still reserves one generation")
}

func TestYYVideoUnmeasurableCompletionRemainsDownloadable(t *testing.T) {
	account := seedanceTestAccount()
	account.Credentials["base_url"] = "https://video.example"
	up := &grokMediaContentUpstreamStub{}
	for range 3 {
		up.responses = append(up.responses, &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"video/mp4"}},
			Body: io.NopCloser(strings.NewReader("bad container")),
		})
	}
	gateway := &OpenAIGatewayService{accountRepo: &openAIRecordUsageAccountRepoStub{account: account}, httpUpstream: up}
	worker := NewSeedanceQueueTasks(&seedanceWorkerStore{}, gateway, nil, nil)
	task := &SeedanceQueueTask{ID: YYVideoTaskPrefix + "bad-media", Provider: yyVideoProvider, State: "completed",
		BillingState: "pending", UpstreamModel: "minimax-h3", UpstreamID: "original", Seconds: "10"}
	for attempt := 0; attempt < 3; attempt++ {
		task.RetryCount = attempt
		_, err := worker.advance(context.Background(), task)
		if attempt < 2 {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
	}
	require.Equal(t, "completed", task.State)
	require.Equal(t, "needs_review", task.BillingState)
	require.Equal(t, "duration_unverified", task.ErrorCode)
	require.Zero(t, task.OutputSeconds, "the requested ten seconds cannot be billed as verified output")
}

func TestYYVideoWorkerBillsActualSecondsAtAcceptedRate(t *testing.T) {
	for _, source := range []string{"upstream", "container"} {
		t.Run(source, func(t *testing.T) { testYYWorkerBilledOutput(t, source) })
	}
}

func testYYWorkerBilledOutput(t *testing.T, source string) {
	const model = "minimax-h3"
	const groupID int64 = 972
	ctx := context.Background()
	usage := &openAIRecordUsageLogRepoStub{inserted: true}
	billing := &openAIRecordUsageBillingRepoStub{}
	gateway := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	gateway.cfg.Gateway.ResponseHeaderTimeout = 121
	account := seedanceTestAccount()
	account.Credentials["base_url"] = "https://api.yy2img.ai"
	delete(account.Credentials, "openai_capabilities")
	account.Credentials["model_mapping"] = map[string]any{model: model}
	account.Status, account.Schedulable, account.GroupIDs = StatusActive, true, []int64{groupID}
	gateway.accountRepo = schedulerGroupAwareOpenAIAccountRepo{schedulerTestOpenAIAccountRepo{accounts: []Account{*account}}}
	gateway.resolver = newOpenAIImageChannelPricingResolverForTest(t, groupID, model, 0.144)
	cache := gateway.resolver.channelService.cache.Load().(*channelCache)
	cache.pricingByGroupModel[channelModelKey{groupID: groupID, model: model}].BillingMode = BillingModeVideo
	up := &grokMediaContentUpstreamStub{responses: []*http.Response{
		grokMediaContentStatusResponse(`{"id":"job","status":"queued"}`),
		grokMediaContentStatusResponse(`{"id":"job","status":"in_progress","progress":31}`),
	}}
	if source == "upstream" {
		up.responses = append(up.responses, grokMediaContentStatusResponse(`{"id":"job","status":"completed","output_seconds":5.25,"seconds":7,"progress":100}`))
	} else {
		mvhd := make([]byte, 24)
		binary.BigEndian.PutUint32(mvhd[12:], 1000)
		binary.BigEndian.PutUint32(mvhd[16:], 5250)
		file := append(yyTestBox("ftyp", []byte("isom")), yyTestBox("moov", yyTestBox("mvhd", mvhd))...)
		up.responses = append(up.responses, grokMediaContentStatusResponse(`{"id":"job","status":"completed","seconds":7,"progress":100}`),
			&http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"video/mp4"}}, Body: io.NopCloser(bytes.NewReader(file))})
	}
	gateway.httpUpstream = up
	key := &APIKey{ID: 2, UserID: 1, User: &User{ID: 1}, GroupID: i64p(groupID), Group: &Group{ID: groupID, Platform: PlatformOpenAI, VideoProvider: GroupVideoProviderYY2Official, RateMultiplier: 1}}
	estimate, priced := gateway.EstimateInflightReservation(ctx, key, InflightEstimateRequest{Model: model, Kind: InflightEstimateVideo, VideoResolution: "2K", VideoDurationSeconds: 7})
	require.True(t, priced)
	require.InDelta(t, 0.144*7, estimate, 1e-9)
	store := &seedanceWorkerStore{due: make(chan *SeedanceQueueTask, 1), done: make(chan *SeedanceQueueTask, 1)}
	flaky := &yyFlakyIDCheckpoint{seedanceWorkerStore: store}
	worker := NewSeedanceQueueTasks(flaky, gateway, &APIKeyService{apiKeyRepo: &seedanceQueueKeyRepo{key: key}}, nil)
	task, err := worker.Submit(WithVideoEndpoint(ctx, OpenAIEndpointCapabilityYY2OfficialVideo), key, account, nil, model, model, model, []byte(`{"model":"minimax-h3","resolution":"2k","duration_seconds":7,"aspect_ratio":"16:9","prompt":"test"}`), "idem")
	require.NoError(t, err)
	require.InDelta(t, 0.144*7, task.ReservedCost, 1e-9)
	require.Equal(t, "2k", task.Resolution)
	delete(cache.pricingByGroupModel, channelModelKey{groupID: groupID, model: model})
	worker.Start()
	defer worker.Stop()
	select {
	case task = <-store.done:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not finish")
	}
	require.Equal(t, "completed", task.State)
	require.Equal(t, "charged", task.BillingState)
	require.Equal(t, 2, flaky.confirmedIDWrites, "a dropped database connection retries only the ID checkpoint")
	createDeadline, exists := up.requests[0].Context().Deadline()
	require.True(t, exists)
	require.InDelta(t, 121.0, time.Until(createDeadline).Seconds(), 3.0)
	pollDeadline, exists := up.requests[1].Context().Deadline()
	require.True(t, exists)
	require.InDelta(t, 45.0, time.Until(pollDeadline).Seconds(), 3.0)
	require.Equal(t, source, task.DurationSource)
	require.Equal(t, 5.25, task.OutputSeconds)
	require.Equal(t, 1, billing.calls)
	require.InDelta(t, 0.144*5.25, billing.lastCmd.BalanceCost, 1e-9)
	require.Equal(t, "2k", *usage.lastLog.VideoResolution)
	require.Equal(t, string(BillingModeVideo), *usage.lastLog.BillingMode)
	if source == "container" {
		require.Len(t, up.requests, 4)
		require.Contains(t, up.requests[3].Header.Get("Range"), "bytes=0-")
	} else {
		require.Len(t, up.requests, 3)
	}
	require.NotEqual(t, queueIdempotencyHash(yyVideoProvider, "idem"), queueIdempotencyHash("tidegate", "idem"))
}

type yyFlakyIDCheckpoint struct {
	*seedanceWorkerStore
	confirmedIDWrites int
}

func (r *yyFlakyIDCheckpoint) SaveClaim(ctx context.Context, task *SeedanceQueueTask, delay time.Duration) error {
	if task.State == "queued" && task.UpstreamID != "" {
		r.confirmedIDWrites++
		if r.confirmedIDWrites == 1 {
			return driver.ErrBadConn
		}
	}
	return r.seedanceWorkerStore.SaveClaim(ctx, task, delay)
}

func TestYYVideoWorkerNeverReplaysAmbiguousCreate(t *testing.T) {
	ctx := context.Background()
	account := seedanceTestAccount()
	account.Credentials["base_url"] = "https://video.example"
	up := &grokMediaContentUpstreamStub{response: grokMediaContentStatusResponse(`{"error":"ambiguous"}`)}
	up.response.StatusCode = http.StatusBadGateway
	worker := NewSeedanceQueueTasks(&seedanceWorkerStore{}, &OpenAIGatewayService{accountRepo: &openAIRecordUsageAccountRepoStub{account: account}, httpUpstream: up}, nil, nil)
	task := &SeedanceQueueTask{ID: YYVideoTaskPrefix + "x", Provider: yyVideoProvider, Model: "minimax-h3", UpstreamModel: "minimax-h3", State: "queued", BillingState: "pending", Payload: []byte(`{"model":"minimax-h3"}`)}
	_, err := worker.advance(ctx, task)
	require.NoError(t, err)
	require.Equal(t, "submission_unknown", task.ErrorCode)
	require.Equal(t, "upstream_http_error", task.SubmissionDiagnostic)
	require.Equal(t, http.StatusBadGateway, task.SubmissionHTTPStatus)
	require.Equal(t, "needs_review", task.BillingState)
	require.Len(t, up.requests, 1)
	// Database snapshot as of worker death after marking the attempt but before saving its result.
	task.State, task.BillingState = "queued", "pending"
	_, err = worker.advance(ctx, task)
	require.NoError(t, err)
	require.Equal(t, "needs_review", task.BillingState)
	require.Equal(t, "uncheckpointed_submission", task.SubmissionDiagnostic)
	require.Zero(t, task.SubmissionHTTPStatus)
	require.Len(t, up.requests, 1)
	// After an operator independently verifies the original upstream ID, the
	// recovered task must poll that same ID, never try to submit again.
	task.State, task.BillingState, task.UpstreamID = "queued", "pending", "verified-task"
	up.response = grokMediaContentStatusResponse(`{"id":"verified-task","model":"minimax-h3","status":"in_progress"}`)
	_, err = worker.advance(ctx, task)
	require.NoError(t, err)
	require.Equal(t, "in_progress", task.State)
	require.Len(t, up.requests, 2)
	require.Equal(t, http.MethodGet, up.requests[1].Method)
	require.Equal(t, "/v1/videos/verified-task", up.requests[1].URL.Path)
	task = &SeedanceQueueTask{Provider: yyVideoProvider, Model: "minimax-h3", State: "completed", BillingState: "pending"}
	task.acceptYYDuration(86400, "upstream")
	require.Equal(t, "duration_unverified", task.ErrorCode)
	require.Equal(t, "needs_review", task.BillingState)
	require.Zero(t, task.OutputSeconds)
}
