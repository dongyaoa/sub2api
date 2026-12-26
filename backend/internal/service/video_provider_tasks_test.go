//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestVideoProviderSharedGroup(t *testing.T) {
	ctx := context.Background()
	group := &Group{ID: 47, Platform: PlatformOpenAI, RateMultiplier: 1}
	key := &APIKey{ID: 20, UserID: 1, GroupID: &group.ID, Group: group}
	account := func(id int64, base string) Account {
		return Account{ID: id, GroupIDs: []int64{group.ID}, Status: StatusActive, Schedulable: true, Concurrency: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
			Credentials: map[string]any{"base_url": base, "api_key": "mock"}}
	}
	accounts := []Account{account(1, "https://haoji.io/v1"), account(2, "https://across.fyi")}
	gw := &GatewayService{accountRepo: &modelsListAccountRepoStub{byGroup: map[int64][]Account{group.ID: accounts}}}
	models, err := gw.VideoStudioModels(ctx, group)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{
		"happywan", "happywan-seconds", "seedance-2.5", "seedance-2.6", "pixverse-v7",
		"muse2", "seedance-2.0-fast", "seedance-2.6-flash",
		"kling-4.5", "happywanJM", "minimax-h3", "minimax-h3-30s", "muse-video-2",
	}, models)
	// Legacy accounts can share names. A generic account and a host with a
	// look-alike suffix must not receive the current providers' payloads.
	accounts = append(accounts, account(3, "https://api.yy2img.ai"), account(4, "https://across.fyi.example.org"), account(5, "https://proxy.example.org"))
	svc := newOpenAICompactionSchedulerTestService(accounts, true)
	svc.accountRepo = schedulerGroupAwareOpenAIAccountRepo{schedulerTestOpenAIAccountRepo{accounts: accounts}}
	for _, model := range models {
		t.Run(model, func(t *testing.T) {
			want, accountID := OpenAIEndpointCapabilityHaojiVideo, int64(1)
			if _, ok := acrossVideoSpecs[model]; ok {
				want, accountID = OpenAIEndpointCapabilityAcrossVideo, 2
			}
			mode, tiers := videoTaskTariff(want, model)
			price := 0.2
			group.ModelPricing = []ChannelModelPricing{{Models: []string{model}, BillingMode: mode, PerRequestPrice: &price}}
			endpoint, err := svc.ResolveVideoEndpoint(ctx, key, model)
			require.NoError(t, err)
			require.Equal(t, want, endpoint)
			selection, _, err := svc.SelectAccountWithSchedulerForCapability(ctx, key.GroupID, "", "", model, nil, OpenAIUpstreamTransportHTTPSSE, endpoint, false, false, false, PlatformOpenAI)
			require.NoError(t, err)
			require.Equal(t, accountID, selection.Account.ID)
			if selection.ReleaseFunc != nil {
				selection.ReleaseFunc()
			}
			capabilities := DescribePublicVideoInputs(model, endpoint)
			require.NotNil(t, capabilities)
			require.Equal(t, "seconds", capabilities.DurationField)
			require.Contains(t, capabilities.Resolutions, tiers[0])
		})
	}
	group.ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"happywanJM", "pixverse-v7"}}
	models, err = gw.VideoStudioModels(ctx, group)
	require.NoError(t, err)
	require.ElementsMatch(t, group.ModelAllowlist.Models, models)
	_, err = svc.ResolveVideoEndpoint(ctx, key, "seedance-2.6")
	require.ErrorIs(t, err, ErrVideoStudioModelNotAllowed)
}

