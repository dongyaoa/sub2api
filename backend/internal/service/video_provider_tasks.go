package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func IsQueueVideoID(id string) bool {
	return strings.HasPrefix(id, SeedanceQueueTaskPrefix) || strings.HasPrefix(id, YYVideoTaskPrefix) || strings.HasPrefix(id, ProviderVideoTaskPrefix)
}

func isCurrentVideoProvider(provider string) bool {
	return provider == haojiVideoProvider || provider == acrossVideoProvider
}

func (task *SeedanceQueueTask) matchesVideoAccount(account *Account) bool {
	return account != nil && account.ID == task.AccountID && task.Model == task.UpstreamModel &&
		videoTaskProvider(ProviderVideoEndpoint(task.Model)) == task.Provider &&
		account.SupportsOpenAIEndpointCapability(ProviderVideoEndpoint(task.Model))
}

func (s *OpenAIGatewayService) createProviderVideo(ctx context.Context, account *Account, task *SeedanceQueueTask) (string, error) {
	if !task.matchesVideoAccount(account) || gjson.GetBytes(task.Payload, "model").String() != task.Model {
		return "", &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Video account configuration changed", permanent: true, diagnosticReason: "configuration_invalid"}
	}
	payload := task.Payload
	if task.Provider == haojiVideoProvider {
		// Client business IDs are local to an API key. Different tenants share
		// an upstream credential, so give the upstream our unique job ID.
		var err error
		payload, err = sjson.SetBytes(payload, "metadata.client_request_id", task.ID)
		if err != nil {
			return "", &SeedanceQueueHTTPError{StatusCode: http.StatusBadRequest, Message: "Invalid video metadata", permanent: true}
		}
	}
	return s.postVideoTask(ctx, account, task.Model, payload)
}

func (s *OpenAIGatewayService) providerVideoStatus(ctx context.Context, account *Account, task *SeedanceQueueTask) (SeedanceQueueStatus, error) {
	if !task.matchesVideoAccount(account) || task.UpstreamID == "" {
		return SeedanceQueueStatus{}, errors.New("video task account mismatch")
	}
	return s.readVideoTask(ctx, account, task.Model, task.UpstreamID, task.Provider)
}

func videoSeconds(data gjson.Result, paths ...string) float64 {
	for _, path := range paths {
		value := data.Get(path)
		if value.Type == gjson.Number || value.Type == gjson.String {
			if n, err := strconv.ParseFloat(value.String(), 64); err == nil && n > 0 && !math.IsInf(n, 0) {
				return n
			}
		}
	}
	return 0
}

func normalizeProviderStatus(st *SeedanceQueueStatus, payload []byte, provider string) {
	obj := gjson.ParseBytes(payload)
	switch strings.ToLower(strings.TrimSpace(st.State)) {
	case "queued", "pending", "submitted":
		st.State = "queued"
	case "running", "processing", "in_progress":
		st.State = "in_progress"
	case "failed", "failure", "canceled", "cancelled", "expired":
		st.State = "failed"
	case "completed", "success", "succeeded":
		st.State = "completed"
	}
	if p := obj.Get("progress"); p.Type == gjson.String {
		n, _ := strconv.Atoi(strings.TrimSuffix(p.String(), "%"))
		st.Progress = min(100, max(0, n))
	}
	if st.State != "completed" {
		return
	}
	if provider == haojiVideoProvider {
		if obj.Get("delivery.available").Type == gjson.False || obj.Get("usage.state").String() == "provisional" {
			st.State = "in_progress"
			return
		}
		if obj.Get("usage.state").String() == "final" {
			st.OutputSeconds = videoSeconds(obj, "usage.seconds")
			st.ReferenceSeconds = videoSeconds(obj, "usage.reference_video_seconds")
		}
		return
	}
	st.VideoURL = strings.TrimSpace(obj.Get("video_url").String())
	if !validVideoDeliveryURL(st.VideoURL) {
		st.State = "in_progress"
		return
	}
	st.OutputSeconds = videoSeconds(obj, "usage.seconds", "output_seconds", "seconds")
	st.ReferenceSeconds = videoSeconds(obj, "usage.reference_video_seconds", "reference_video_seconds")
}

func validVideoDeliveryURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && validPublicVideoURL(u)
}

