package openaivideo

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
)

// Only the winning upload publishes an account. Other readers can proceed
// concurrently once the file ID is known. Account and credentials stay fixed
// even when a cached upload must be refreshed.
type forwardFile struct {
	gate        chan struct{}
	accountID   atomic.Int64
	destination [32]byte
	id          string
	refreshed   bool
	cleanup     func()
}

// ErrBoundElsewhere can occur if two requests chose different accounts before
// either finished the first upload. The loser must re-enter normal scheduling.
var ErrBoundElsewhere = errors.New("video file already bound to another account")
var ErrDestinationChanged = errors.New("video upstream identity changed; stage a new video")
var ErrFileUnavailable = errors.New("upstream could not find its video file; check Authorization-based routing to the same upstream instance")

func BoundAccountID(ctx context.Context) int64 {
	if f := fileFromContext(ctx).forward; f != nil {
		return f.accountID.Load()
	}
	return 0
}

// ForwardFileID serializes only uploads for one owned file, never inference.
// A confirmed missing file can be replaced once. Concurrent misses for the
// same old ID share its replacement instead of overwriting a newer upload.
func ForwardFileID(ctx context.Context, accountID int64, destination [32]byte, missingID string,
	upload func() (string, func(), error),
) (id string, cached bool, err error) {
	f := fileFromContext(ctx).forward
	if f == nil || accountID <= 0 {
		return "", false, ErrUnsupported
	}
	select {
	case f.gate <- struct{}{}:
		defer func() { <-f.gate }()
	case <-ctx.Done():
		return "", false, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if bound := f.accountID.Load(); bound != 0 {
		if bound != accountID {
			return "", false, ErrBoundElsewhere
		}
		if f.destination != destination {
			return "", false, ErrDestinationChanged
		}
		if f.id != missingID {
			return f.id, true, nil
		}
		// A remote file typically outlives the local one. Repeated misses
		// suggest broken replica affinity, not ordinary expiry.
		if f.refreshed {
			return "", false, ErrFileUnavailable
		}
	}
	id, cleanup, err := upload()
	if err != nil {
		return "", false, err
	}
	if id == "" {
		return "", false, ErrUnsupported
	}
	if f.id != "" {
		f.refreshed = true
		// Preserve both deletions until all readers have released their leases.
		// A different replica may still have the previous file.
		if prior, current := f.cleanup, cleanup; prior != nil && f.id != id {
			cleanup = func() {
				if current != nil {
					current()
				}
				prior()
			}
		}
	}
	f.id, f.destination, f.cleanup = id, destination, cleanup
	f.accountID.Store(accountID)
	return id, false, nil
}

// Cleanup runs only after unlink and the final read lease, never on the
// request path or under the store lock. A bounded backlog prevents a slow
// upstream from exhausting goroutines. Sub2API also expires remote files.
var (
	cleanupPending = make(chan struct{}, DefaultMaxFiles)
	cleanupActive  = make(chan struct{}, DefaultMaxActiveReads)
)

func (f *forwardFile) close() {
	if f == nil || f.cleanup == nil {
		return
	}
	cleanup := f.cleanup
	f.cleanup = nil
	select {
	case cleanupPending <- struct{}{}:
		go func() {
			cleanupActive <- struct{}{}
			defer func() { <-cleanupActive; <-cleanupPending }()
			cleanup()
		}()
	default:
		slog.Warn("video file cleanup queue full; upstream TTL will expire the file")
	}
}
