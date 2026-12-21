package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// GrokImages handles xAI image generation/editing through Grok groups.
func (h *OpenAIGatewayHandler) GrokImages(c *gin.Context) {
	endpoint := service.GrokMediaEndpointImagesGenerations
	if strings.Contains(c.Request.URL.Path, "/images/edits") {
		endpoint = service.GrokMediaEndpointImagesEdits
	}
	h.handleGrokMedia(c, endpoint, "")
}

// GrokVideoGeneration handles xAI video generation through Grok groups.
func (h *OpenAIGatewayHandler) GrokVideoGeneration(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideosGenerations, "")
}

// GrokVideoEdit handles asynchronous xAI video edits through Grok groups.
func (h *OpenAIGatewayHandler) GrokVideoEdit(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideosEdits, "")
}

// GrokVideoExtension handles asynchronous xAI video extensions through Grok groups.
func (h *OpenAIGatewayHandler) GrokVideoExtension(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideosExtensions, "")
}

// GrokVideoStatus handles xAI video status retrieval through Grok groups.
func (h *OpenAIGatewayHandler) GrokVideoStatus(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideoStatus, c.Param("request_id"))
}

// GrokVideoContent proxies downloadable video content through the task's upstream account.
func (h *OpenAIGatewayHandler) GrokVideoContent(c *gin.Context) {
	h.handleGrokMedia(c, service.GrokMediaEndpointVideoContent, c.Param("request_id"))
}