func TestVideoProviderCustomHosts(t *testing.T) {
	account := seedanceTestAccount()
	account.Credentials["base_url"] = "https://operator.example.org/v1"
	delete(account.Credentials, "model_mapping")
	account.Credentials[openAIEndpointCapabilitiesCredentialKey] = []string{"chat_completions", "haoji_video", "yy2_official_video"}
	require.Equal(t, OpenAIEndpointCapabilityHaojiVideo, videoAccountEndpoint(account, "seedance-2.5"))
	require.Empty(t, videoAccountEndpoint(account, "minimax-h3"))
	require.False(t, SupportsMuseVideoAccount(account))
	account.Credentials[openAIEndpointCapabilitiesCredentialKey] = []string{"across_video"}
	require.Equal(t, OpenAIEndpointCapabilityAcrossVideo, videoAccountEndpoint(account, "minimax-h3"))
	require.Empty(t, videoAccountEndpoint(account, "seedance-2.5"))
	gw := &GatewayService{accountRepo: &modelsListAccountRepoStub{byGroup: map[int64][]Account{1: {*account}}}}
	models, err := gw.VideoStudioModels(context.Background(), &Group{ID: 1, Platform: PlatformOpenAI})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"kling-4.5", "minimax-h3", "minimax-h3-30s", "muse-video-2", "happywanJM"}, models)
	account.Credentials["base_url"] = "https://haoji.io"
	require.Empty(t, videoAccountEndpoint(account, "minimax-h3"))
	require.Equal(t, OpenAIEndpointCapabilityHaojiVideo, videoAccountEndpoint(account, "seedance-2.5"))
	id := VideoClientRequestID("happywan", []byte(`{"metadata":{"client_request_id":"`+strings.Repeat("测", 200)+`"}}`))
	require.NotEmpty(t, id)
	require.LessOrEqual(t, len(id), 256)
}

func TestVideoProviderHaojiDownload(t *testing.T) {
	account := seedanceTestAccount()
	account.Credentials["base_url"] = "https://haoji.io"
	task := &SeedanceQueueTask{Model: "happywan", UpstreamModel: "happywan", Provider: haojiVideoProvider, UpstreamID: "task_1", AccountID: account.ID}
	up := &grokMediaContentUpstreamStub{responses: []*http.Response{
		{StatusCode: 307, Header: http.Header{"Location": {"https://cdn.example.org/a.mp4?sig=example"}}, Body: http.NoBody},
		{StatusCode: 200, Header: http.Header{"Content-Type": {"application/octet-stream"}}, Body: io.NopCloser(strings.NewReader("mp4"))},
	}}
	gateway := &OpenAIGatewayService{httpUpstream: up}
	resp, err := gateway.openProviderVideoContent(context.Background(), account, task)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Len(t, up.requests, 2)
	require.Equal(t, "/v1/videos/task_1/content", up.requests[0].URL.Path)
	require.Equal(t, "Bearer ark-secret", up.requests[0].Header.Get("Authorization"))
	require.Empty(t, up.requests[1].Header.Get("Authorization"))
	require.True(t, HTTPUpstreamPublicHostsOnly(up.requests[1].Context()))
}

