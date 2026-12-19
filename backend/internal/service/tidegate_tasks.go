package service

import (
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

const SeedanceQueueTaskPrefix = "video_sd25_"
const ProviderVideoTaskPrefix = "video_job_"
const YYVideoTaskPrefix = "video_yy_"
const yyVideoProvider = "yy2img"
const yyCommonTaskProvider = "yy2img_common"
const videoBillingNeedsReview = "needs_review"

type seedanceQueueAcceptedPrice struct {
	Base, Unit, Multiplier float64
	Mode                   BillingMode
}

var (
	ErrSeedanceQueueTaskNotFound        = errors.New("video task not found")
	ErrSeedanceQueueIdempotencyConflict = errors.New("idempotency key already used for another video request")
	ErrSeedanceQueueContentPending      = errors.New("video content is unavailable")
	ErrVideoTaskLeaseLost               = errors.New("video task lease no longer owned")
)

// SeedanceQueueTask is both the client-visible task state and the durable outbox
// row. The provider payload is retained only until submission is acknowledged.
type SeedanceQueueTask struct {
	ID, Model, BillingModel, UpstreamModel, UpstreamID       string
	UserID, APIKeyID, GroupID, AccountID, SubscriptionID     int64
	IdempotencyHash, PayloadHash                             string
	Payload                                                  []byte
	ReservedCost                                             float64
	BasePrice, UnitPrice, RateMultiplier                     float64
	Seconds, Size                                            string
	State, BillingState, Error                               string
	CreatedAt                                                time.Time
	CompletedAt                                              *time.Time
	LeaseToken                                               string
	RetryCount                                               int
	SubmissionStarted                                        bool
	SubmissionStartedAt                                      *time.Time `json:"-"`
	SubmissionDiagnostic                                     string     `json:"-"`
	SubmissionHTTPStatus                                     int        `json:"-"`
	SubmissionErrorCode                                      string     `json:"-"`
	SubmissionTraceID                                        string     `json:"-"`
	LeaseUntil                                               *time.Time `json:"-"`
	Provider, Resolution, ErrorCode, DurationSource          string
	PricingTier                                              string
	BillingMode                                              BillingMode
	OutputSeconds                                            float64
	HasBillableReference                                     bool
	ReferenceSeconds, ReferenceBasePrice, ReferenceUnitPrice float64
	Progress                                                 int
	UpstreamCreatedAt                                        int64
}

type SeedanceQueueTaskStore interface {
	VideoSubmissionDiagnosticsReader
	Create(context.Context, *SeedanceQueueTask) (*SeedanceQueueTask, error)
	FindReplay(context.Context, int64, int64, int64, []string) (*SeedanceQueueTask, error)
	GetOwned(context.Context, int64, int64, int64, string) (*SeedanceQueueTask, error)
	ClaimDue(context.Context, string, time.Duration, time.Duration) (*SeedanceQueueTask, error)
	MarkSubmitting(context.Context, *SeedanceQueueTask) error
	SaveClaim(context.Context, *SeedanceQueueTask, time.Duration) error
}

type SeedanceQueueTasks struct {
	store   SeedanceQueueTaskStore
	gateway *OpenAIGatewayService
	keys    *APIKeyService
	groups  GroupRepository
	ctx     context.Context
	cancel  context.CancelFunc
	start   sync.Once
	wg      sync.WaitGroup
	wake    chan struct{}
}

func NewSeedanceQueueTasks(store SeedanceQueueTaskStore, gateway *OpenAIGatewayService, keys *APIKeyService, groups GroupRepository) *SeedanceQueueTasks {
	ctx, cancel := context.WithCancel(context.Background())
	return &SeedanceQueueTasks{store: store, gateway: gateway, keys: keys, groups: groups,
		ctx: ctx, cancel: cancel, wake: make(chan struct{}, 4)}
}

func seedanceHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func seedancePayloadHash(model string, payload []byte) string {
	// The parser supplies a canonical queue payload (including normalized defaults).
	digest := sha256.New()
	digest.Write([]byte(model))
	digest.Write([]byte{0})
	digest.Write(payload)
	return hex.EncodeToString(digest.Sum(nil))
}

func seedanceQueueGroup(key *APIKey) (int64, bool) {
	if key == nil || key.UserID <= 0 || key.ID <= 0 || key.GroupID == nil || *key.GroupID <= 0 {
		return 0, false
	}
	return *key.GroupID, true
}

func isVideoAPIProvider(provider string) bool {
	return provider == yyVideoProvider || provider == yyCommonTaskProvider || isCurrentVideoProvider(provider)
}

func (s *SeedanceQueueTasks) replayTask(ctx context.Context, key *APIKey, idem string) (*SeedanceQueueTask, error) {
	idem = strings.TrimSpace(idem)
	if idem == "" {
		return nil, nil
	}
	groupID, valid := seedanceQueueGroup(key)
	if !valid {
		return nil, ErrSeedanceQueueTaskNotFound
	}
	// New submissions use an origin-independent digest. Read both historical
	// YY variants too; the stored provider still decides how a retry is parsed.
	return s.store.FindReplay(ctx, key.UserID, key.ID, groupID, []string{
		queueIdempotencyHash("", idem), queueIdempotencyHash(yyVideoProvider, idem), queueIdempotencyHash(yyCommonTaskProvider, idem),
	})
}

func (s *SeedanceQueueTasks) ReplayEndpoint(ctx context.Context, key *APIKey, idem string) (OpenAIEndpointCapability, error) {
	task, err := s.replayTask(ctx, key, idem)
	if err != nil || task == nil {
		return "", err
	}
	switch task.Provider {
	case haojiVideoProvider:
		return OpenAIEndpointCapabilityHaojiVideo, nil
	case acrossVideoProvider:
		return OpenAIEndpointCapabilityAcrossVideo, nil
	case yyVideoProvider:
		return OpenAIEndpointCapabilityYY2OfficialVideo, nil
	case yyCommonTaskProvider:
		return OpenAIEndpointCapabilityYY2CommonVideo, nil
	case "tidegate":
		return OpenAIEndpointCapabilitySeedanceQueue, nil
	default:
		return "", ErrSeedanceQueueIdempotencyConflict
	}
}

func (s *SeedanceQueueTasks) Replay(ctx context.Context, key *APIKey, model string, payload []byte, idem string) (*SeedanceQueueTask, error) {
	task, err := s.replayTask(ctx, key, idem)
	if err != nil || task == nil {
		return nil, err
	}
	if !videoRequestHashes(model, payload).matches(task.PayloadHash) {
		return nil, ErrSeedanceQueueIdempotencyConflict
	}
	return task, nil
}

func queueIdempotencyHash(provider, idem string) string {
	if isVideoAPIProvider(provider) {
		idem = provider + "\x00" + idem
	}
	return seedanceHash([]byte(idem))
}

func (s *SeedanceQueueTasks) Submit(ctx context.Context, key *APIKey, account *Account, subscription *UserSubscription,
	model, billingModel, upstreamModel string, payload []byte, idem string) (*SeedanceQueueTask, error) {
	provider := "tidegate"
	if endpoint, ok := ctx.Value(videoEndpointContextKey{}).(OpenAIEndpointCapability); ok && endpoint != OpenAIEndpointCapabilitySeedanceQueue {
		provider = videoTaskProvider(endpoint)
		if provider == "" || videoAccountEndpoint(account, model) != endpoint {
			return nil, ErrVideoStudioModelNotAllowed
		}
	}
	return s.submit(ctx, key, account, subscription, model, billingModel, upstreamModel, payload, idem, provider)
}

func (s *SeedanceQueueTasks) submit(ctx context.Context, key *APIKey, account *Account, subscription *UserSubscription,
	model, billingModel, upstreamModel string, payload []byte, idem, provider string) (*SeedanceQueueTask, error) {
	groupID, valid := seedanceQueueGroup(key)
	if !valid || key.Group == nil || account == nil || account.ID <= 0 || model != upstreamModel || billingModel == "" {
		return nil, errors.New("invalid video account or model")
	}
	hashes := videoRequestHashes(model, payload)
	if provider == acrossVideoProvider && VideoPreviewID(payload) != "" {
		var err error
		payload, err = upstreamPreviewPayload(ctx, account.ID, payload)
		if err != nil {
			return nil, err
		}
	}
	prefix, mode, resolution := SeedanceQueueTaskPrefix, BillingModePerRequest, VideoBillingResolution720P
	pricingTier := resolution
	seconds, size := SeedanceQueueVideoDimensions(payload)
	units := 1.0
	endpoint := OpenAIEndpointCapabilitySeedanceQueue
	if isCurrentVideoProvider(provider) {
		prefix = ProviderVideoTaskPrefix
		endpoint = ProviderVideoEndpoint(model)
		if videoTaskProvider(endpoint) != provider || gjson.GetBytes(payload, "model").String() != upstreamModel {
			return nil, ErrVideoStudioModelNotAllowed
		}
		spec := haojiVideoSpecs[model]
		if provider == haojiVideoProvider {
			seconds, size, resolution = haojiVideoDimensions(payload)
		} else {
			seconds, size, resolution = acrossVideoDimensions(payload)
			spec = acrossVideoSpecs[model]
		}
		n, err := strconv.Atoi(seconds)
		if err != nil || n < spec.minDuration || n > spec.maxDuration {
			return nil, errors.New("invalid video duration")
		}
		mode, _ = videoTaskTariff(endpoint, model)
		pricingTier = resolution
		if mode == BillingModeVideo {
			units = float64(n)
		}
	} else if isVideoAPIProvider(provider) {
		endpoint = yyVideoModelEndpoint(model)
		prefix = YYVideoTaskPrefix
		seconds, size = YYVideoDimensions(payload)
		resolution = strings.ToLower(gjson.GetBytes(payload, "resolution").String())
		if provider == yyCommonTaskProvider {
			pricingTier = YYCommonVideoPricingTier(model, payload)
			if pricingTier == "" {
				return nil, errors.New("invalid common video model or duration")
			}
		} else {
			if !IsYYVideoModel(model) {
				return nil, ErrVideoStudioModelNotAllowed
			}
			mode, pricingTier = BillingModeVideo, resolution
			units = gjson.GetBytes(payload, "duration_seconds").Float()
			spec := yyVideoSpecs[model]
			if units < float64(spec.minDuration) || units > float64(spec.maxDuration) || units != math.Trunc(units) {
				return nil, errors.New("invalid video duration")
			}
		}
	} else if !IsSeedanceQueueModel(model) {
		return nil, ErrVideoStudioModelNotAllowed
	}
	quote, err := s.gateway.VideoStudioPricing(WithVideoEndpoint(ctx, endpoint), key, model)
	if err != nil {
		return nil, err
	}
	tier := quote.Tiers[pricingTier]
	if quote.BillingModel != billingModel || quote.BillingMode != mode || !tier.Configured {
		return nil, ErrVideoPricingNotConfigured
	}
	task := &SeedanceQueueTask{
		ID: prefix + uuid.NewString(), UserID: key.UserID, APIKeyID: key.ID,
		AccountID: account.ID, GroupID: groupID, Model: model, BillingModel: billingModel, UpstreamModel: upstreamModel,
		Payload: payload, PayloadHash: hashes.current,
		BasePrice: tier.BasePrice, UnitPrice: tier.UnitPrice, RateMultiplier: quote.RateMultiplier,
		Provider: provider, BillingMode: mode, Resolution: resolution, Seconds: seconds, Size: size,
		PricingTier: pricingTier,
	}
	referenceUnits := 0.0
	if (provider == haojiVideoProvider || (provider == acrossVideoProvider && model == "happywanJM")) && gjson.GetBytes(payload, "reference_videos.#").Int() > 0 {
		ref := tier
		if model == "happywan" {
			ref = quote.Tiers[referencePricePrefix+resolution]
			if !ref.Configured {
				return nil, ErrVideoPricingNotConfigured
			}
		}
		referenceUnits = maxReferenceSeconds(model)
		if provider == acrossVideoProvider {
			// Across does not guarantee reference usage on GET. Measure the
			// submitted files before accepting a job and reserve the exact sum.
			referenceUnits = s.gateway.measureAcrossReferences(ctx, account, payload)
			if referenceUnits <= 0 {
				return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadRequest, Message: "Cannot verify reference video duration"}
			}
			task.ReferenceSeconds = referenceUnits
		}
		task.HasBillableReference = true
		task.ReferenceBasePrice, task.ReferenceUnitPrice = ref.BasePrice, ref.UnitPrice
	}
	if subscription != nil && key.Group.IsSubscriptionType() {
		task.SubscriptionID = subscription.ID
	}
	simpleMode := s.gateway.cfg != nil && s.gateway.cfg.RunMode == config.RunModeSimple
	if !simpleMode && !(subscription != nil && key.Group.IsSubscriptionType()) {
		task.ReservedCost = tier.UnitPrice*units + task.ReferenceUnitPrice*referenceUnits
	}
	if idem = strings.TrimSpace(idem); idem != "" {
		task.IdempotencyHash = queueIdempotencyHash("", idem)
	}
	saved, err := s.store.Create(ctx, task)
	if err != nil {
		return nil, err
	}
	if !hashes.matches(saved.PayloadHash) {
		return nil, ErrSeedanceQueueIdempotencyConflict
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return saved, nil
}

func (s *SeedanceQueueTasks) Lookup(ctx context.Context, key *APIKey, id string) (*SeedanceQueueTask, error) {
	groupID, valid := seedanceQueueGroup(key)
	if !valid || !IsQueueVideoID(id) {
		return nil, ErrSeedanceQueueTaskNotFound
	}
	return s.store.GetOwned(ctx, key.UserID, key.ID, groupID, id)
}

func (s *SeedanceQueueTasks) OpenContent(ctx context.Context, key *APIKey, id string) (*http.Response, error) {
	task, err := s.Lookup(ctx, key, id)
	if err != nil {
		return nil, err
	}
	if task.State != "completed" || task.UpstreamID == "" {
		return nil, ErrSeedanceQueueContentPending
	}
	account, err := s.gateway.accountRepo.GetByID(ctx, task.AccountID)
	if err != nil {
		return nil, err
	}
	if isCurrentVideoProvider(task.Provider) {
		return s.gateway.openProviderVideoContent(ctx, account, task)
	}
	if isVideoAPIProvider(task.Provider) {
		return s.gateway.OpenYYVideoContent(ctx, account, task.UpstreamModel, task.UpstreamID)
	}
	return s.gateway.OpenSeedanceQueueContent(ctx, account, task.UpstreamModel, task.UpstreamID)
}

// Four independent workers lease due rows with SKIP LOCKED. A timed-out worker
// cannot overwrite a newer lease; both creation and settlement use stable IDs.
func (s *SeedanceQueueTasks) Start() {
	s.start.Do(func() {
		for range 4 {
			s.wg.Add(1)
			go s.work()
		}
	})
}

func (s *SeedanceQueueTasks) Stop() {
	s.cancel()
	s.wg.Wait()
}

func (s *SeedanceQueueTasks) work() {
	defer s.wg.Done()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for s.ctx.Err() == nil {
		createTimeout := s.videoCreateTimeout()
		task, err := s.store.ClaimDue(s.ctx, uuid.NewString(), 90*time.Second, createTimeout+45*time.Second)
		if err == nil && task != nil {
			timeout := 45 * time.Second
			if task.isFirstVideoSubmit() {
				timeout = createTimeout
			}
			needsSubmit := task.UpstreamID == ""
			ctx, cancel := context.WithTimeout(s.ctx, timeout)
			delay, taskErr := s.advance(ctx, task)
			cancel()
			if taskErr != nil {
				task.RetryCount++
				delay = time.Second * time.Duration(1<<min(task.RetryCount, 8))
				slog.Warn("Seedance queue task will retry", "id", task.ID, "state", task.State, "retry_count", task.RetryCount)
			} else {
				task.RetryCount = 0
			}
			confirmedID := needsSubmit && isVideoAPIProvider(task.Provider) && task.UpstreamID != ""
			saveErr := s.checkpoint(task, delay, confirmedID)
			if saveErr != nil {
				reason := "database_error"
				if errors.Is(saveErr, ErrVideoTaskLeaseLost) {
					reason = "lease_lost"
				} else if errors.Is(saveErr, context.DeadlineExceeded) {
					reason = "checkpoint_timeout"
				}
				ev := slog.With("id", task.ID, "account_id", task.AccountID, "provider", task.Provider,
					"phase", "checkpoint", "reason", reason, "upstream_id_observed", confirmedID)
				if confirmedID {
					ev = ev.With("upstream_id_sha256", seedanceHash([]byte(task.UpstreamID)))
				}
				ev.Warn("video task checkpoint failed")
			}
			continue
		}
		if err != nil && s.ctx.Err() == nil {
			slog.Warn("Seedance queue claim failed", "error", err)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		case <-ticker.C:
		}
	}
}

func (s *SeedanceQueueTasks) videoCreateTimeout() time.Duration {
	// A queue create with no documented idempotency must allow enough time
	// to obtain its ID. Status and reconciliation have their own shorter steps.
	if s.gateway != nil && s.gateway.cfg != nil && s.gateway.cfg.Gateway.ResponseHeaderTimeout > 0 {
		return time.Duration(min(s.gateway.cfg.Gateway.ResponseHeaderTimeout, 1800)) * time.Second
	}
	return 5 * time.Minute
}

func (task *SeedanceQueueTask) isFirstVideoSubmit() bool {
	return isVideoAPIProvider(task.Provider) && !task.SubmissionStarted && task.UpstreamID == ""
}

func (s *SeedanceQueueTasks) checkpoint(task *SeedanceQueueTask, delay time.Duration, confirmedID bool) error {
	// Do not cancel a confirmed-ID write at server shutdown. Each retry is the
	// same fenced DB write, never another upstream request.
	deadline := time.Now().Add(5 * time.Second)
	if confirmedID {
		deadline = time.Now().Add(15 * time.Second)
	}
	if task.LeaseUntil != nil && task.LeaseUntil.Before(deadline) {
		deadline = *task.LeaseUntil
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	for attempt := 0; ; attempt++ {
		tryCtx, tryCancel := context.WithTimeout(ctx, 5*time.Second)
		err := s.store.SaveClaim(tryCtx, task, delay)
		tryCancel()
		if err == nil || !confirmedID || attempt >= 2 || !retryableVideoCheckpoint(err) || ctx.Err() != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond * time.Duration(1<<attempt)):
		}
	}
}