func (h *OpenAIGatewayHandler) handleGrokMedia(c *gin.Context, endpoint service.GrokMediaEndpoint, requestID string) {
	platform := service.PlatformGrok
	unifiedVideo := !endpoint.IsSeedance() && (endpoint.IsVideoGenerationRequest() || endpoint.IsVideoLookupRequest())
	if unifiedVideo {
		service.UsePublicVideoErrors(c)
	}
	forwardAttempted := false
	noAccount := func() {
		if unifiedVideo {
			if forwardAttempted {
				h.errorResponse(c, http.StatusBadGateway, "video_service_unavailable", "The video service is temporarily unavailable.")
				return
			}
			const code = "video_no_eligible_account"
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{"type": code, "code": code, "message": "Video generation capacity is temporarily unavailable.", "submitted": false}})
			return
		}
		if endpoint.IsSeedance() {
			h.errorResponse(c, http.StatusServiceUnavailable, "seedance_no_eligible_account", "No eligible Seedance accounts")
			return
		}
		h.errorResponse(c, http.StatusServiceUnavailable, "grok_media_no_eligible_account", "No eligible Grok media accounts")
	}
	if endpoint.IsSeedance() {
		platform = service.PlatformOpenAI
	}
	streamStarted := false
	defer h.recoverResponsesPanic(c, &streamStarted)

	requestStart := time.Now()
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}

	reqLog := requestLogger(
		c,
		"handler.openai_gateway.grok_media",
		zap.Int64("user_id", subject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
		zap.String("endpoint", string(endpoint)),
	)
	videoOwner := service.VideoTaskOwner{UserID: subject.UserID, APIKeyID: apiKey.ID}
	if (endpoint == service.GrokMediaEndpointVideoStatus || endpoint == service.GrokMediaEndpointVideoContent) &&
		service.IsQueueVideoID(requestID) {
		h.serveSeedanceQueueTask(c, apiKey, requestID, endpoint == service.GrokMediaEndpointVideoContent)
		return
	}
	var videoRecord *service.VideoTaskRecord
	if endpoint.IsVideoLookupRequest() && h.videoTasks != nil {
		record, recordErr := h.videoTasks.GetRecord(c.Request.Context(), videoOwner, requestID)
		if recordErr == nil {
			videoRecord = record
			if endpoint == service.GrokMediaEndpointVideoContent && h.serveStoredGrokVideoContent(c, videoOwner, record) {
				return
			}
			if endpoint == service.GrokMediaEndpointVideoStatus &&
				(record.Status == service.VideoTaskStatusFailed ||
					(record.Status == service.VideoTaskStatusCompleted && strings.TrimSpace(record.VideoURL) != "")) {
				writeStoredGrokVideoStatus(c, record)
				return
			}
		} else if !errors.Is(recordErr, service.ErrVideoTaskNotFound) {
			reqLog.Warn("grok_media.video_task_lookup_failed", zap.Error(recordErr))
		}
	}
	if !h.ensureResponsesDependencies(c, reqLog) {
		return
	}

	var body []byte
	var err error
	if endpoint.RequiresRequestBody() {
		body, err = pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
		if err != nil {
			if handleRequestBodyReadError(c, reqLog, err) {
				return
			}
			status, message := requestBodyReadFailure(reqLog, c.Request, err)
			h.errorResponse(c, status, "invalid_request_error", message)
			return
		}
		if len(body) == 0 {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
			return
		}
	}

	contentType := c.GetHeader("Content-Type")
	requestInfo := service.ParseGrokMediaRequest(contentType, body)
	if endpoint == service.SeedanceEndpointCreate {
		requestInfo, err = service.ParseSeedanceRequest(body)
		if err != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
	}
	requestModel := requestInfo.Model
	videoBillingModel := ""
	var queuePayload []byte
	videoCreate := endpoint == service.GrokMediaEndpointVideosGenerations
	managedVideo := videoCreate && service.IsManagedVideoModel(requestModel)
	var videoEndpoint service.OpenAIEndpointCapability
	if managedVideo {
		if apiKey.Group == nil || (apiKey.Group.Platform != service.PlatformOpenAI && apiKey.Group.Platform != service.PlatformComposite) ||
			!apiKey.Group.ModelAllowlist.Allows(requestModel) || !service.GroupAllowsImageGeneration(apiKey.Group) {
			h.errorResponse(c, http.StatusForbidden, "permission_error", "Video generation is not enabled for this model in the current group.")
			return
		}
		ctx := c.Request.Context()
		if id := service.VideoClientRequestID(requestModel, body); id != "" && c.GetHeader("Idempotency-Key") == "" {
			c.Request.Header.Set("Idempotency-Key", id)
		}
		if idem := c.GetHeader("Idempotency-Key"); idem != "" && len(idem) <= 256 && h.seedanceQueue != nil {
			videoEndpoint, err = h.seedanceQueue.ReplayEndpoint(ctx, apiKey, idem)
		}
		if videoEndpoint == "" && err == nil {
			videoEndpoint, err = h.gatewayService.ResolveVideoEndpoint(ctx, apiKey, requestModel)
		}
		if err != nil {
			if errors.Is(err, service.ErrVideoStudioModelNotAllowed) {
				h.errorResponse(c, http.StatusForbidden, "permission_error", "Video model is not available for this group.")
			} else if errors.Is(err, service.ErrNoAvailableAccounts) {
				reqLog.Warn("video.account_select_failed", zap.Error(err), zap.String("model", requestModel))
				markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				noAccount()
			} else {
				h.seedanceQueueError(c, err)
			}
			return
		}
		c.Request = c.Request.WithContext(service.WithVideoEndpoint(ctx, videoEndpoint))
	}
	yyOfficial := videoEndpoint == service.OpenAIEndpointCapabilityYY2OfficialVideo
	yyCommon := videoEndpoint == service.OpenAIEndpointCapabilityYY2CommonVideo
	providerCreate := videoEndpoint == service.OpenAIEndpointCapabilityHaojiVideo || videoEndpoint == service.OpenAIEndpointCapabilityAcrossVideo
	queueCreate := providerCreate || yyOfficial || yyCommon || videoEndpoint == service.OpenAIEndpointCapabilitySeedanceQueue
	legacyMuse := videoEndpoint == service.OpenAIEndpointCapabilityMuseVideo
	omniCreate := videoCreate && !queueCreate && service.IsGeminiOmniVideoModel(requestModel)
	var queuePricingTier string
	var previewAccountID int64
	if queueCreate {
		platform = service.PlatformOpenAI
		switch {
		case providerCreate:
			requestInfo, queuePayload, err = service.ParseProviderVideoRequest(videoEndpoint, requestModel, contentType, body)
			queuePricingTier = requestInfo.Resolution
		case yyCommon:
			if !service.IsYYCommonVideoModel(requestModel) {
				h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Video model is not available for this group.")
				return
			}
			requestInfo, queuePayload, err = service.ParseYYCommonVideoRequest(contentType, body)
			if err == nil {
				queuePricingTier = service.YYCommonVideoPricingTier(requestModel, queuePayload)
			}
		case yyOfficial:
			if !service.IsYYVideoModel(requestModel) {
				h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Video model is not available for this group.")
				return
			}
			requestInfo, queuePayload, err = service.ParseYYVideoRequest(contentType, body)
		default:
			requestInfo, queuePayload, err = service.ParseSeedanceQueueRequest(contentType, body)
		}
		if err != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
	}
	if legacyMuse {
		requestInfo, err = service.ParseMuseVideoRequest(body)
		if err != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
		requestModel = requestInfo.Model
		platform = service.PlatformOpenAI
	}
	if omniCreate {
		requestInfo, err = service.ParseGeminiOmniVideoRequest(body)
		if err != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
		requestModel = requestInfo.Model
		platform = service.PlatformGemini
	}
	lookupTask := videoRecord
	if endpoint.IsVideoLookupRequest() && !endpoint.IsSeedance() {
		if lookupTask == nil && (endpoint == service.GrokMediaEndpointVideoContent || (apiKey.Group != nil && apiKey.Group.Platform == service.PlatformComposite)) {
			// The owner's create snapshot can recover the provider and output
			// settings when task history is temporarily unavailable.
			if pending, pendingErr := h.gatewayService.LoadGrokVideoPendingBilling(c.Request.Context(), requestID, subject.UserID, apiKey.ID); pendingErr == nil && pending != nil {
				lookupTask = &service.VideoTaskRecord{
					Metadata:      service.VideoTaskMetadata{Model: pending.Model, Resolution: pending.VideoResolution, AspectRatio: pending.AspectRatio},
					UpstreamModel: pending.UpstreamModel,
				}
			}
		}
		platform = videoLookupPlatform(apiKey.Group, lookupTask)
	}
	routingModel := service.NormalizeGrokMediaModelForEndpoint(endpoint, requestModel, requestInfo.HasInputImage())
	studioModel := legacyMuse || omniCreate
	if endpoint == service.GrokMediaEndpointVideosGenerations && (studioModel || queueCreate) {
		routingModel = h.gatewayService.ResolveVideoStudioRoutingModel(c.Request.Context(), apiKey.GroupID, requestModel)
	}
	if endpoint.IsGenerationRequest() && strings.TrimSpace(requestModel) == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	if endpoint.IsVideoLookupRequest() && strings.TrimSpace(requestID) == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "request_id is required")
		return
	}
	if apiKey.Group != nil && apiKey.Group.Platform == service.PlatformComposite {
		// Video lookups have no model for the routing middleware. Keep quota
		// checks and usage attribution on the provider recovered above.
		c.Request = c.Request.WithContext(service.WithResolvedTargetPlatform(c.Request.Context(), platform))
	}

	reqLog = reqLog.With(zap.String("model", requestModel))
	setOpsRequestContext(c, requestModel, false)
	setOpsEndpointContext(c, "", int16(service.RequestTypeSync))

	if endpoint.IsGenerationRequest() {
		if !service.GroupAllowsImageGeneration(apiKey.Group) {
			h.errorResponse(c, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
			return
		}
		if queueCreate && h.replayQueueVideoTask(c, apiKey, requestModel, queuePayload) {
			return
		}
		if providerCreate && requestModel == "kling-4.5" {
			if draftID := service.VideoPreviewID(queuePayload); draftID != "" {
				preview, lookupErr := h.seedanceQueue.Lookup(c.Request.Context(), apiKey, draftID)
				if lookupErr != nil {
					h.seedanceQueueError(c, lookupErr)
					return
				}
				ctx, seconds, bindErr := service.BindVideoPreview(c.Request.Context(), preview, queuePayload)
				if bindErr != nil {
					h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", bindErr.Error())
					return
				}
				previewAccountID, requestInfo.DurationSeconds = preview.AccountID, seconds
				c.Request = c.Request.WithContext(ctx)
			}
		}
		if studioModel || queueCreate {
			// Do not incur upstream generation cost without a configured quote.
			quote, pricingErr := h.gatewayService.VideoStudioPricing(c.Request.Context(), apiKey, requestModel)
			if pricingErr != nil {
				h.errorResponse(c, http.StatusServiceUnavailable, "video_pricing_unavailable", "Configure model pricing for "+requestModel+" before generating videos")
				return
			}
			videoBillingModel = quote.BillingModel
			if providerCreate || yyOfficial || yyCommon || omniCreate {
				label := requestInfo.Resolution
				if yyCommon {
					label = queuePricingTier
				}
				if tier, ok := quote.Tiers[label]; !ok || !tier.Configured {
					h.errorResponse(c, http.StatusServiceUnavailable, "video_pricing_unavailable", "Configure model pricing for the selected video tier before generating")
					return
				}
			}
		}
		if moderationBody := requestInfo.ModerationBody(); len(moderationBody) > 0 {
			decision := h.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIImages, requestModel, moderationBody)
			if decision != nil && !decision.AllowNextStage {
				h.openAISecurityAuditError(c, decision)
				return
			}
		}
		imageReleaseFunc, acquired := h.acquireImageGenerationSlot(c, streamStarted)
		if !acquired {
			return
		}
		if imageReleaseFunc != nil {
			defer imageReleaseFunc()
		}
	}

	if h.errorPassthroughService != nil {
		service.BindErrorPassthroughService(c, h.errorPassthroughService)
	}

	subscription, _ := middleware2.GetSubscriptionFromContext(c)
	service.SetOpsLatencyMs(c, service.OpsAuthLatencyMsKey, time.Since(requestStart).Milliseconds())

	userReleaseFunc, acquired := h.acquireResponsesUserSlot(c, subject.UserID, subject.Concurrency, false, &streamStarted, reqLog)
	if !acquired {
		return
	}
	if userReleaseFunc != nil {
		defer userReleaseFunc()
	}

	if endpoint.IsGenerationRequest() {
		quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
		if quotaPlatform == "" {
			quotaPlatform = platform
		}
		if err := h.billingCacheService.CheckBillingEligibility(c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription, quotaPlatform); err != nil {
			reqLog.Info("grok_media.billing_eligibility_check_failed", zap.Error(err))
			status, code, message, retryAfter := billingErrorDetails(err)
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
			}
			h.errorResponse(c, status, code, message)
			return
		}
	}

	// 余额模式在途预留（与计费同口径估算；计费任务扣减余额缓存后才释放）。
	estimateModel := routingModel
	if studioModel || queueCreate {
		// The estimator resolves channel pricing itself and needs the public
		// model to retain provider duration and resolution through aliases.
		estimateModel = requestModel
	}
	estimate := grokMediaInflightEstimate(endpoint, estimateModel, requestInfo, body)
	estimate.VideoPricingTier = queuePricingTier
	estimate.VideoHasReference = providerCreate && len(requestInfo.InputVideoURLs) > 0
	inflightDone, inflightErr := reserveInflightBalance(c, h.billingCacheService, h.gatewayService, apiKey, subscription, estimate)
	if inflightErr != nil {
		status, code, message, retryAfter := billingErrorDetails(inflightErr)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
		return
	}
	defer inflightDone()

	sessionSeed := body
	if len(sessionSeed) == 0 && strings.TrimSpace(requestID) != "" {
		sessionSeed = []byte(requestID)
	}
	sessionHash := h.gatewayService.GenerateExplicitSessionHash(c, sessionSeed)
	boundLookupAccountID := previewAccountID
	if previewAccountID > 0 {
		sessionHash = service.GrokMediaVideoRequestSessionHash(service.VideoPreviewID(queuePayload), subject.UserID, apiKey.ID)
	}
	if endpoint.IsVideoLookupRequest() {
		sessionHash = service.GrokMediaVideoRequestSessionHash(requestID, subject.UserID, apiKey.ID)
		if videoRecord != nil && videoRecord.AccountID > 0 {
			boundLookupAccountID = videoRecord.AccountID
			err = h.gatewayService.BindGrokMediaVideoRequestAccount(
				c.Request.Context(), apiKey.GroupID, requestID, subject.UserID, apiKey.ID, videoRecord.AccountID,
			)
		} else {
			boundLookupAccountID, err = h.gatewayService.ResolveGrokMediaVideoRequestAccount(
				c.Request.Context(), apiKey.GroupID, requestID, subject.UserID, apiKey.ID,
			)
		}
		if err != nil || boundLookupAccountID <= 0 {
			reqLog.Info("grok_media.video_lookup_owner_binding_missing", zap.Error(err))
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
			return
		}
	}
	// Media requests use media pricing, so they are exempt from token profit control.
	requestCtx := service.WithOpenAIProfitControlSuppressed(c.Request.Context())
	if apiKey.Group != nil && apiKey.Group.Platform == service.PlatformComposite {
		requestCtx = service.WithResolvedTargetPlatform(service.WithoutCompositeRouteContext(requestCtx), platform)
	}
	if endpoint == service.GrokMediaEndpointVideoContent && platform == service.PlatformOpenAI {
		if lookupTask == nil {
			h.errorResponse(c, http.StatusServiceUnavailable, "video_task_unavailable", "Video output settings are unavailable. Retry the download.")
			return
		}
		requestCtx = service.WithMuseVideoOutput(requestCtx, lookupTask.Metadata)
	}
	profitVetoCount := 0
	var videoContentAccount *service.Account
	if endpoint == service.GrokMediaEndpointVideoContent && videoRecord != nil && h.videoTasks != nil {
		requestCtx = service.WithGrokVideoContentPersister(requestCtx, func(ctx context.Context, id, contentType string, data []byte) error {
			if storeErr := h.videoTasks.StoreContent(ctx, videoOwner, id, contentType, data); storeErr != nil {
				_ = h.videoTasks.MarkDeliveryError(ctx, videoOwner, id, storeErr)
				return storeErr
			}
			deliveredRecord, recordErr := h.videoTasks.GetRecord(ctx, videoOwner, id)
			if recordErr != nil {
				return recordErr
			}
			if deliveredRecord.BillingStatus == service.VideoTaskBillingCharged {
				return nil
			}
			if billingErr := recordDeliveredGrokVideoUsage(h, apiKey, subscription, videoContentAccount, deliveredRecord); billingErr != nil {
				_ = h.videoTasks.MarkBilling(ctx, videoOwner, id, service.VideoTaskBillingFailed, billingErr)
				reqLog.Error("grok_media.delivered_video_billing_failed", zap.String("request_id", id), zap.Error(billingErr))
				return nil
			}
			if billingStateErr := h.videoTasks.MarkBilling(ctx, videoOwner, id, service.VideoTaskBillingCharged, nil); billingStateErr != nil {
				reqLog.Error("grok_media.persist_video_billing_state_failed", zap.String("request_id", id), zap.Error(billingStateErr))
			}
			return nil
		})
	}
	failedAccountIDs := make(map[int64]struct{})
	sameAccountRetryCount := make(map[int64]int)
	var lastFailoverErr *service.UpstreamFailoverError
	var oauth429FailoverState service.OpenAIOAuth429FailoverState
	mediaEligibilityRejected := false
	switchCount := 0
	videoCreateStartedAt := ""
	if isGrokVideoCreateEndpoint(endpoint) {
		videoCreateStartedAt = service.GrokVideoPendingCreatedAtNow()
	}
	maxAccountSwitches := h.maxAccountSwitches
	if maxAccountSwitches <= 0 {
		maxAccountSwitches = 3
	}
	routingStart := time.Now()
	requiredCapability := grokMediaRequiredCapability(endpoint)
	switch {
	case queueCreate || legacyMuse:
		requiredCapability = videoEndpoint
	case omniCreate:
		requiredCapability = service.OpenAIEndpointCapabilityGeminiOmniVideo
	}
	var accountReleaseFunc func()
	releaseAccount := func() {
		if accountReleaseFunc != nil {
			accountReleaseFunc()
			accountReleaseFunc = nil
		}
	}
	defer releaseAccount()

	for {
		releaseAccount()
		if failoverClientGone(c) {
			return
		}
		var selection *service.AccountSelectionResult
		var scheduleDecision service.OpenAIAccountScheduleDecision
		if boundLookupAccountID > 0 {
			selection, scheduleDecision, err = h.gatewayService.SelectMediaVideoRequestAccount(
				requestCtx, apiKey.GroupID, sessionHash, boundLookupAccountID, routingModel, platform,
			)
		} else {
			selection, scheduleDecision, err = h.gatewayService.SelectAccountWithSchedulerForCapability(
				requestCtx,
				apiKey.GroupID,
				"",
				sessionHash,
				routingModel,
				failedAccountIDs,
				service.OpenAIUpstreamTransportHTTPSSE,
				requiredCapability,
				false,
				false,
				false,
				platform,
			)
		}
		// Own an eagerly acquired slot before any rejection or eligibility probe.
		// Forwarding takes over the same once-only release after admission.
		if selection != nil && selection.Acquired {
			selection.ReleaseFunc = wrapReleaseOnDone(requestCtx, selection.ReleaseFunc)
			accountReleaseFunc = selection.ReleaseFunc
		}
		if err != nil {
			if failoverClientGone(c) {
				reqLog.Info("grok_media.account_select_aborted_client_disconnected", zap.Error(err))
				return
			}
			if boundLookupAccountID > 0 && errors.Is(err, service.ErrNoAvailableAccounts) {
				h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
				return
			}
			reqLog.Warn("grok_media.account_select_failed",
				zap.Error(err),
				zap.String("required_capability", string(requiredCapability)),
				zap.String("routing_model", routingModel),
				zap.Int("excluded_account_count", len(failedAccountIDs)),
			)
			if endpoint.IsGenerationRequest() && errors.Is(err, service.ErrNoAvailableAccounts) &&
				(len(failedAccountIDs) == 0 || (mediaEligibilityRejected && lastFailoverErr == nil)) {
				markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				noAccount()
				return
			}
			if len(failedAccountIDs) == 0 {
				cls := classifyNoAccountErrorFromGin(c, h.gatewayService, apiKey, requestModel, routingModel, platform)
				if !cls.ModelNotFound {
					markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				}
				h.errorResponse(c, cls.Status, cls.ErrType, cls.Message)
				return
			}
			if lastFailoverErr != nil {
				h.handleFailoverExhausted(c, lastFailoverErr, false)
			} else {
				h.errorResponse(c, http.StatusBadGateway, "api_error", "Upstream request failed")
			}
			return
		}
		if selection == nil || selection.Account == nil {
			if endpoint.IsGenerationRequest() {
				markOpsRoutingCapacityLimited(c)
				noAccount()
				return
			}
			cls := classifyNoAccountErrorFromGin(c, h.gatewayService, apiKey, requestModel, routingModel, platform)
			if !cls.ModelNotFound {
				markOpsRoutingCapacityLimited(c)
			}
			h.errorResponse(c, cls.Status, cls.ErrType, cls.Message)
			return
		}
		if failoverClientGone(c) {
			return
		}
		if boundLookupAccountID > 0 && selection.Account.ID != boundLookupAccountID {
			reqLog.Warn("grok_media.video_lookup_bound_account_unavailable",
				zap.Int64("bound_account_id", boundLookupAccountID),
				zap.Int64("selected_account_id", selection.Account.ID),
			)
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
			return
		}

		reqLog.Debug("grok_media.account_schedule_decision",
			zap.String("layer", scheduleDecision.Layer),
			zap.Bool("sticky_session_hit", scheduleDecision.StickySessionHit),
			zap.Int("candidate_count", scheduleDecision.CandidateCount),
			zap.Int("top_k", scheduleDecision.TopK),
			zap.Int64("latency_ms", scheduleDecision.LatencyMs),
			zap.Float64("load_skew", scheduleDecision.LoadSkew),
		)

		account := selection.Account
		if endpoint == service.GrokMediaEndpointVideoContent {
			videoContentAccount = account
		}
		if endpoint.IsGenerationRequest() && platform == service.PlatformGrok {
			eligible, eligibilityReason, eligibilityErr := h.ensureGrokMediaAccountEligibility(requestCtx, account)
			if !eligible {
				releaseAccount()
				mediaEligibilityRejected = true
				failedAccountIDs[account.ID] = struct{}{}
				reqLog.Warn("grok_media.account_eligibility_rejected",
					zap.Int64("account_id", account.ID),
					zap.String("reason", eligibilityReason),
					zap.Bool("probe_failed", eligibilityErr != nil),
				)
				if switchCount >= maxAccountSwitches {
					markOpsRoutingCapacityLimited(c)
					noAccount()
					return
				}
				switchCount++
				continue
			}
		}
		if failoverClientGone(c) {
			return
		}
		if rejectSelectedAccountIfModerated(c, account.ID, selectionReleaseFunc(selection), h.openAISecurityAuditError) {
			return
		}
		sessionHash = ensureOpenAIPoolModeSessionHash(sessionHash, account)
		setOpsSelectedAccount(c, account.ID, account.Platform)

		admissionSessionHash := sessionHash
		if boundLookupAccountID > 0 {
			// Waiting must not replace the video ownership TTL with text sticky TTL.
			admissionSessionHash = ""
		}
		var slotResult openAISlotAcquireResult
		accountReleaseFunc, slotResult = h.acquireResponsesAccountSlot(c, apiKey.GroupID, admissionSessionHash, selection, false, &streamStarted, reqLog)
		if slotResult == openAISlotAcquireProfitVetoed {
			// 媒体路径已显式豁免利润门（suppress 标记），此分支仅防御性兜底，
			// 同样受否决上限约束。
			if !recordOpenAIProfitVeto(failedAccountIDs, account.ID, &profitVetoCount) {
				h.handleOpenAIProfitVetoExhausted(c, streamStarted, reqLog, profitVetoCount)
				return
			}
			continue
		}
		if slotResult != openAISlotAcquireOK {
			return
		}

		service.SetOpsLatencyMs(c, service.OpsRoutingLatencyMsKey, time.Since(routingStart).Milliseconds())
		if queueCreate {
			h.submitQueueVideoTask(c, apiKey, account, subscription, requestModel, videoBillingModel, queuePayload)
			return
		}
		forwardStart := time.Now()
		forwardAttempted = true
		writerSizeBeforeForward := c.Writer.Size()
		result, err := func() (*service.OpenAIForwardResult, error) {
			defer releaseAccount()
			if endpoint.IsSeedance() {
				return h.gatewayService.ForwardSeedance(requestCtx, c, account, endpoint, requestID, body)
			}
			return h.gatewayService.ForwardGrokMedia(requestCtx, c, account, endpoint, requestID, body, contentType)
		}()

		forwardDurationMs := time.Since(forwardStart).Milliseconds()
		upstreamLatencyMs, _ := getContextInt64(c, service.OpsUpstreamLatencyMsKey)
		responseLatencyMs := forwardDurationMs
		if upstreamLatencyMs > 0 && forwardDurationMs > upstreamLatencyMs {
			responseLatencyMs = forwardDurationMs - upstreamLatencyMs
		}
		service.SetOpsLatencyMs(c, service.OpsResponseLatencyMsKey, responseLatencyMs)

		if result != nil && result.GrokContentPolicyRejection {
			// Content refusals are terminal and have their own fixed fee, even
			// when no image/audio/video output was generated.
			recordGrokMediaUsage(c, h, reqLog, apiKey, subject, subscription, account, result, result.Model, body, requestID)
			return
		}
		if err != nil {
			var validationErr *service.GrokMediaInputValidationError
			if errors.As(err, &validationErr) {
				h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", validationErr.Error())
				return
			}
			if endpoint.IsVideoLookupRequest() && videoRecord != nil && h.videoTasks != nil {
				if recordErr := h.videoTasks.RecordLookupError(requestCtx, videoOwner, requestID, grokVideoLookupErrorEvidence(err)); recordErr != nil {
					reqLog.Warn("grok_media.persist_video_lookup_error_failed", zap.String("request_id", requestID), zap.Error(recordErr))
				}
			}
			var failoverErr *service.UpstreamFailoverError
			if errors.As(err, &failoverErr) {
				if failoverClientGone(c) {
					reqLog.Info("grok_media.failover_aborted_client_disconnected",
						zap.Int64("account_id", account.ID),
						zap.Int("upstream_status", failoverErr.StatusCode),
					)
					return
				}
				if failoverErr.ShouldReportAccountScheduleFailure() {
					h.gatewayService.ReportOpenAIAccountScheduleResult(account, grokMediaScheduleModel(account, routingModel, nil), false, nil)
				}
				if c.Writer.Size() != writerSizeBeforeForward {
					h.handleFailoverExhausted(c, failoverErr, true)
					return
				}
				if !failoverErr.ShouldRetryNextAccount() {
					h.handleFailoverExhausted(c, failoverErr, false)
					return
				}
				if endpoint.IsVideoLookupRequest() {
					h.handleFailoverExhausted(c, failoverErr, false)
					return
				}
				if failoverErr.RetryableOnSameAccount {
					retryLimit := effectiveSameAccountRetryLimit(failoverErr, account)
					if sameAccountRetryAllowed(failoverErr, sameAccountRetryCount[account.ID], retryLimit) {
						sameAccountRetryCount[account.ID]++
						retryDelay := sameAccountRetryDelayFor(failoverErr, sameAccountRetryCount[account.ID])
						reqLog.Warn("grok_media.pool_mode_same_account_retry",
							zap.Int64("account_id", account.ID),
							zap.Int("upstream_status", failoverErr.StatusCode),
							zap.Int("retry_limit", sameAccountRetryLogLimit(failoverErr, retryLimit)),
							zap.Int("retry_count", sameAccountRetryCount[account.ID]),
							zap.Duration("retry_delay", retryDelay),
							zap.Duration("retry_budget_remaining", sameAccountRetryBudgetRemaining(failoverErr)),
						)
						select {
						case <-requestCtx.Done():
							return
						case <-time.After(retryDelay):
						}
						continue
					}
				}
				h.gatewayService.RecordOpenAIAccountSwitch()
				failedAccountIDs[account.ID] = struct{}{}
				lastFailoverErr = failoverErr
				if switchCount >= maxAccountSwitches {
					h.handleFailoverExhausted(c, failoverErr, false)
					return
				}
				switchCount++
				if h.gatewayService.ShouldStopOpenAIOAuth429Failover(account, failoverErr.StatusCode, switchCount, &oauth429FailoverState) {
					h.handleFailoverExhausted(c, failoverErr, false)
					return
				}
				reqLog.Warn("grok_media.upstream_failover_switching",
					zap.Int64("account_id", account.ID),
					zap.Int("upstream_status", failoverErr.StatusCode),
					zap.Int("switch_count", switchCount),
					zap.Int("max_switches", maxAccountSwitches),
				)
				continue
			}
			h.gatewayService.ReportOpenAIAccountScheduleResult(account, grokMediaScheduleModel(account, routingModel, nil), false, nil)
			if !service.IsResponseCommitted(c) && c.Writer.Size() == writerSizeBeforeForward {
				h.errorResponse(c, http.StatusBadGateway, "upstream_error", "Upstream request failed")
			}
			reqLog.Warn("grok_media.forward_failed",
				zap.Int64("account_id", account.ID),
				zap.Error(err),
			)
			return
		}

		h.gatewayService.ReportOpenAIAccountScheduleResult(account, grokMediaScheduleModel(account, routingModel, result), true, nil)
		if isGrokVideoCreateEndpoint(endpoint) && strings.TrimSpace(result.ResponseID) != "" {
			snapshotBillingModel := firstNonEmptyString(videoBillingModel, result.BillingModel, requestModel)
			groupID := int64(0)
			subscriptionID := int64(0)
			if subscription != nil {
				subscriptionID = subscription.ID
			}
			if apiKey.GroupID != nil {
				groupID = *apiKey.GroupID
			}
			operation := "text"
			if requestInfo.HasInputImage() || len(requestInfo.InputVideoURLs) > 0 {
				operation = "image"
			}
			if h.videoTasks != nil {
				recordErr := h.videoTasks.RecordSubmission(
					requestCtx,
					videoOwner,
					groupID,
					account.ID,
					result.ResponseID,
					service.VideoTaskMetadata{
						Operation:          operation,
						Model:              requestModel,
						Prompt:             requestInfo.Prompt,
						Resolution:         requestInfo.Resolution,
						AspectRatio:        requestInfo.AspectRatio,
						Duration:           requestInfo.DurationSeconds,
						Seed:               requestInfo.Seed,
						UpstreamModel:      result.UpstreamModel,
						BillingModel:       snapshotBillingModel,
						RequestPayloadHash: service.HashUsageRequestPayload(body),
						SubscriptionID:     subscriptionID,
					},
					result.GrokMediaResponseBody,
				)
				if recordErr != nil {
					reqLog.Warn("grok_media.persist_video_task_failed", zap.String("request_id", result.ResponseID), zap.Error(recordErr))
				}
			}
			if err := h.gatewayService.BindGrokMediaVideoRequestAccount(
				requestCtx, apiKey.GroupID, result.ResponseID, subject.UserID, apiKey.ID, account.ID,
			); err != nil {
				reqLog.Warn("grok_media.bind_video_request_account_failed",
					zap.Int64("account_id", account.ID),
					zap.String("request_id", result.ResponseID),
					zap.Error(err),
				)
			}
			// Defer billing until status polling observes video.url. Persist create-time
			// model/duration/resolution so status can still price if upstream omits them.
			// Retry once: missing pending causes silent underpricing (status omits resolution).
			pending := service.GrokVideoPendingBilling{
				Model:                requestModel,
				BillingModel:         snapshotBillingModel,
				UpstreamModel:        result.UpstreamModel,
				VideoResolution:      result.VideoResolution,
				VideoDurationSeconds: result.VideoDurationSeconds,
				OriginalModel:        clientRequestedModel(c, requestModel),
				// Wall-clock start for usage duration_ms: create accepted → first done discovery.
				CreatedAt: videoCreateStartedAt,
			}
			if service.IsMuseVideoModel(requestModel) {
				pending.AspectRatio = requestInfo.AspectRatio
			}
			if err := h.gatewayService.StoreGrokVideoPendingBilling(requestCtx, result.ResponseID, subject.UserID, apiKey.ID, pending); err != nil {
				reqLog.Warn("grok_media.store_video_pending_billing_failed_retrying",
					zap.Int64("account_id", account.ID),
					zap.String("request_id", result.ResponseID),
					zap.Error(err),
				)
				if err2 := h.gatewayService.StoreGrokVideoPendingBilling(requestCtx, result.ResponseID, subject.UserID, apiKey.ID, pending); err2 != nil {
					// Response body may already be committed; completion path will fail-closed
					// when pending is still missing and status cannot price duration.
					reqLog.Error("grok_media.store_video_pending_billing_failed",
						zap.Int64("account_id", account.ID),
						zap.String("request_id", result.ResponseID),
						zap.Error(err2),
					)
				}
			}
		}
		if endpoint == service.GrokMediaEndpointVideoStatus && videoRecord != nil && h.videoTasks != nil {
			if statusErr := h.videoTasks.UpdateStatus(requestCtx, videoOwner, requestID, http.StatusOK, result.GrokMediaResponseBody); statusErr != nil {
				reqLog.Warn("grok_media.persist_video_status_failed", zap.String("request_id", requestID), zap.Error(statusErr))
			}
		}
		// Seedance and Grok use durable completion claims so repeated status polls
		// charge only once. Custom Grok tasks charge after playable content is stored;
		// the completion path below is only for legacy or untracked Grok tasks.
		if endpoint == service.SeedanceEndpointStatus {
			if billResult := prepareSeedanceCompletionBilling(requestCtx, h, apiKey, subject, requestID, result); billResult != nil {
				recordGrokMediaUsage(c, h, reqLog, apiKey, subject, subscription, account, billResult, billResult.Model, body, requestID)
			}
		} else if (endpoint == service.GrokMediaEndpointVideoStatus || endpoint == service.GrokMediaEndpointVideoContent) && videoRecord == nil {
			taskID := strings.TrimSpace(requestID)
			if billResult := prepareGrokVideoCompletionBilling(requestCtx, h, reqLog, apiKey, subject, taskID, result); billResult != nil {
				recordGrokMediaUsage(c, h, reqLog, apiKey, subject, subscription, account, billResult, billResult.Model, body, taskID)
			}
		} else if shouldRecordGrokMediaUsage(endpoint, requestModel, result) {
			recordGrokMediaUsage(c, h, reqLog, apiKey, subject, subscription, account, result, requestModel, body, requestID)
		}
		reqLog.Debug("grok_media.request_completed",
			zap.Int64("account_id", account.ID),
			zap.Int("switch_count", switchCount),
		)
		return
	}
}

