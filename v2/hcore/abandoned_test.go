package hcore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A start left behind by a stop may still hold the cache database lock. The stop must
// not report a clean STOPPED while it does, and the next start must wait for the
// left-behind instance to close instead of racing it for the lock and failing with
// "initialize cache-file: timeout" about ten seconds later.
func TestAbandonedStartIsWaitedForByStopAndNextStart(t *testing.T) {
	mixedPort, _ := setupOperationTest(t)
	stuck := newStuckService()
	withStuckStarts(t, stuck)
	previousGrace := startInterruptGrace
	startInterruptGrace = 300 * time.Millisecond
	t.Cleanup(func() { startInterruptGrace = previousGrace })

	started := make(chan error, 1)
	go func() {
		_, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
		started <- err
	}()
	waitStuck(t, stuck, started)

	// the stop leaves the stuck start behind: it says so, with an error, instead of a
	// silent clean STOPPED
	response, err := Stop()
	require.Error(t, err, "a stop over a left-behind start is not a clean stop")
	require.Contains(t, err.Error(), "left behind")
	require.Equal(t, CoreStates_STOPPED, response.CoreState)
	require.ErrorIs(t, <-started, errStopped)
	require.False(t, startedService())

	// the next start waits for the left-behind instance to close; it does not begin
	// (and does not open the cache) while that instance is still stuck
	next := make(chan error, 1)
	go func() {
		_, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
		next <- err
	}()
	select {
	case err := <-next:
		t.Fatalf("the next start returned while the left-behind start was still stuck: %v", err)
	case <-time.After(700 * time.Millisecond):
	}
	require.False(t, listening(mixedPort))

	stuck.unblock()
	select {
	case err := <-next:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the next start never completed after the left-behind start closed")
	}
	require.True(t, listening(mixedPort))
}

// A start asked for while the core is stopping is answered at once with
// INSTANCE_NOT_STOPPED; it is never silently dropped and never queued behind the stop.
func TestStartDuringStoppingIsAnsweredNotDropped(t *testing.T) {
	setupOperationTest(t)
	setStateForTest(CoreStates_STOPPING)
	t.Cleanup(func() { setStateForTest(CoreStates_STOPPED) })

	response := startInBackground(&StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
	require.Equal(t, MessageType_INSTANCE_NOT_STOPPED, response.MessageType)
	require.Equal(t, CoreStates_STOPPING, response.CoreState)

	queue.Lock()
	pending := queue.pending
	queue.Unlock()
	require.Zero(t, pending, "the refused start was not queued")
}

func setStateForTest(state CoreStates) {
	stateMu.Lock()
	defer stateMu.Unlock()
	setCoreState(state)
}

// The registry wait is bounded and checked: still closing after the bound is an
// error, and what closing the instance answered is surfaced, not swallowed.
func TestWaitAbandonedIsBoundedAndChecked(t *testing.T) {
	had, err := waitAbandoned(context.Background(), time.Second)
	require.False(t, had)
	require.NoError(t, err)

	closed := registerAbandoned()
	require.True(t, abandonedPending())
	had, err = waitAbandoned(context.Background(), 100*time.Millisecond)
	require.True(t, had)
	require.ErrorIs(t, err, errAbandonedStillClosing)

	closeErr := errors.New("closing failed")
	closed(closeErr)
	had, err = waitAbandoned(context.Background(), time.Second)
	require.True(t, had)
	require.ErrorIs(t, err, closeErr)
	require.False(t, abandonedPending(), "a closed instance is forgotten")

	// a wait given up by its context returns that, promptly
	closed = registerAbandoned()
	defer closed(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	had, err = waitAbandoned(ctx, time.Minute)
	require.True(t, had)
	require.ErrorIs(t, err, context.Canceled)
}
