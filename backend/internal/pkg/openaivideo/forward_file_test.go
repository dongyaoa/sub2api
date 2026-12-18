package openaivideo

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func acquireForwardLease(t *testing.T, s *Store, fileID string) (context.Context, func()) {
	t.Helper()
	owner, ok := alice.owner()
	ctx, release, acquired := s.AcquireContext(t.Context(), owner, ok, fileID)
	require.True(t, acquired)
	require.Equal(t, fileID, FileID(ctx))
	t.Cleanup(release)
	return ctx, release
}

func TestForwardFileIDConcurrentBindingAndCanceledWaiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore()
		defer s.Stop()
		mp4 := mp4Fixtures(t)["faststart"]
		id := uploadOK(t, s, alice, mp4)
		first, _ := acquireForwardLease(t, s, id)
		second, _ := acquireForwardLease(t, s, id)
		waiter, _ := acquireForwardLease(t, s, id)
		require.Equal(t, mp4, File(first))
		destination := [32]byte{1}
		var uploads atomic.Int32
		resume := make(chan struct{})
		upload := func() (string, func(), error) {
			uploads.Add(1)
			<-resume
			return "file-remote", nil, nil
		}
		type result struct {
			id     string
			cached bool
			err    error
		}
		run := func(ctx context.Context, account int64) <-chan result {
			done := make(chan result, 1)
			go func() {
				id, cached, err := ForwardFileID(ctx, account, destination, "", upload)
				done <- result{id, cached, err}
			}()
			return done
		}
		winner := run(first, 1)
		synctest.Wait()
		loser := run(second, 2)
		wctx, cancel := context.WithCancel(waiter)
		canceled := run(wctx, 1)
		synctest.Wait()
		require.Equal(t, int32(1), uploads.Load())
		require.Zero(t, BoundAccountID(second), "do not publish the binding until upload succeeds")
		require.Empty(t, loser)
		require.Empty(t, canceled)
		cancel()
		synctest.Wait()
		require.Len(t, canceled, 1, "a canceled waiter must not wait for the upload")
		require.ErrorIs(t, (<-canceled).err, context.Canceled)
		close(resume)
		require.Equal(t, result{id: "file-remote"}, <-winner)
		require.ErrorIs(t, (<-loser).err, ErrBoundElsewhere)
		require.Equal(t, int64(1), BoundAccountID(second))
		require.Equal(t, result{id: "file-remote", cached: true}, <-run(second, 1))

		// A rotated key or changed endpoint cannot reuse or refresh a bound ID.
		_, _, err := ForwardFileID(second, 1, [32]byte{2}, "file-remote", upload)
		require.ErrorIs(t, err, ErrDestinationChanged)
		require.Equal(t, int32(1), uploads.Load())
	})
}

func TestForwardFileIDFailedUploadDoesNotBindOrExposeFile(t *testing.T) {
	s := NewStore()
	defer s.Stop()
	staged := uploadOK(t, s, alice, mp4Fixtures(t)["faststart"])
	ctx, _ := acquireForwardLease(t, s, staged)
	fail := errors.New("upload failed")
	_, _, err := ForwardFileID(ctx, 1, [32]byte{1}, "", func() (string, func(), error) {
		return "", nil, fail
	})
	require.ErrorIs(t, err, fail)
	require.Zero(t, BoundAccountID(ctx))
	_, _, err = ForwardFileID(ctx, 1, [32]byte{1}, "", func() (string, func(), error) {
		return "", nil, nil
	})
	require.ErrorIs(t, err, ErrUnsupported)
	require.Zero(t, BoundAccountID(ctx))

	id, cached, err := ForwardFileID(ctx, 2, [32]byte{2}, "", func() (string, func(), error) {
		return "file-retry", nil, nil
	})
	require.NoError(t, err)
	require.False(t, cached)
	require.Equal(t, "file-retry", id)
	require.Equal(t, int64(2), BoundAccountID(ctx))
	for _, caller := range []testCaller{bob, {}, {userID: alice.userID, apiKeyID: alice.apiKeyID, secret: "rotated"}} {
		owner, ok := caller.owner()
		other, release, acquired := s.AcquireContext(t.Context(), owner, ok, staged)
		require.False(t, acquired)
		require.Nil(t, release)
		require.Nil(t, File(other))
		require.Zero(t, BoundAccountID(other))
		_, _, err = ForwardFileID(other, 2, [32]byte{2}, "", nil)
		require.ErrorIs(t, err, ErrUnsupported)
	}
}