func (s *OpenAIGatewayService) openProviderVideoContent(ctx context.Context, account *Account, task *SeedanceQueueTask) (*http.Response, error) {
	if !task.matchesVideoAccount(account) {
		return nil, errors.New("video task account mismatch")
	}
	if task.Provider == haojiVideoProvider {
		resp, err := s.videoAPIRequest(ctx, account, task.Model, task.UpstreamID, nil, true, "")
		if err != nil {
			return nil, err
		}
		return checkedVideoContent(resp)
	}
	// Across signs a temporary URL on each status GET. Don't persist it.
	st, err := s.providerVideoStatus(ctx, account, task)
	if err != nil {
		return nil, err
	}
	if st.State != "completed" || st.VideoURL == "" {
		return nil, ErrSeedanceQueueContentPending
	}
	return s.fetchPublicVideo(ctx, account, st.VideoURL, "")
}

func (s *OpenAIGatewayService) fetchPublicVideo(ctx context.Context, account *Account, raw, byteRange string) (*http.Response, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("invalid video URL")
	}
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	resp, err := s.publicVideoGET(ctx, u, account, proxy, byteRange)
	if err != nil {
		return nil, err
	}
	resp, err = s.followSeedanceQueueContent(ctx, u, resp, account, proxy, byteRange)
	if err != nil {
		return nil, err
	}
	return checkedVideoContent(resp)
}

func (s *OpenAIGatewayService) measureAcrossReferences(ctx context.Context, account *Account, payload []byte) float64 {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	total := 0.0
	for _, ref := range gjson.GetBytes(payload, "reference_videos").Array() {
		duration, err := measureVideoDuration(func(offset int64) (*http.Response, error) {
			return s.fetchPublicVideo(ctx, account, ref.String(), fmt.Sprintf("bytes=%d-%d", offset, offset+yyVideoRangeWindow-1))
		})
		if err != nil || duration <= 0 {
			return 0
		}
		total += duration
	}
	// reference_seconds is NUMERIC(20,9). Reject invalid movie timescales
	// before persistence and avoid rounding a floating-point epsilon up.
	if total >= 1e11 {
		return 0
	}
	return math.Ceil(math.Round(total*1e9) / 1e9)
}

func maxReferenceSeconds(model string) float64 {
	switch model {
	case "happywan", "happywan-seconds":
		return 45.2
	case "seedance-2.5", "seedance-2.6":
		return 30.2
	case "pixverse-v7":
		return 30
	}
	return 0
}

func (task *SeedanceQueueTask) acceptProviderUsage(st SeedanceQueueStatus) bool {
	task.OutputSeconds, task.DurationSource = st.OutputSeconds, "upstream"
	if task.Provider == acrossVideoProvider {
		// Across may return just the video URL. Its generation rate is
		// applied to the submitted whole seconds when usage isn't reported.
		if task.OutputSeconds == 0 {
			task.OutputSeconds, _ = strconv.ParseFloat(task.Seconds, 64)
			task.DurationSource = "requested"
		}
		if task.HasBillableReference && st.ReferenceSeconds > 0 {
			task.ReferenceSeconds = math.Ceil(st.ReferenceSeconds)
		}
	} else {
		task.ReferenceSeconds = st.ReferenceSeconds
	}
	if !task.validProviderUsage() {
		task.OutputSeconds = 0
		task.ReferenceSeconds = 0
		return false
	}
	return true
}

func (task *SeedanceQueueTask) validProviderUsage() bool {
	spec := haojiVideoSpecs[task.Model]
	if task.Provider == acrossVideoProvider {
		spec = acrossVideoSpecs[task.Model]
	}
	mode, _ := videoTaskTariff(ProviderVideoEndpoint(task.Model), task.Model)
	if task.BillingMode != mode || !(task.OutputSeconds > 0 && task.OutputSeconds <= float64(spec.maxDuration)) {
		return false
	}
	if task.HasBillableReference {
		if task.Provider == acrossVideoProvider {
			return task.Model == "happywanJM" && task.ReferenceSeconds > 0 && task.ReferenceSeconds < 1e11
		}
		return task.ReferenceSeconds > 0 && task.ReferenceSeconds <= maxReferenceSeconds(task.Model)
	}
	return task.ReferenceSeconds == 0
}

func (task *SeedanceQueueTask) acceptedPrice(mode BillingMode, units float64) *seedanceQueueAcceptedPrice {
	return &seedanceQueueAcceptedPrice{Mode: mode,
		Base:       task.BasePrice*units + task.ReferenceBasePrice*task.ReferenceSeconds,
		Unit:       task.UnitPrice*units + task.ReferenceUnitPrice*task.ReferenceSeconds,
		Multiplier: task.RateMultiplier}
}