func retryableVideoCheckpoint(err error) bool {
	if errors.Is(err, driver.ErrBadConn) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var network net.Error
	if errors.As(err, &network) {
		return true
	}
	var pg interface{ SQLState() string }
	if errors.As(err, &pg) {
		code := pg.SQLState()
		return strings.HasPrefix(code, "08") || strings.HasPrefix(code, "40") || code == "55P03" || code == "57014" || strings.HasPrefix(code, "57P0")
	}
	return false
}

func (s *SeedanceQueueTasks) advance(ctx context.Context, task *SeedanceQueueTask) (time.Duration, error) {
	if isVideoAPIProvider(task.Provider) && task.SubmissionStarted && task.UpstreamID == "" {
		// A previous worker may have submitted before crashing. Keep the
		// original task for reconciliation instead of replaying a paid POST.
		task.logSubmissionDiagnostic("recovery", "uncheckpointed_submission", 0)
		task.reviewUnknownSubmission()
		return 0, nil
	}
	account, err := s.gateway.accountRepo.GetByID(ctx, task.AccountID)
	if errors.Is(err, ErrAccountNotFound) {
		if !task.SubmissionStarted && task.UpstreamID == "" {
			task.fail("The upstream video account is no longer available")
			return 0, nil
		}
		// The upstream result was already verified. The billing repository
		// can still charge the owner when the credential has since been deleted.
		if task.State == "completed" {
			account, err = &Account{ID: task.AccountID, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, nil
		}
	}
	if err != nil {
		return 0, err
	}
	if task.State == "completed" {
		if task.Provider == yyVideoProvider && task.OutputSeconds <= 0 {
			measured, err := s.gateway.measureYYVideoDuration(ctx, account, task.UpstreamModel, task.UpstreamID)
			if err != nil {
				if task.RetryCount < 2 {
					return 0, err
				}
				task.ErrorCode, task.BillingState = "duration_unverified", videoBillingNeedsReview
				return 0, nil
			}
			task.acceptYYDuration(measured, "container")
			// Persist the evidence before attempting the money operation.
			return 0, nil
		}
		if err := s.settle(ctx, task, account); err != nil {
			return 0, err
		}
		task.BillingState = VideoTaskBillingCharged
		return 0, nil
	}
	if s.gateway.concurrencyService != nil {
		slot, err := s.gateway.concurrencyService.AcquireAccountSlotForAccount(ctx, account)
		if err != nil {
			return 0, err
		}
		if !slot.Acquired {
			return 3 * time.Second, nil
		}
		defer slot.ReleaseFunc()
	}
	if task.UpstreamID == "" {
		// Persist the attempt before dispatch. Only the legacy queue path
		// below replays an ambiguous POST with its original UUID.
		firstAttempt := !task.SubmissionStarted
		if firstAttempt {
			if err := s.store.MarkSubmitting(ctx, task); err != nil {
				return 0, err
			}
			task.SubmissionStarted = true
		}
		var id string
		if isVideoAPIProvider(task.Provider) {
			if isCurrentVideoProvider(task.Provider) {
				id, err = s.gateway.createProviderVideo(ctx, account, task)
			} else {
				id, err = s.gateway.CreateYYVideo(ctx, account, task.UpstreamModel, task.Payload, "")
			}
			if err != nil {
				reason, status := videoCreateDiagnostic(err)
				task.logSubmissionDiagnostic("create", reason, status)
				if IsPermanentSeedanceQueueError(err) {
					task.failVideoSubmission(err)
				} else {
					task.reviewUnknownSubmission()
				}
				return 0, nil
			}
		} else {
			id, err = s.gateway.CreateSeedanceQueue(ctx, account, task.UpstreamModel, task.Payload,
				strings.TrimPrefix(task.ID, SeedanceQueueTaskPrefix))
		}
		if err != nil {
			if firstAttempt && IsPermanentSeedanceQueueError(err) {
				task.failVideoSubmission(err)
				return 0, nil
			}
			return 0, err
		}
		task.UpstreamID, task.Payload = id, nil
		return 3 * time.Second, nil
	}
	var status SeedanceQueueStatus
	if isCurrentVideoProvider(task.Provider) {
		status, err = s.gateway.providerVideoStatus(ctx, account, task)
	} else if isVideoAPIProvider(task.Provider) {
		status, err = s.gateway.GetYYVideoStatus(ctx, account, task.UpstreamModel, task.UpstreamID)
	} else {
		status, err = s.gateway.GetSeedanceQueueStatus(ctx, account, task.UpstreamModel, task.UpstreamID)
	}
	if err != nil {
		var upstreamErr *SeedanceQueueHTTPError
		if errors.As(err, &upstreamErr) && (upstreamErr.upstreamStatus == http.StatusGone ||
			(upstreamErr.upstreamStatus == http.StatusNotFound && time.Since(task.CreatedAt) > 2*time.Minute && task.RetryCount >= 3)) {
			// Give a newly accepted ID time to become visible to the status service.
			task.fail("The upstream video task is no longer available")
			return 0, nil
		}
		return 0, err
	}
	if isVideoAPIProvider(task.Provider) {
		task.Progress = status.Progress
		if status.CreatedAt > 0 {
			task.UpstreamCreatedAt = status.CreatedAt
		}
	}
	switch status.State {
	case "failed":
		task.fail(status.Error)
		task.ErrorCode = status.ErrorCode
		return 0, nil
	case "completed":
		now := time.Now().UTC()
		if isVideoAPIProvider(task.Provider) {
			task.Progress = 100
			if status.CompletedAt > 0 {
				now = time.Unix(status.CompletedAt, 0).UTC()
			}
			if isCurrentVideoProvider(task.Provider) {
				if !task.acceptProviderUsage(status) {
					if task.RetryCount < 4 {
						return 0, errors.New("video usage is not final")
					}
					task.ErrorCode, task.BillingState = "duration_unverified", videoBillingNeedsReview
				}
			}
			if task.Provider == yyVideoProvider && status.OutputSeconds != 0 {
				task.acceptYYDuration(status.OutputSeconds, "upstream")
			}
		}
		task.CompletedAt = &now
		task.State = status.State
		return 0, nil
	case "queued", "in_progress":
		task.State = status.State
		if isCurrentVideoProvider(task.Provider) {
			return 10 * time.Second, nil
		}
		return 5 * time.Second, nil
	default:
		return 0, errors.New("unexpected Seedance queue status")
	}
}

func (task *SeedanceQueueTask) logSubmissionDiagnostic(phase, reason string, status int) {
	task.SubmissionDiagnostic, task.SubmissionHTTPStatus = reason, status
	slog.Warn("video submission diagnosis", "id", task.ID, "provider", task.Provider, "account_id", task.AccountID,
		"phase", phase, "reason", reason, "http_status", status)
}

func (task *SeedanceQueueTask) reviewUnknownSubmission() {
	task.fail("Upstream submission could not be confirmed. Ask the operator to check the original task in the upstream task log before submitting again.")
	task.ErrorCode, task.BillingState = "submission_unknown", videoBillingNeedsReview
}

func (task *SeedanceQueueTask) failVideoSubmission(err error) {
	task.fail(err.Error())
	var httpErr *SeedanceQueueHTTPError
	if !errors.As(err, &httpErr) || !isDefinitiveVideoHTTPRejection(httpErr.upstreamStatus) {
		return
	}
	task.ErrorCode = VideoSubmissionRejectedCode
	task.Error = rejectedVideoSubmissionError().Message
	task.SubmissionDiagnostic = "upstream_http_error"
	task.SubmissionHTTPStatus = httpErr.upstreamStatus
	task.SubmissionErrorCode = httpErr.submissionErrorCode
	task.SubmissionTraceID = httpErr.submissionTraceID
}

func (task *SeedanceQueueTask) acceptYYDuration(seconds float64, source string) {
	maximum := float64(yyVideoSpecs[task.Model].maxDuration)
	// Allow sub-second encoder padding, but never charge an out-of-contract
	// duration automatically. Operator review retains the playable result.
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 || seconds >= maximum+1 {
		task.ErrorCode, task.BillingState = "duration_unverified", videoBillingNeedsReview
		return
	}
	task.OutputSeconds, task.DurationSource = seconds, source
}

func (task *SeedanceQueueTask) fail(message string) {
	now := time.Now().UTC()
	task.State, task.BillingState, task.Error = "failed", VideoTaskBillingNotCharged, message
	task.CompletedAt, task.Payload = &now, nil
}

func (s *SeedanceQueueTasks) settle(ctx context.Context, task *SeedanceQueueTask, account *Account) error {
	key, err := s.keys.GetByID(ctx, task.APIKeyID)
	if err != nil {
		if !errors.Is(err, ErrAPIKeyNotFound) {
			return err
		}
		// The owner can rotate/delete a key while generation is running. Keep
		// the accepted job's original owner and accounting identity.
		user, userErr := s.gateway.userRepo.GetByID(ctx, task.UserID)
		if userErr != nil {
			return userErr
		}
		key = &APIKey{ID: task.APIKeyID, UserID: task.UserID, User: user}
	}
	if key.UserID != task.UserID || key.User == nil {
		return fmt.Errorf("invalid accounting owner for task %s", task.ID)
	}
	if key.Group == nil || key.Group.ID != task.GroupID {
		group, err := s.groups.GetByID(ctx, task.GroupID)
		if errors.Is(err, ErrGroupNotFound) && task.SubscriptionID == 0 {
			group, err = &Group{ID: task.GroupID, Platform: PlatformOpenAI}, nil
		}
		if err != nil {
			return err
		}
		groupID := task.GroupID
		keyCopy := *key
		keyCopy.GroupID, keyCopy.Group = &groupID, group
		key = &keyCopy
	}
	var subscription *UserSubscription
	if task.SubscriptionID > 0 {
		// Preserve the original payer even when the group is reconfigured.
		if !key.Group.IsSubscriptionType() {
			groupCopy, keyCopy := *key.Group, *key
			groupCopy.SubscriptionType = SubscriptionTypeSubscription
			keyCopy.Group = &groupCopy
			key = &keyCopy
		}
		subscription, err = s.gateway.userSubRepo.GetByID(ctx, task.SubscriptionID)
		if err != nil {
			return err
		}
	}
	duration := time.Since(task.CreatedAt)
	if task.CompletedAt != nil {
		duration = task.CompletedAt.Sub(task.CreatedAt)
	}
	seconds, _ := strconv.Atoi(task.Seconds)
	mode, units, resolution, endpoint := BillingModePerRequest, 1.0, VideoBillingResolution720P, "/queue/submit/"+task.UpstreamModel
	if task.Provider == yyCommonTaskProvider {
		if task.BillingMode != BillingModePerRequest || task.PricingTier == "" {
			return errors.New("missing accepted common video tariff")
		}
		resolution, endpoint = task.Resolution, "/v1/videos"
	}
	if task.Provider == yyVideoProvider {
		if task.BillingMode != BillingModeVideo || task.OutputSeconds <= 0 {
			return errors.New("unverified per-second billing evidence")
		}
		mode, units, resolution, endpoint = task.BillingMode, task.OutputSeconds, task.Resolution, "/v1/videos"
		seconds = int(math.Round(units))
	}
	if isCurrentVideoProvider(task.Provider) {
		if !task.validProviderUsage() {
			return errors.New("missing verified video usage")
		}
		mode, resolution, endpoint = task.BillingMode, task.Resolution, "/v1/videos"
		if mode == BillingModeVideo {
			units = task.OutputSeconds
		}
		seconds = int(math.Round(task.OutputSeconds))
	}
	return s.gateway.RecordUsage(ctx, &OpenAIRecordUsageInput{
		acceptedVideoPrice: task.acceptedPrice(mode, units),
		Result: &OpenAIForwardResult{
			RequestID: StableGrokVideoBillingRequestID(task.ID), ResponseID: task.ID,
			Model: task.Model, BillingModel: task.BillingModel, UpstreamModel: task.UpstreamModel,
			VideoCount: 1, VideoResolution: resolution, VideoDurationSeconds: seconds, Duration: duration,
		},
		User: key.User, APIKey: key, Account: account, Subscription: subscription,
		InboundEndpoint: "/v1/videos", UpstreamEndpoint: endpoint,
		RequestPayloadHash: task.PayloadHash, APIKeyService: s.keys, QuotaPlatform: account.Platform,
		PricingAt: task.CreatedAt, ChannelUsageFields: ChannelUsageFields{OriginalModel: task.Model, ChannelMappedModel: task.BillingModel},
	})
}