func TestVideoProviderSettlement(t *testing.T) {
	for _, tc := range []struct {
		model, url, body, result string
		mode                     BillingMode
		reserve, charge          float64
	}{
		{"happywan", "https://haoji.io", `{"model":"happywan","prompt":"waves","size":"1280x720","seconds":15,"metadata":{"client_request_id":"customer-id"},"reference_videos":[{"video_url":"https://cdn.example/a.mp4"}]}`, `{"id":"job","status":"completed","usage":{"state":"final","seconds":15,"reference_video_seconds":3.25}}`, BillingModePerRequest, 2 + 45.2*0.1, 2 + 3.25*0.1},
		{"seedance-2.0-fast", "https://haoji.io", `{"model":"seedance-2.0-fast","prompt":"waves","size":"adaptive-480p","seconds":4,"reference_videos":[{"video_url":"https://cdn.example/a.mp4"}]}`, `{"id":"job","status":"completed","usage":{"state":"final","seconds":4,"reference_video_seconds":2.25}}`, BillingModePerRequest, 2 + 15*0.1, 2 + 2.25*0.1},
		{"seedance-2.6-flash", "https://haoji.io", `{"model":"seedance-2.6-flash","prompt":"waves","size":"1280x720","seconds":30,"reference_videos":[{"video_url":"https://cdn.example/a.mp4"}]}`, `{"id":"job","status":"completed","usage":{"state":"final","seconds":30,"reference_video_seconds":1.8}}`, BillingModePerRequest, 2 + 30*0.1, 2 + 1.8*0.1},
		{"seedance-2.6-flash", "https://haoji.io", `{"model":"seedance-2.6-flash","prompt":"waves","size":"1280x720","seconds":30,"reference_audios":[{"audio_url":"https://cdn.example/a.mp3"}]}`, `{"id":"job","status":"completed","usage":{"state":"final","seconds":30,"reference_video_seconds":0}}`, BillingModePerRequest, 2, 2},
		{"muse2", "https://haoji.io", `{"model":"muse2","size":"720x1280","reference_videos":[{"video_url":"https://cdn.example/a.mp4"}],"extra_parameters":{"keep_clip_sound":true}}`, `{"id":"job","status":"completed","usage":{"state":"final","seconds":10,"reference_video_seconds":4.5}}`, BillingModeVideo, (10 + 30) * 2, (10 + 4.5) * 2},
		{"seedance-2.6", "https://api.haoji.io/v1", `{"model":"seedance-2.6","prompt":"waves","size":"3840x2160","seconds":22,"reference_videos":[{"video_url":"https://cdn.example/a.mp4"}]}`, `{"id":"job","status":"completed","usage":{"state":"final","seconds":22,"reference_video_seconds":1.9}}`, BillingModeVideo, (22 + 30.2) * 2, (22 + 1.9) * 2},
		{"muse-video-2", "https://across.fyi", `{"model":"muse-video-2","prompt":"waves","seconds":25,"reference_videos":["https://cdn.example/a.mp4"]}`, `{"id":"job","status":"completed","video_url":"https://cdn.example/job.mp4","usage":{"reference_video_seconds":1.9}}`, BillingModeVideo, 50, 50},
		{"minimax-h3-30s", "https://across.fyi/v1", `{"model":"minimax-h3-30s","prompt":"waves","seconds":30,"resolution":"1536p"}`, `{"id":"job","status":"succeeded","video_url":"https://cdn.example/job.mp4","seconds":30}`, BillingModeVideo, 60, 60},
	} {
		t.Run(tc.model, func(t *testing.T) {
			const gid int64 = 17
			endpoint := ProviderVideoEndpoint(tc.model)
			ctx := WithVideoEndpoint(context.Background(), endpoint)
			info, payload, err := ParseProviderVideoRequest(endpoint, tc.model, "application/json", []byte(tc.body))
			require.NoError(t, err)
			usage := &openAIRecordUsageLogRepoStub{inserted: true}
			billing := &openAIRecordUsageBillingRepoStub{}
			svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			account := seedanceTestAccount()
			account.Credentials["base_url"] = tc.url
			delete(account.Credentials, "model_mapping")
			svc.accountRepo = &openAIRecordUsageAccountRepoStub{account: account}
			svc.resolver = newOpenAIImageChannelPricingResolverForTest(t, gid, tc.model, 2)
			card := svc.resolver.channelService.cache.Load().(*channelCache).pricingByGroupModel[channelModelKey{groupID: gid, model: tc.model}]
			price, ref := 2.0, 0.1
			card.BillingMode, card.PerRequestPrice = tc.mode, nil
			card.Intervals = []PricingInterval{{TierLabel: info.Resolution, PerRequestPrice: &price}}
			key := &APIKey{ID: 2, UserID: 1, User: &User{ID: 1}, GroupID: i64p(gid), Group: &Group{ID: gid, Platform: PlatformOpenAI, RateMultiplier: 1}}
			store := &seedanceWorkerStore{due: make(chan *SeedanceQueueTask, 1), done: make(chan *SeedanceQueueTask, 1)}
			worker := NewSeedanceQueueTasks(store, svc, &APIKeyService{apiKeyRepo: &seedanceQueueKeyRepo{key: key}}, nil)
			if tc.mode == BillingModePerRequest && len(info.InputVideoURLs) > 0 {
				_, err = worker.Submit(ctx, key, account, nil, tc.model, tc.model, tc.model, payload, "idem")
				require.ErrorIs(t, err, ErrVideoPricingNotConfigured)
				card.Intervals = append(card.Intervals, PricingInterval{TierLabel: "reference-" + info.Resolution, PerRequestPrice: &ref})
			}
			estimate, ok := svc.EstimateInflightReservation(ctx, key, InflightEstimateRequest{Kind: InflightEstimateVideo, Model: tc.model, VideoDurationSeconds: info.DurationSeconds, VideoResolution: info.Resolution, VideoPricingTier: info.Resolution, VideoHasReference: len(info.InputVideoURLs) > 0})
			require.True(t, ok)
			require.InDelta(t, tc.reserve, estimate, 1e-7)
			task, err := worker.Submit(ctx, key, account, nil, tc.model, tc.model, tc.model, payload, "idem")
			require.NoError(t, err)
			require.InDelta(t, tc.reserve, task.ReservedCost, 1e-7)
			require.True(t, strings.HasPrefix(task.ID, ProviderVideoTaskPrefix))
			up := &grokMediaContentUpstreamStub{responses: []*http.Response{
				grokMediaContentStatusResponse(`{"id":"job","status":"queued"}`),
				grokMediaContentStatusResponse(`{"id":"job","status":"in_progress","progress":"35%"}`),
				grokMediaContentStatusResponse(tc.result),
			}}
			svc.httpUpstream = up
			card.Intervals = nil
			worker.Start()
			defer worker.Stop()
			select {
			case task = <-store.done:
			case <-time.After(3 * time.Second):
				t.Fatal("worker timed out")
			}
			require.Equal(t, "charged", task.BillingState)
			require.Equal(t, 1, billing.calls)
			require.InDelta(t, tc.charge, billing.lastCmd.BalanceCost, 1e-7)
			require.Equal(t, info.Resolution, *usage.lastLog.VideoResolution)
			require.Len(t, up.requests, 3)
			require.Equal(t, "/v1/videos", up.requests[0].URL.Path)
			require.Equal(t, "/v1/videos/job", up.requests[1].URL.Path)
			require.Nil(t, up.requests[0].GetBody)
			sent, err := io.ReadAll(up.requests[0].Body)
			require.NoError(t, err)
			if endpoint == OpenAIEndpointCapabilityHaojiVideo {
				require.Equal(t, task.ID, gjson.GetBytes(sent, "metadata.client_request_id").String())
				require.Equal(t, tc.model, gjson.GetBytes(sent, "model").String())
				if tc.model == "muse2" {
					require.True(t, gjson.GetBytes(sent, "extra_parameters.keep_clip_sound").Bool())
					require.Equal(t, int64(10), gjson.GetBytes(sent, "seconds").Int())
				}
			} else {
				require.JSONEq(t, string(payload), string(sent))
			}
		})
	}
}

