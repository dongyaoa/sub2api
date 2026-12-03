package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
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
)

// SeedanceQueueTask is both the client-visible task state and the durable outbox
// row. The provider payload is retained only until submission is acknowledged.
type SeedanceQueueTask struct {
	ID, Model, BillingModel, UpstreamModel, UpstreamID   string
	UserID, APIKeyID, GroupID, AccountID, SubscriptionID int64
	IdempotencyHash, PayloadHash                         string
	Payload                                              []byte
	ReservedCost                                         float64
	BasePrice, UnitPrice, RateMultiplier                 float64
	Seconds, Size                                        string
	State, BillingState, Error                           string
	CreatedAt                                            time.Time
	CompletedAt                                          *time.Time
	LeaseToken                                           string
	RetryCount                                           int
	SubmissionStarted                                    bool
	Provider, Resolution, ErrorCode, DurationSource      string
	PricingTier                                          string
	BillingMode                                          BillingMode
	OutputSeconds                                        float64
	Progress                                             int
	UpstreamCreatedAt                                    int64
}

type SeedanceQueueTaskStore interface {
	Create(context.Context, *SeedanceQueueTask) (*SeedanceQueueTask, error)
	FindReplay(context.Context, int64, int64, int64, string) (*SeedanceQueueTask, error)
	GetOwned(context.Context, int64, int64, int64, string) (*SeedanceQueueTask, error)
	ClaimDue(context.Context, string, time.Duration) (*SeedanceQueueTask, error)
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

func (s *SeedanceQueueTasks) Replay(ctx context.Context, key *APIKey, model string, payload []byte, idem string) (*SeedanceQueueTask, error) {
	return s.replay(ctx, key, model, payload, idem, "")
}

func (s *SeedanceQueueTasks) ReplayYY(ctx context.Context, key *APIKey, model string, payload []byte, idem string) (*SeedanceQueueTask, error) {
	provider := yyTaskProvider(key)
	if provider == "" {
		return nil, ErrVideoStudioModelNotAllowed
	}
	return s.replay(ctx, key, model, payload, idem, provider)
}

func yyTaskProvider(key *APIKey) string {
	if key == nil || key.Group == nil {
		return ""
	}
	switch key.Group.VideoProvider {
	case GroupVideoProviderYY2Official:
		return yyVideoProvider
	case GroupVideoProviderYY2Common:
		return yyCommonTaskProvider
	default:
		return ""
	}
}

func isYYTaskProvider(provider string) bool {
	return provider == yyVideoProvider || provider == yyCommonTaskProvider
}

func (s *SeedanceQueueTasks) replay(ctx context.Context, key *APIKey, model string, payload []byte, idem, provider string) (*SeedanceQueueTask, error) {
	idem = strings.TrimSpace(idem)
	if idem == "" {
		return nil, nil
	}
	groupID, valid := seedanceQueueGroup(key)
	if !valid {
		return nil, ErrSeedanceQueueTaskNotFound
	}
	task, err := s.store.FindReplay(ctx, key.UserID, key.ID, groupID, queueIdempotencyHash(provider, idem))
	if err != nil || task == nil {
		return nil, err
	}
	if task.PayloadHash != seedancePayloadHash(model, payload) {
		return nil, ErrSeedanceQueueIdempotencyConflict
	}
	return task, nil
}

func queueIdempotencyHash(provider, idem string) string {
	if isYYTaskProvider(provider) {
		idem = provider + "\x00" + idem
	}
	return seedanceHash([]byte(idem))
}

func (s *SeedanceQueueTasks) Submit(ctx context.Context, key *APIKey, account *Account, subscription *UserSubscription,
	model, billingModel, upstreamModel string, payload []byte, idem string) (*SeedanceQueueTask, error) {
	return s.submit(ctx, key, account, subscription, model, billingModel, upstreamModel, payload, idem, "tidegate")
}

func (s *SeedanceQueueTasks) SubmitYY(ctx context.Context, key *APIKey, account *Account, subscription *UserSubscription,
	model, billingModel, upstreamModel string, payload []byte, idem string) (*SeedanceQueueTask, error) {
	provider := yyTaskProvider(key)
	if provider == "" {
		return nil, ErrVideoStudioModelNotAllowed
	}
	return s.submit(ctx, key, account, subscription, model, billingModel, upstreamModel, payload, idem, provider)
}

func (s *SeedanceQueueTasks) submit(ctx context.Context, key *APIKey, account *Account, subscription *UserSubscription,
	model, billingModel, upstreamModel string, payload []byte, idem, provider string) (*SeedanceQueueTask, error) {
	groupID, valid := seedanceQueueGroup(key)
	if !valid || key.Group == nil || account == nil || account.ID <= 0 || model != upstreamModel || billingModel == "" {
		return nil, errors.New("invalid video account or model")
	}
	prefix, mode, resolution := SeedanceQueueTaskPrefix, BillingModePerRequest, VideoBillingResolution720P
	pricingTier := resolution
	seconds, size := SeedanceQueueVideoDimensions(payload)
	units := 1.0
	if isYYTaskProvider(provider) {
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
	} else if !IsSeedanceQueueModel(model) || yyTaskProvider(key) != "" {
		return nil, ErrVideoStudioModelNotAllowed
	}
	quote, err := s.gateway.VideoStudioPricing(ctx, key, model)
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
		Payload: payload, PayloadHash: seedancePayloadHash(model, payload),
		BasePrice: tier.BasePrice, UnitPrice: tier.UnitPrice, RateMultiplier: quote.RateMultiplier,
		Provider: provider, BillingMode: mode, Resolution: resolution, Seconds: seconds, Size: size,
		PricingTier: pricingTier,
	}
	if subscription != nil && key.Group.IsSubscriptionType() {
		task.SubscriptionID = subscription.ID
	}
	simpleMode := s.gateway.cfg != nil && s.gateway.cfg.RunMode == config.RunModeSimple
	if !simpleMode && !(subscription != nil && key.Group.IsSubscriptionType()) {
		task.ReservedCost = tier.UnitPrice * units
	}
	if idem = strings.TrimSpace(idem); idem != "" {
		task.IdempotencyHash = queueIdempotencyHash(provider, idem)
	}
	saved, err := s.store.Create(ctx, task)
	if err != nil {
		return nil, err
	}
	if saved.PayloadHash != task.PayloadHash {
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
	if !valid || !(strings.HasPrefix(id, SeedanceQueueTaskPrefix) || strings.HasPrefix(id, YYVideoTaskPrefix)) {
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
	if isYYTaskProvider(task.Provider) {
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
		task, err := s.store.ClaimDue(s.ctx, uuid.NewString(), 90*time.Second)
		if err == nil && task != nil {
			ctx, cancel := context.WithTimeout(s.ctx, 45*time.Second)
			delay, taskErr := s.advance(ctx, task)
			cancel()
			if taskErr != nil {
				task.RetryCount++
				delay = time.Second * time.Duration(1<<min(task.RetryCount, 8))
				slog.Warn("Seedance queue task will retry", "id", task.ID, "state", task.State, "retry_count", task.RetryCount)
			} else {
				task.RetryCount = 0
			}
			saveCtx, saveCancel := context.WithTimeout(context.Background(), 5*time.Second)
			saveErr := s.store.SaveClaim(saveCtx, task, delay)
			saveCancel()
			if saveErr != nil {
				slog.Warn("Seedance queue task checkpoint failed", "id", task.ID, "error", saveErr)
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

func (s *SeedanceQueueTasks) advance(ctx context.Context, task *SeedanceQueueTask) (time.Duration, error) {
	if isYYTaskProvider(task.Provider) && task.SubmissionStarted && task.UpstreamID == "" {
		// A previous worker may have submitted before crashing. The provider
		// documents no safe POST replay. Leave the original task for reconciliation.
		task.reviewUnknownYYSubmission()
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
		// Persist the attempt before dispatch. Only Tidegate supports retrying
		// after ambiguous acceptance with its original UUID.
		firstAttempt := !task.SubmissionStarted
		if firstAttempt {
			if err := s.store.MarkSubmitting(ctx, task); err != nil {
				return 0, err
			}
			task.SubmissionStarted = true
		}
		var id string
		if isYYTaskProvider(task.Provider) {
			id, err = s.gateway.CreateYYVideo(ctx, account, task.UpstreamModel, task.Payload, "")
			if err != nil {
				if IsDefinitiveYYCreateRejection(err) {
					task.fail(err.Error())
				} else {
					task.reviewUnknownYYSubmission()
				}
				return 0, nil
			}
		} else {
			id, err = s.gateway.CreateSeedanceQueue(ctx, account, task.UpstreamModel, task.Payload,
				strings.TrimPrefix(task.ID, SeedanceQueueTaskPrefix))
		}
		if err != nil {
			if firstAttempt && IsPermanentSeedanceQueueError(err) {
				task.fail(err.Error())
				return 0, nil
			}
			return 0, err
		}
		task.UpstreamID, task.Payload = id, nil
		return 3 * time.Second, nil
	}
	var status SeedanceQueueStatus
	if isYYTaskProvider(task.Provider) {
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
	if isYYTaskProvider(task.Provider) {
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
		if isYYTaskProvider(task.Provider) {
			task.Progress = 100
			if status.CompletedAt > 0 {
				now = time.Unix(status.CompletedAt, 0).UTC()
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
		return 5 * time.Second, nil
	default:
		return 0, errors.New("unexpected Seedance queue status")
	}
}

func (task *SeedanceQueueTask) reviewUnknownYYSubmission() {
	task.fail("Upstream submission could not be confirmed. Ask the operator to check the original task in the upstream task log before submitting again.")
	task.ErrorCode, task.BillingState = "submission_unknown", videoBillingNeedsReview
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
	return s.gateway.RecordUsage(ctx, &OpenAIRecordUsageInput{
		acceptedVideoPrice: &seedanceQueueAcceptedPrice{Mode: mode, Base: task.BasePrice * units, Unit: task.UnitPrice * units, Multiplier: task.RateMultiplier},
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
