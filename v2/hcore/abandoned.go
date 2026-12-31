package hcore

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// A start that does not give up when a stop asks it to is left behind (service.go), so
// the stop and the operations after it are not held for good. Left behind is not gone,
// though: it may still hold the cache database lock, a port, or the TUN. Nothing
// remembered it, so the stop reported a clean STOPPED and the next start raced it for
// the cache lock and failed about ten seconds later with "initialize cache-file:
// timeout", although the database was fine.
//
// So a left-behind start is registered here until its instance is closed. The next
// stop and the next start wait for it, bounded: a start waits before it opens the
// cache, so it never races the lock, and a stop that cannot wait it out says so with
// an error instead of a silent clean STOPPED.

// abandonedStartWait is how long a start waits for a left-behind instance to close
// before it gives up with an error. The cache open gives up with its start now, so a
// left-behind start normally closes in well under a second; the bound covers a start
// stuck somewhere slower to listen. A variable for the tests.
var abandonedStartWait = 10 * time.Second

// abandonedStopWait is how long a stop waits for a left-behind instance to close
// before it reports STOPPED with an error. Shorter than a start's wait: the user
// asked to disconnect, and the next start still waits the full bound before it opens
// the cache. A variable for the tests.
var abandonedStopWait = 2 * time.Second

// errAbandonedStillClosing: a start left behind by an earlier stop has not closed yet.
var errAbandonedStillClosing = errors.New("a start left behind by an earlier stop is still closing")

type abandonedInstance struct {
	done     chan struct{} // closed once the instance is closed
	closeErr error         // what closing it answered; read after done
	reported bool          // its close error was surfaced by a wait; under abandonedInstances
}

var abandonedInstances struct {
	sync.Mutex
	pending []*abandonedInstance
}

// registerAbandoned remembers a start left behind; the returned function is called
// once its instance is closed, with what closing it answered.
func registerAbandoned() func(closeErr error) {
	instance := &abandonedInstance{done: make(chan struct{})}
	abandonedInstances.Lock()
	abandonedInstances.pending = append(abandonedInstances.pending, instance)
	abandonedInstances.Unlock()
	var once sync.Once
	return func(closeErr error) {
		once.Do(func() {
			instance.closeErr = closeErr
			close(instance.done)
		})
	}
}

// abandonedPending reports whether a left-behind instance has not closed yet.
func abandonedPending() bool {
	abandonedInstances.Lock()
	defer abandonedInstances.Unlock()
	abandonedInstances.pending = pruneAbandonedLocked(abandonedInstances.pending)
	return len(abandonedInstances.pending) > 0
}

// pruneAbandonedLocked forgets instances that closed cleanly, and ones whose close
// error a wait already surfaced. One that closed with an error nobody has seen yet
// stays, so the next stop or start surfaces it instead of losing it.
func pruneAbandonedLocked(pending []*abandonedInstance) []*abandonedInstance {
	kept := pending[:0]
	for _, instance := range pending {
		select {
		case <-instance.done:
			if instance.closeErr != nil && !instance.reported {
				kept = append(kept, instance)
			}
		default:
			kept = append(kept, instance)
		}
	}
	return kept
}

// waitAbandoned waits up to timeout for every left-behind instance to close. It
// reports whether there was one to wait for. The error is errAbandonedStillClosing
// when one is still closing after timeout, the context's error when ctx gives up
// first (a stop during a start's wait), or what closing an instance answered.
func waitAbandoned(ctx context.Context, timeout time.Duration) (bool, error) {
	abandonedInstances.Lock()
	abandonedInstances.pending = pruneAbandonedLocked(abandonedInstances.pending)
	pending := append([]*abandonedInstance(nil), abandonedInstances.pending...)
	abandonedInstances.Unlock()
	if len(pending) == 0 {
		return false, nil
	}
	stop := stopSignal(ctx)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for _, instance := range pending {
		select {
		case <-instance.done:
			if instance.closeErr != nil {
				abandonedInstances.Lock()
				instance.reported = true
				abandonedInstances.Unlock()
				return true, fmt.Errorf("closing the start left behind: %w", instance.closeErr)
			}
		case <-timer.C:
			return true, fmt.Errorf("%w after %s", errAbandonedStillClosing, timeout)
		case <-ctx.Done():
			return true, ctx.Err()
		case <-stop:
			return true, errStopped
		}
	}
	abandonedInstances.Lock()
	abandonedInstances.pending = pruneAbandonedLocked(abandonedInstances.pending)
	abandonedInstances.Unlock()
	return true, nil
}