func TestVideoProviderDownloadAndEvidence(t *testing.T) {
	ctx := context.Background()
	acct := seedanceTestAccount()
	acct.Credentials["base_url"] = "https://across.fyi"
	task := &SeedanceQueueTask{AccountID: acct.ID, Provider: acrossVideoProvider, Model: "happywanJM", UpstreamModel: "happywanJM", UpstreamID: "job", Seconds: "5", HasBillableReference: true, BillingMode: BillingModeVideo}
	video := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"video/mp4"}}, Body: io.NopCloser(strings.NewReader("video"))}
	up := &grokMediaContentUpstreamStub{responses: []*http.Response{grokMediaContentStatusResponse(`{"id":"job","status":"completed","video_url":"https://cdn.example.org/file.mp4?sig=1"}`), video}}
	svc := &OpenAIGatewayService{httpUpstream: up}
	resp, err := svc.openProviderVideoContent(ctx, acct, task)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Len(t, up.requests, 2)
	require.Equal(t, "Bearer ark-secret", up.requests[0].Header.Get("Authorization"))
	require.Empty(t, up.requests[1].Header.Get("Authorization"))
	require.True(t, HTTPUpstreamPublicHostsOnly(up.requests[1].Context()))
	require.False(t, task.acceptProviderUsage(SeedanceQueueStatus{}))
	require.True(t, task.acceptProviderUsage(SeedanceQueueStatus{ReferenceSeconds: 7.3}))
	require.Equal(t, 8.0, task.ReferenceSeconds)
	for _, pending := range []string{`{"delivery":{"available":false},"usage":{"state":"final","seconds":10}}`, `{"usage":{"state":"provisional"}}`} {
		st := SeedanceQueueStatus{State: "completed"}
		normalizeProviderStatus(&st, []byte(pending), haojiVideoProvider)
		require.Equal(t, "in_progress", st.State)
	}
	acct.Credentials["base_url"] = "https://haoji.io"
	_, err = svc.openProviderVideoContent(ctx, acct, task)
	require.Error(t, err)
	require.Len(t, up.requests, 2)
}

