package base

import (
	"testing"
	"time"
)

func TestCircuitBreakerLifecycleAndReset(t *testing.T) {
	cb := newCircuitBreaker(
		CircuitBreakerConfig{
			Threshold:   2,
			Timeout:     time.Hour,
			HalfOpenMax: 1,
			MaxOpenTime: 24 * time.Hour,
		},
		"test",
	)

	cb.RecordFailure()
	cb.RecordSuccess() // a success while closed clears the count

	if cb.GetFailureCount() != 0 || cb.GetState() != string(StateClosed) {
		t.Fatalf("after success: %d failures, state %s", cb.GetFailureCount(), cb.GetState())
	}

	cb.RecordFailure()
	cb.RecordFailure()

	if cb.GetState() != string(StateOpen) || cb.Allow() || cb.CanMakeRequest() {
		t.Fatalf("threshold reached but state %s, allow %t", cb.GetState(), cb.Allow())
	}

	cb.RecordSuccess() // ignored while open

	if cb.GetState() != string(StateOpen) {
		t.Fatal("success while open closed the breaker")
	}

	cb.Reset()

	if cb.GetState() != string(StateClosed) || cb.GetFailureCount() != 0 || !cb.Allow() {
		t.Errorf("after Reset: state %s, failures %d", cb.GetState(), cb.GetFailureCount())
	}
}

func TestCircuitBreakerAllowDoesNotConsume(t *testing.T) {
	cb := newCircuitBreaker(CircuitBreakerConfig{
		Threshold:   1,
		Timeout:     time.Millisecond,
		HalfOpenMax: 1,
	}, "t")

	cb.RecordFailure()
	time.Sleep(5 * time.Millisecond)

	for range 3 {
		if !cb.Allow() {
			t.Fatal("Allow should report a probe is possible")
		}
	}

	if cb.GetState() != string(StateOpen) {
		t.Fatalf("Allow changed state to %s", cb.GetState())
	}

	ok, probe := cb.acquire()
	if !ok || !probe {
		t.Fatal("expected a half-open probe slot")
	}

	if cb.Allow() {
		t.Fatal("probe budget exhausted, Allow should be false")
	}

	cb.ReleaseProbe()

	if !cb.Allow() {
		t.Fatal("released probe slot should be available again")
	}
}

// TestCircuitBreakerHook: the hook hears an outage once when the breaker
// opens (not again when a probe fails or it reopens after a forced reset)
// and once when a request succeeds again, also after a forced reset.
func TestCircuitBreakerHook(t *testing.T) {
	var events []bool

	h := func(client string, open bool) {
		if client == "hooked" {
			events = append(events, open)
		}
	}

	BreakerHook.Store(&h)
	t.Cleanup(func() { BreakerHook.Store(nil) })

	cb := newCircuitBreaker(
		CircuitBreakerConfig{
			Threshold:   2,
			Timeout:     time.Millisecond,
			HalfOpenMax: 1,
			MaxOpenTime: time.Hour,
		},
		"hooked",
	)

	cb.RecordFailure()
	cb.RecordFailure() // opens
	cb.RecordFailure()

	time.Sleep(2 * time.Millisecond)

	if ok, probe := cb.acquire(); !ok || !probe {
		t.Fatal("no half-open probe")
	}

	cb.RecordFailure() // probe fails: open again, same outage

	time.Sleep(2 * time.Millisecond)
	cb.acquire()
	cb.RecordSuccess() // works again

	if len(events) != 2 || !events[0] || events[1] {
		t.Fatalf("events = %v, want [true false]", events)
	}

	// A forced reset is no recovery; the next success is.
	cb.RecordFailure()
	cb.RecordFailure()

	cb.mu.Lock()
	cb.firstOpenTime = time.Now().Add(-2 * time.Hour)
	cb.mu.Unlock()

	if ok, _ := cb.acquire(); !ok || cb.GetState() != string(StateClosed) {
		t.Fatal("no forced reset")
	}

	cb.RecordFailure()
	cb.RecordFailure() // reopens: still the same outage

	if len(events) != 3 || !events[2] {
		t.Fatalf("after the second outage: %v", events)
	}

	cb.Reset()
	cb.RecordSuccess()

	if len(events) != 4 || events[3] {
		t.Errorf("after reset and success: %v", events)
	}
}

// TestRetryBreaker: retrying a paused client admits a request at once
// (before the timeout) and one success closes the breaker even when
// half-open needs several; a closed or unknown client has nothing to retry.
func TestRetryBreaker(t *testing.T) {
	cb := newCircuitBreaker(
		CircuitBreakerConfig{
			Threshold:   1,
			Timeout:     time.Hour,
			HalfOpenMax: 3,
			MaxOpenTime: 4 * time.Hour,
		},
		"retry-test",
	)

	if RetryBreaker("retry-test") != 0 || RetryBreaker("no-such-client") != 0 {
		t.Fatal("retry without an open breaker")
	}

	cb.RecordFailure()

	if cb.CanMakeRequest() {
		t.Fatal("open breaker admitted a request")
	}

	if RetryBreaker("retry-test") != 1 {
		t.Fatal("open breaker not retried")
	}

	if !cb.CanMakeRequest() {
		t.Fatal("no request after retry")
	}

	cb.RecordSuccess()

	if cb.GetState() != string(StateClosed) {
		t.Fatalf("state after one success = %s", cb.GetState())
	}

	// A failed retry pauses it again.
	cb.RecordFailure()
	RetryBreaker("retry-test")
	cb.CanMakeRequest()
	cb.RecordFailure()

	if cb.GetState() != string(StateOpen) {
		t.Fatalf("state after failed retry = %s", cb.GetState())
	}
}
