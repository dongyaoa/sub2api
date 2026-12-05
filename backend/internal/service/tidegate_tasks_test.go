//go:build unit

package service

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type seedanceQueueKeyRepo struct {
	APIKeyRepository
	key *APIKey
}

type seedanceMissingAccount struct{ AccountRepository }

func (*seedanceMissingAccount) GetByID(context.Context, int64) (*Account, error) {
	return nil, ErrAccountNotFound
}

func TestSeedanceQueueMissingCredentialBeforeAndAfterSubmission(t *testing.T) {
	missing := seedanceTestAccount()
	delete(missing.Credentials, "api_key")
	for _, repo := range []AccountRepository{&seedanceMissingAccount{}, &openAIRecordUsageAccountRepoStub{account: missing}} {
		gateway := &OpenAIGatewayService{accountRepo: repo}
		worker := NewSeedanceQueueTasks(&seedanceWorkerStore{}, gateway, nil, nil)
		for _, attempted := range []bool{false, true} {
			task := &SeedanceQueueTask{State: "queued", BillingState: VideoTaskBillingPending, UpstreamModel: "seedance-2.5", SubmissionStarted: attempted}
			_, err := worker.advance(context.Background(), task)
			if attempted {
				require.Error(t, err)
				require.Equal(t, VideoTaskBillingPending, task.BillingState, "an ambiguous previous request may have been accepted")
			} else {
				require.NoError(t, err)
				require.Equal(t, "failed", task.State)
				require.Equal(t, VideoTaskBillingNotCharged, task.BillingState)
			}
		}
	}
}

func (r *seedanceQueueKeyRepo) GetByID(context.Context, int64) (*APIKey, error) {
	return r.key, nil
}

// This fake removes real polling delays while exercising the full worker loop.
// Only a single lease is in circulation, like a single row in PostgreSQL.
type seedanceWorkerStore struct {
	SeedanceQueueTaskStore
	due  chan *SeedanceQueueTask
	done chan *SeedanceQueueTask
}

func (r *seedanceWorkerStore) MarkSubmitting(context.Context, *SeedanceQueueTask) error { return nil }

func (r *seedanceWorkerStore) Create(_ context.Context, task *SeedanceQueueTask) (*SeedanceQueueTask, error) {
	task.State, task.BillingState, task.CreatedAt = "queued", VideoTaskBillingPending, time.Now()
	r.due <- task
	return task, nil
}

func (r *seedanceWorkerStore) ClaimDue(ctx context.Context, token string, _, _ time.Duration) (*SeedanceQueueTask, error) {
	select {
	case task := <-r.due:
		task.LeaseToken = token
		return task, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (r *seedanceWorkerStore) SaveClaim(_ context.Context, task *SeedanceQueueTask, _ time.Duration) error {
	if task.BillingState == VideoTaskBillingPending {
		r.due <- task
	} else {
		r.done <- task
	}
	return nil
}

func TestSeedanceQueueWorkerSettlesWithoutClientPolling(t *testing.T) {
	const model = "seedance-2.5"
	const groupID = int64(71)
	for _, tc := range []struct {
		name, result, wantState, wantBilling string
	}{
		{"success", `{"video":{"url":"https://cdn.example/test.mp4"}}`, "completed", VideoTaskBillingCharged},
		{"safety", `{"error":"Video blocked by content policy"}`, "failed", VideoTaskBillingNotCharged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
			billing := &openAIRecordUsageBillingRepoStub{}
			gateway := newOpenAIRecordUsageServiceWithBillingRepoForTest(usageRepo, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			account := seedanceTestAccount()
			account.Credentials["base_url"] = "https://queue.example"
			gateway.accountRepo = &openAIRecordUsageAccountRepoStub{account: account}
			gateway.resolver = newOpenAIImageChannelPricingResolverForTest(t, groupID, model, 0.50)
			cache := gateway.resolver.channelService.cache.Load().(*channelCache)
			cache.pricingByGroupModel[channelModelKey{groupID: groupID, model: model}].BillingMode = BillingModePerRequest
			uncertain := grokMediaContentStatusResponse(`{"error":"temporary failure"}`)
			uncertain.StatusCode = http.StatusBadGateway
			up := &grokMediaContentUpstreamStub{responses: []*http.Response{
				uncertain, grokMediaContentStatusResponse(`{"request_id":"job-1"}`),
				grokMediaContentStatusResponse(`{"status":"IN_PROGRESS"}`),
				grokMediaContentStatusResponse(`{"status":"COMPLETED"}`), grokMediaContentStatusResponse(tc.result),
			}}
			gateway.httpUpstream = up
			key := &APIKey{ID: 2, UserID: 1, User: &User{ID: 1}, GroupID: i64p(groupID), Group: &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1}}
			store := &seedanceWorkerStore{due: make(chan *SeedanceQueueTask, 1), done: make(chan *SeedanceQueueTask, 1)}
			worker := NewSeedanceQueueTasks(store, gateway, &APIKeyService{apiKeyRepo: &seedanceQueueKeyRepo{key: key}}, nil)
			task, err := worker.Submit(context.Background(), key, account, nil, model, model, model, []byte(`{"prompt":"test","duration":6}`), "client-id")
			require.NoError(t, err)
			idem := strings.TrimPrefix(task.ID, SeedanceQueueTaskPrefix)
			require.Equal(t, 0.50, task.UnitPrice)
			// The creditor must be able to settle the accepted quote even after
			// the operator deletes its tariff and changes the group multiplier.
			delete(cache.pricingByGroupModel, channelModelKey{groupID: groupID, model: model})
			key.Group.RateMultiplier = 7
			worker.Start()
			defer worker.Stop()
			var finished *SeedanceQueueTask
			select {
			case finished = <-store.done:
			case <-time.After(3 * time.Second):
				t.Fatal("worker did not reach terminal billing")
			}
			require.Equal(t, tc.wantState, finished.State)
			require.Equal(t, tc.wantBilling, finished.BillingState)
			require.NotNil(t, finished.CompletedAt)
			require.Empty(t, finished.Payload)
			require.Len(t, up.requests, 5)
			require.Equal(t, idem, up.requests[0].Header.Get("Idempotency-Key"))
			require.Equal(t, idem, up.requests[1].Header.Get("Idempotency-Key"))
			if tc.wantState == "failed" {
				require.Zero(t, billing.calls)
				return
			}
			require.Equal(t, 1, billing.calls)
			require.Equal(t, StableGrokVideoBillingRequestID(finished.ID), billing.lastCmd.RequestID)
			require.InDelta(t, 0.50, billing.lastCmd.BalanceCost, 1e-9)
			require.Equal(t, 1.0, usageRepo.lastLog.RateMultiplier)
			require.Equal(t, 1, usageRepo.lastLog.VideoCount)
			require.Equal(t, 6, *usageRepo.lastLog.VideoDurationSeconds)
		})
	}
}