func (h *OpenAIGatewayHandler) ensureGrokMediaAccountEligibility(ctx context.Context, account *service.Account) (bool, string, error) {
	if account == nil {
		return false, "missing_account", errors.New("grok media account is required")
	}
	eligible, reason := account.GrokMediaGenerationEligibility()
	if eligible || reason != "billing_unobserved" {
		return eligible, reason, nil
	}
	if h == nil || h.grokMediaEligibilityProber == nil {
		return false, "billing_probe_unavailable", errors.New("grok media eligibility probe is not configured")
	}
	return h.grokMediaEligibilityProber.ProbeMediaEligibility(ctx, account.ID)
}

// A lookup carries no model. Recover its protocol from the owned task first;
// the current group's platform alone cannot distinguish composite video tasks.
func videoLookupPlatform(group *service.Group, record *service.VideoTaskRecord) string {
	if record != nil {
		if service.IsGeminiOmniVideoModel(record.Metadata.Model) || service.IsGeminiOmniVideoModel(record.UpstreamModel) {
			return service.PlatformGemini
		}
		if service.IsMuseVideoModel(record.Metadata.Model) || service.IsMuseVideoModel(record.UpstreamModel) {
			return service.PlatformOpenAI
		}
		return service.PlatformGrok
	}
	if group != nil && (group.Platform == service.PlatformOpenAI || group.Platform == service.PlatformGemini) {
		return group.Platform
	}
	return service.PlatformGrok
}

