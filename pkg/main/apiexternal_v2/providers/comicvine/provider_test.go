package comicvine

import (
	"context"
	"testing"
	"time"
)

// TestWaitTurnCancelled: a cancelled request stops waiting for its slot.
func TestWaitTurnCancelled(t *testing.T) {
	pace.Lock()
	lastCall = time.Now().Add(time.Minute)
	pace.Unlock()

	t.Cleanup(func() {
		pace.Lock()
		lastCall = time.Time{}
		pace.Unlock()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	if err := waitTurn(ctx); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("waitTurn: %v after %v", err, time.Since(start))
	}
}