func TestVideoAcrossMeasuresReferenceSumBeforeAdmission(t *testing.T) {
	const model = "happywanJM"
	const gid int64 = 71
	ctx := WithVideoEndpoint(context.Background(), OpenAIEndpointCapabilityAcrossVideo)
	acct := seedanceTestAccount()
	acct.Credentials["base_url"] = "https://across.fyi"
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(&openAIRecordUsageLogRepoStub{}, &openAIRecordUsageBillingRepoStub{}, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	svc.resolver = newOpenAIImageChannelPricingResolverForTest(t, gid, "happywanjm", 0.10)
	card := svc.resolver.channelService.cache.Load().(*channelCache).pricingByGroupModel[channelModelKey{groupID: gid, model: "happywanjm"}]
	card.BillingMode = BillingModeVideo
	up := &grokMediaContentUpstreamStub{}
	for _, ms := range []uint32{25100, 22100} {
		mvhd := make([]byte, 24)
		binary.BigEndian.PutUint32(mvhd[12:], 1000)
		binary.BigEndian.PutUint32(mvhd[16:], ms)
		file := yyTestBox("moov", yyTestBox("mvhd", mvhd))
		up.responses = append(up.responses, &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"video/mp4"}}, Body: io.NopCloser(bytes.NewReader(file))})
	}
	svc.httpUpstream = up
	store := &seedanceWorkerStore{due: make(chan *SeedanceQueueTask, 1)}
	worker := NewSeedanceQueueTasks(store, svc, nil, nil)
	key := &APIKey{ID: 2, UserID: 1, GroupID: i64p(gid), Group: &Group{ID: gid, Platform: PlatformOpenAI, RateMultiplier: 1}}
	payload := []byte(`{"model":"happywanJM","prompt":"sea","seconds":5,"resolution":"720p","reference_videos":["https://cdn.example.org/a.mp4","https://cdn.example.org/b.mp4"]}`)
	task, err := worker.Submit(ctx, key, acct, nil, model, model, model, payload, "")
	require.NoError(t, err)
	require.Equal(t, 48.0, task.ReferenceSeconds)
	require.InDelta(t, 5.30, task.ReservedCost, 1e-8)
	require.True(t, task.acceptProviderUsage(SeedanceQueueStatus{}))
	require.Len(t, up.requests, 2)
	for _, req := range up.requests {
		require.Equal(t, "GET", req.Method)
		require.True(t, HTTPUpstreamPublicHostsOnly(req.Context()))
		require.Empty(t, req.Header.Get("Authorization"))
	}
}

func TestVideoPreviewBinding(t *testing.T) {
	now := time.Now()
	preview := &SeedanceQueueTask{ID: "video_job_local", Provider: acrossVideoProvider, Model: "kling-4.5", UpstreamID: "remote", AccountID: 4, State: "completed", Resolution: "480p", Seconds: "17", CompletedAt: &now}
	body := []byte(`{"model":"kling-4.5","resolution":"1080p","draft_task_id":"video_job_local"}`)
	ctx, n, err := BindVideoPreview(context.Background(), preview, body)
	require.NoError(t, err)
	require.Equal(t, 17, n)
	wire, err := upstreamPreviewPayload(ctx, 4, body)
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"kling-4.5","resolution":"1080p","draft_task_id":"remote","seconds":17}`, string(wire))
	_, err = upstreamPreviewPayload(ctx, 5, body)
	require.ErrorIs(t, err, ErrSeedanceQueueTaskNotFound)
	_, _, err = BindVideoPreview(ctx, preview, []byte(`{"draft_task_id":"video_job_local","seconds":5}`))
	require.Error(t, err)
	now = now.Add(-15 * 24 * time.Hour)
	_, _, err = BindVideoPreview(ctx, preview, body)
	require.Error(t, err)
}