func grokMediaRequiredCapability(endpoint service.GrokMediaEndpoint) service.OpenAIEndpointCapability {
	if endpoint.IsSeedance() {
		return service.OpenAIEndpointCapabilitySeedance
	}
	if endpoint.IsGenerationRequest() {
		return service.OpenAIEndpointCapabilityGrokMediaGeneration
	}
	return ""
}

func grokMediaScheduleModel(account *service.Account, routingModel string, result *service.OpenAIForwardResult) string {
	if result != nil && strings.TrimSpace(result.UpstreamModel) != "" {
		return result.UpstreamModel
	}
	if account == nil {
		return strings.TrimSpace(routingModel)
	}
	return account.GetMappedModel(routingModel)
}

func isGrokVideoCreateEndpoint(endpoint service.GrokMediaEndpoint) bool {
	switch endpoint {
	case service.SeedanceEndpointCreate, service.GrokMediaEndpointVideosGenerations,
		service.GrokMediaEndpointVideosEdits,
		service.GrokMediaEndpointVideosExtensions:
		return true
	default:
		return false
	}
}

// shouldRecordGrokMediaUsage gates usage writes for immediate (image) generation.
// Async video create never bills here — status polling does on official
// status=done with video.url (docs.x.ai Video Generation).
// Status/content polls, empty model, and failed generations with zero billable
// image units never bill via this helper.
func shouldRecordGrokMediaUsage(endpoint service.GrokMediaEndpoint, requestModel string, result *service.OpenAIForwardResult) bool {
	if result == nil {
		return false
	}
	if isGrokVideoCreateEndpoint(endpoint) || endpoint.IsVideoLookupRequest() {
		return false
	}
	if !endpoint.IsGenerationRequest() || strings.TrimSpace(requestModel) == "" {
		return false
	}
	return result.ImageCount > 0
}