func TestForwardFileIDConcurrentRefreshSharesReplacement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore()
		defer s.Stop()
		staged := uploadOK(t, s, alice, mp4Fixtures(t)["faststart"])
		ctx, release := acquireForwardLease(t, s, staged)
		dest := [32]byte{1}
		id, _, err := ForwardFileID(ctx, 1, dest, "", func() (string, func(), error) {
			return "file-old", nil, nil
		})
		require.NoError(t, err)
		require.Equal(t, "file-old", id)
		failed := errors.New("refresh failed")
		_, _, err = ForwardFileID(ctx, 1, dest, id, func() (string, func(), error) {
			return "", nil, failed
		})
		require.ErrorIs(t, err, failed)
		require.Equal(t, int64(1), BoundAccountID(ctx))
		_, _, err = ForwardFileID(ctx, 2, dest, id, nil)
		require.ErrorIs(t, err, ErrBoundElsewhere)

		var uploads, refreshed, cleaned atomic.Int32
		resume := make(chan struct{})
		var readers atomic.Int32
		for range 8 {
			lease, done := acquireForwardLease(t, s, staged)
			go func() {
				defer done()
				got, cached, err := ForwardFileID(lease, 1, dest, id, func() (string, func(), error) {
					uploads.Add(1)
					<-resume
					return "file-new", func() { cleaned.Add(1) }, nil
				})
				if err != nil || got != "file-new" {
					t.Errorf("refresh returned %q, %v", got, err)
				}
				if !cached {
					refreshed.Add(1)
				}
				readers.Add(1)
			}()
		}
		synctest.Wait()
		require.Equal(t, int32(1), uploads.Load())
		require.Zero(t, readers.Load())
		close(resume)
		synctest.Wait()
		require.Equal(t, int32(8), readers.Load())
		require.Equal(t, int32(1), refreshed.Load())
		require.Equal(t, int32(1), uploads.Load())
		release()
		require.Equal(t, http.StatusOK, doDelete(s, alice, staged).Code)
		synctest.Wait()
		require.Equal(t, int32(1), cleaned.Load())
	})
}

func TestAcquireContextCleanupAfterFinalLease(t *testing.T) {
	for _, op := range []string{"delete", "expire"} {
		t.Run(op, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := NewStore()
				defer s.Stop()
				clock := withClock(s)
				id := uploadOK(t, s, alice, mp4Fixtures(t)["faststart"])
				ctx, releaseFirst := acquireForwardLease(t, s, id)
				other, releaseLast := acquireForwardLease(t, s, id)
				var calls atomic.Int32
				_, _, err := ForwardFileID(ctx, 1, [32]byte{1}, "", func() (string, func(), error) {
					return "file-remote", func() { calls.Add(1) }, nil
				})
				require.NoError(t, err)
				if op == "delete" {
					require.Equal(t, http.StatusOK, doDelete(s, alice, id).Code)
				} else {
					clock.add(DefaultTTL + time.Second)
				}
				owner, ok := alice.owner()
				_, _, acquired := s.AcquireContext(t.Context(), owner, ok, id)
				require.False(t, acquired)
				releaseFirst()
				releaseFirst()
				synctest.Wait()
				require.Zero(t, calls.Load())
				require.Positive(t, usedBytes(s))
				require.Equal(t, int64(1), BoundAccountID(other))
				releaseLast()
				releaseLast()
				expectError(t, doDelete(s, alice, id), http.StatusNotFound, "file_not_found")
				synctest.Wait()
				require.Equal(t, int32(1), calls.Load())
				require.Zero(t, usedBytes(s))
			})
		})
	}
}