// prepareGrokVideoCompletionBilling claims one-shot billing for official done+video.url
// observations (status poll or content download). Duration/model prefer status body;
// resolution uses create-time request (status response does not document resolution).
func prepareGrokVideoCompletionBilling(
	ctx context.Context,
	h *OpenAIGatewayHandler,
	reqLog *zap.Logger,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	taskRequestID string,
	statusResult *service.OpenAIForwardResult,
) *service.OpenAIForwardResult {
	if h == nil || h.gatewayService == nil || apiKey == nil || statusResult == nil {
		return nil
	}
	// Forward already set VideoCount only when status=done && video.url (official).
	if statusResult.VideoCount <= 0 {
		return nil
	}
	taskRequestID = strings.TrimSpace(firstNonEmptyString(taskRequestID, statusResult.ResponseID))
	if taskRequestID == "" {
		return nil
	}
	// Load create-time snapshot before claim so we can fail-closed without burning the claim
	// when Redis lost pending and status cannot price the job.
	pending, loadErr := h.gatewayService.LoadGrokVideoPendingBilling(ctx, taskRequestID, subject.UserID, apiKey.ID)
	if loadErr != nil {
		reqLog.Warn("grok_media.video_pending_billing_load_failed", zap.String("request_id", taskRequestID), zap.Error(loadErr))
	}
	if pending == nil {
		// Status omits resolution; without pending we would silently default to 480p and underbill.
		// Allow billing only when official status carries duration (still may default resolution).
		if statusResult.VideoDurationSeconds <= 0 {
			reqLog.Error("grok_media.video_billing_skipped_missing_pending",
				zap.String("request_id", taskRequestID),
				zap.String("reason", "no create-time snapshot and status has no video.duration"),
			)
			return nil
		}
		reqLog.Error("grok_media.video_billing_without_pending",
			zap.String("request_id", taskRequestID),
			zap.Int("status_duration_seconds", statusResult.VideoDurationSeconds),
			zap.String("note", "resolution falls back to default 480p; investigate pending store failures"),
		)
	}
	claimed, err := h.gatewayService.ClaimGrokVideoBilling(ctx, taskRequestID, subject.UserID, apiKey.ID)
	if err != nil {
		reqLog.Warn("grok_media.video_billing_claim_failed", zap.String("request_id", taskRequestID), zap.Error(err))
		return nil
	}
	if !claimed {
		reqLog.Debug("grok_media.video_billing_already_claimed", zap.String("request_id", taskRequestID))
		return nil
	}
	// Re-merge with pending: resolution is request-only; model/duration fill gaps.
	merged := *statusResult
	if pending != nil {
		// These providers return only a task ID and their public model.
		// Use the submission's channel pricing and upstream model aliases.
		if service.IsGeminiOmniVideoModel(pending.Model) || service.IsMuseVideoModel(pending.Model) {
			merged.Model = pending.Model
			merged.BillingModel = firstNonEmptyString(pending.BillingModel, pending.Model)
			merged.UpstreamModel = firstNonEmptyString(pending.UpstreamModel, merged.UpstreamModel)
		}
		if strings.TrimSpace(merged.Model) == "" {
			merged.Model = firstNonEmptyString(pending.BillingModel, pending.Model, pending.OriginalModel)
		}
		if strings.TrimSpace(merged.BillingModel) == "" {
			merged.BillingModel = firstNonEmptyString(pending.BillingModel, pending.Model, merged.Model)
		}
		if strings.TrimSpace(merged.UpstreamModel) == "" {
			merged.UpstreamModel = pending.UpstreamModel
		}
		// Official status omits resolution — always prefer create request.
		if strings.TrimSpace(pending.VideoResolution) != "" {
			merged.VideoResolution = pending.VideoResolution
		}
		if merged.VideoDurationSeconds <= 0 {
			merged.VideoDurationSeconds = pending.VideoDurationSeconds
		}
		if strings.TrimSpace(merged.ResponseID) == "" {
			merged.ResponseID = taskRequestID
		}
	}
	if strings.TrimSpace(merged.Model) == "" {
		merged.Model = "grok-imagine-video"
	}
	if strings.TrimSpace(merged.BillingModel) == "" {
		merged.BillingModel = merged.Model
	}
	// Always force durable task id so usage_billing_dedup survives multi-poll +
	// context-local request ids (do not prefer empty-only fill).
	merged.RequestID = service.StableGrokVideoBillingRequestID(firstNonEmptyString(merged.ResponseID, taskRequestID))
	merged.ResponseID = firstNonEmptyString(merged.ResponseID, taskRequestID)
	merged.VideoCount = 1
	// Pure video: do not keep legacy ImageCount (avoids image-path heuristics).
	merged.ImageCount = 0
	// Official default resolution is 480p when the create request omitted it.
	merged.VideoResolution = service.NormalizeVideoBillingResolutionForModelOrDefault(merged.Model, merged.VideoResolution)
	// Official default duration is 8s when neither status nor create provided it.
	merged.VideoDurationSeconds = service.NormalizeVideoBillingDurationForModelOrDefault(merged.Model, merged.VideoDurationSeconds)
	// E2E latency for async video: create accept → this discovery of done+url.
	// Bill on discovery (status/content), not after further client polls; duration
	// must not be only the single discovery hop (~hundreds of ms).
	if pending != nil {
		if e2e := service.GrokVideoE2EDuration(pending.CreatedAt, time.Now()); e2e > 0 {
			merged.Duration = e2e
		}
	}
	return &merged
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func grokVideoLookupErrorEvidence(err error) error {
	if err == nil {
		return nil
	}
	var failoverErr *service.UpstreamFailoverError
	if !errors.As(err, &failoverErr) || failoverErr == nil {
		return err
	}
	evidence := strings.TrimSpace(string(failoverErr.ResponseBody))
	if evidence == "" {
		evidence = strings.TrimSpace(failoverErr.ClientMessage)
	}
	if evidence == "" {
		return err
	}
	evidence, _ = service.SanitizeOpsErrorBodyForQueue(evidence)
	return fmt.Errorf("upstream status %d: %s", failoverErr.StatusCode, evidence)
}

func recordDeliveredGrokVideoUsage(
	h *OpenAIGatewayHandler,
	apiKey *service.APIKey,
	subscription *service.UserSubscription,
	account *service.Account,
	record *service.VideoTaskRecord,
) error {
	if h == nil || h.gatewayService == nil || apiKey == nil || apiKey.User == nil || account == nil || record == nil {
		return errors.New("video usage billing dependencies are unavailable")
	}
	if strings.TrimSpace(record.ID) == "" || strings.TrimSpace(record.VideoURL) == "" || !record.BrowserPlayable {
		return errors.New("video is not durably delivered in a browser-playable format")
	}
	if record.AccountID > 0 && account.ID != record.AccountID {
		return errors.New("video billing account does not match the submission account")
	}

	billingCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if record.SubscriptionID > 0 && (subscription == nil || subscription.ID != record.SubscriptionID) {
		resolved, err := h.gatewayService.ResolveUsageSubscription(billingCtx, record.SubscriptionID)
		if err != nil {
			return err
		}
		subscription = resolved
	}

	model := strings.TrimSpace(record.Metadata.Model)
	if model == "" {
		return errors.New("video billing model is missing")
	}
	billingModel := strings.TrimSpace(record.BillingModel)
	if billingModel == "" {
		var err error
		billingModel, _, err = h.gatewayService.ResolveVideoStudioModels(billingCtx, apiKey, model)
		if err != nil {
			return err
		}
	}
	createdAt := time.Unix(record.CreatedAt, 0).UTC()
	result := &service.OpenAIForwardResult{
		RequestID:            record.ID,
		ResponseID:           record.ID,
		Model:                model,
		BillingModel:         billingModel,
		UpstreamModel:        strings.TrimSpace(record.UpstreamModel),
		VideoCount:           1,
		VideoResolution:      record.Metadata.Resolution,
		VideoDurationSeconds: record.Metadata.Duration,
	}
	if !createdAt.IsZero() {
		result.Duration = time.Since(createdAt)
	}
	upstreamEndpoint := "/v1/videos/generations"
	if service.IsMuseVideoModel(model) || service.IsGeminiOmniVideoModel(model) {
		upstreamEndpoint = "/v1/videos"
	}
	return h.gatewayService.RecordUsage(billingCtx, &service.OpenAIRecordUsageInput{
		Result:             result,
		APIKey:             apiKey,
		User:               apiKey.User,
		Account:            account,
		Subscription:       subscription,
		InboundEndpoint:    "/v1/videos/generations",
		UpstreamEndpoint:   upstreamEndpoint,
		RequestPayloadHash: record.RequestPayloadHash,
		APIKeyService:      h.apiKeyService,
		QuotaPlatform:      account.Platform,
		PricingAt:          createdAt,
		ChannelUsageFields: service.ChannelUsageFields{
			OriginalModel:      model,
			ChannelMappedModel: billingModel,
		},
	})
}
func recordGrokMediaUsage(
	c *gin.Context,
	h *OpenAIGatewayHandler,
	reqLog *zap.Logger,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	subscription *service.UserSubscription,
	account *service.Account,
	result *service.OpenAIForwardResult,
	requestModel string,
	body []byte,
	requestID string,
) {
	userAgent := c.GetHeader("User-Agent")
	clientIP := ip.GetClientIP(c)
	sessionID := service.ExtractClientSessionID(c)
	payloadForHash := body
	if len(payloadForHash) == 0 && strings.TrimSpace(requestID) != "" {
		payloadForHash = []byte(requestID)
	}
	inboundEndpoint := GetInboundEndpoint(c)
	upstreamEndpoint := GetUpstreamEndpoint(c, account.Platform)
	quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
	if result != nil && result.VideoCount > 0 && account != nil {
		quotaPlatform = account.Platform
	}
	// OriginalModel 记录客户端请求的模型：composite 分组下 body 已被改写为具体模型，
	// 公开别名需从 context 取回，与其他端点的用量归因口径一致（计费不受影响：
	// BillingModelSource 为空不会触发来源覆盖）。
	channelUsageFields := service.ChannelUsageFields{
		OriginalModel:      clientRequestedModel(c, requestModel),
		ChannelMappedModel: requestModel,
	}
	// Async video: force durable task request id and release claim if billing fails.
	videoTaskID := ""
	if result != nil && (result.VideoCount > 0 || strings.HasPrefix(result.ResponseID, "seedance:")) {
		videoTaskID = strings.TrimSpace(firstNonEmptyString(requestID, result.ResponseID))
		if stable := service.StableGrokVideoBillingRequestID(firstNonEmptyString(result.ResponseID, requestID)); stable != "" {
			result.RequestID = stable
		}
		// Prefer task id hash for payload fingerprint stability across status/content.
		if len(body) == 0 && videoTaskID != "" {
			payloadForHash = []byte(videoTaskID)
		}
	}
	requestPayloadHash := service.HashUsageRequestPayload(payloadForHash)
	// This path only submits generated images and claimed video completions.
	// Seedance bills completion tokens with VideoCount == 0, so the generic
	// media-count check would silently drop a claimed task on queue overflow.
	h.submitMandatoryUsageRecordTask(c.Request.Context(), func(ctx context.Context) {
		if err := h.gatewayService.RecordUsage(ctx, &service.OpenAIRecordUsageInput{
			Result:             result,
			APIKey:             apiKey,
			User:               apiKey.User,
			Account:            account,
			Subscription:       subscription,
			InboundEndpoint:    inboundEndpoint,
			UpstreamEndpoint:   upstreamEndpoint,
			UserAgent:          userAgent,
			IPAddress:          clientIP,
			RequestPayloadHash: requestPayloadHash,
			APIKeyService:      h.apiKeyService,
			QuotaPlatform:      quotaPlatform,
			SessionID:          sessionID,
			ChannelUsageFields: channelUsageFields,
		}); err != nil {
			if videoTaskID != "" {
				// A detached billing write can outlive the worker's deadline.
				// Give claim cleanup its own short, bounded retry window.
				releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
				defer cancel()
				if releaseErr := h.gatewayService.ReleaseGrokVideoBilling(releaseCtx, videoTaskID, subject.UserID, apiKey.ID); releaseErr != nil {
					reqLog.Warn("grok_media.video_billing_claim_release_failed",
						zap.String("request_id", videoTaskID),
						zap.Error(releaseErr),
					)
				}
			}
			logger.L().With(
				zap.String("component", "handler.openai_gateway.grok_media"),
				zap.Int64("user_id", subject.UserID),
				zap.Int64("api_key_id", apiKey.ID),
				zap.Any("group_id", apiKey.GroupID),
				zap.String("model", requestModel),
				zap.Int64("account_id", account.ID),
			).Error("grok_media.record_usage_failed", zap.Error(err))
			reqLog.Debug("grok_media.record_usage_failed", zap.Error(err))
		}
	})
}
