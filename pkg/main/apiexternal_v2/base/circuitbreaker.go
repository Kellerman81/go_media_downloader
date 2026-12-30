package base

import (
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

//
// CircuitBreaker - Prevents cascading failures
// States: Closed -> Open -> Half-Open -> Closed
//

type CircuitBreakerState string

const (
	StateClosed   CircuitBreakerState = "closed"
	StateOpen     CircuitBreakerState = "open"
	StateHalfOpen CircuitBreakerState = "half_open"
)

// CircuitBreakerConfig holds circuit breaker configuration.
type CircuitBreakerConfig struct {
	Threshold   int           // Number of failures to open
	Timeout     time.Duration // How long to stay open before trying half-open
	HalfOpenMax int           // Max requests in half-open state
	MaxOpenTime time.Duration // Max time to stay open before forcing reset (prevents infinite open state)
}

// CircuitBreaker implements the circuit breaker pattern.
type CircuitBreaker struct {
	mu         sync.RWMutex
	config     CircuitBreakerConfig
	clientName string // For logging

	state            CircuitBreakerState
	failures         int
	lastFailureTime  time.Time
	firstOpenTime    time.Time // When circuit first opened (for max open time tracking)
	halfOpenSuccess  int
	halfOpenAttempts int

	// announced: BreakerHook was told the breaker opened and not yet that
	// the client works again (a forced reset after MaxOpenTime is no
	// recovery, the next success is).
	announced bool
}

// BreakerHook, when set, is told when a client's breaker opens (requests
// paused after failures; once per outage) and when a request succeeds again
// after that. It runs outside the breaker's lock.
var BreakerHook atomic.Pointer[func(client string, open bool)]

func (cb *CircuitBreaker) notify(open bool) {
	if h := BreakerHook.Load(); h != nil {
		(*h)(cb.clientName, open)
	}
}

// NewCircuitBreaker creates a new circuit breaker.
func newCircuitBreaker(config CircuitBreakerConfig, clientName string) *CircuitBreaker {
	// Set defaults
	if config.Threshold == 0 {
		config.Threshold = 5
	}

	if config.Timeout == 0 {
		config.Timeout = 60 * time.Second
	}

	if config.HalfOpenMax == 0 {
		config.HalfOpenMax = 3
	}

	if config.MaxOpenTime == 0 {
		config.MaxOpenTime = 4 * time.Hour
	}

	cb := &CircuitBreaker{
		config:     config,
		clientName: clientName,
		state:      StateClosed,
	}

	breakers.add(cb)

	return cb
}

// breakers finds the breakers of a client name for RetryBreaker. Clients
// are created anew when the config changes; weak pointers let the old ones
// go.
var breakers = &breakerRegistry{byName: make(map[string][]weak.Pointer[CircuitBreaker])}

type breakerRegistry struct {
	mu     sync.Mutex
	byName map[string][]weak.Pointer[CircuitBreaker]
}

func (r *breakerRegistry) add(cb *CircuitBreaker) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.byName[cb.clientName] = append(r.live(cb.clientName), weak.Make(cb))
}

// live drops the collected breakers of a name and returns the rest.
func (r *breakerRegistry) live(name string) []weak.Pointer[CircuitBreaker] {
	list := r.byName[name][:0]
	items := r.byName[name]

	for itemIndex := range items {
		w := items[itemIndex]
		if w.Value() != nil {
			list = append(list, w)
		}
	}

	if len(list) == 0 {
		delete(r.byName, name)

		return nil
	}

	r.byName[name] = list

	return list
}

// RetryBreaker lets the paused requests of a client be tried again now: each
// open breaker of that name admits a request at once, and a single success
// closes it (announced through BreakerHook like any recovery); a failure
// pauses it again. Returns how many breakers were paused.
func RetryBreaker(name string) int {
	breakers.mu.Lock()

	list := breakers.live(name)
	breakers.mu.Unlock()

	n := 0

	for listIndex := range list {
		w := list[listIndex]
		if cb := w.Value(); cb != nil && cb.retryNow() {
			n++
		}
	}

	return n
}

func (cb *CircuitBreaker) retryNow() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if cb.state == StateClosed {
		return false
	}

	cb.state = StateHalfOpen
	cb.halfOpenAttempts = 0
	cb.halfOpenSuccess = max(0, cb.config.HalfOpenMax-1)

	return true
}

// CanMakeRequest checks if a request can be made. In half-open state an
// admitted request consumes a probe slot, which must be settled with
// RecordSuccess/RecordFailure, or returned with ReleaseProbe when no request
// is sent after all.
func (cb *CircuitBreaker) CanMakeRequest() bool {
	ok, _ := cb.acquire()
	return ok
}

// acquire is CanMakeRequest that also reports whether a half-open probe slot
// was consumed.
func (cb *CircuitBreaker) acquire() (ok, probe bool) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case StateClosed:
		return true, false

	case StateOpen:
		// Check if max open time exceeded - force reset to closed
		if !cb.firstOpenTime.IsZero() && time.Since(cb.firstOpenTime) > cb.config.MaxOpenTime {
			openDuration := time.Since(cb.firstOpenTime)
			logger.Logtype(logger.StatusWarning, 0).
				Str("client", cb.clientName).
				Dur("open_duration", openDuration).
				Dur("max_open_time", cb.config.MaxOpenTime).
				Int("failures", cb.failures).
				Msg("Circuit breaker FORCE RESET - max open time exceeded, resetting to closed")

			cb.state = StateClosed
			cb.failures = 0
			cb.firstOpenTime = time.Time{}

			return true, false
		}

		// Check if timeout has elapsed
		if time.Since(cb.lastFailureTime) > cb.config.Timeout {
			cb.state = StateHalfOpen
			// Count this transitioning request against the half-open budget
			// too, matching the StateHalfOpen branch below - otherwise the
			// probe request that triggers Open->HalfOpen isn't counted, and
			// HalfOpenMax lets one extra request through beyond the configured
			// limit before the next call would correctly start blocking.
			cb.halfOpenAttempts = 1
			cb.halfOpenSuccess = 0

			return true, true
		}

		return false, false

	case StateHalfOpen:
		// Check if max open time exceeded - force reset to closed
		if !cb.firstOpenTime.IsZero() && time.Since(cb.firstOpenTime) > cb.config.MaxOpenTime {
			openDuration := time.Since(cb.firstOpenTime)
			logger.Logtype(logger.StatusWarning, 0).
				Str("client", cb.clientName).
				Dur("open_duration", openDuration).
				Dur("max_open_time", cb.config.MaxOpenTime).
				Int("failures", cb.failures).
				Msg("Circuit breaker FORCE RESET - max open time exceeded in half-open state, resetting to closed")

			cb.state = StateClosed
			cb.failures = 0
			cb.firstOpenTime = time.Time{}
			cb.halfOpenSuccess = 0
			cb.halfOpenAttempts = 0

			return true, false
		}

		// Allow limited requests in half-open state
		if cb.halfOpenAttempts < cb.config.HalfOpenMax {
			cb.halfOpenAttempts++
			return true, true
		}

		return false, false

	default:
		return false, false
	}
}

// Allow reports whether CanMakeRequest would currently admit a request,
// without consuming a half-open probe slot or changing state. Use it for
// pre-flight checks that are not immediately followed by a request.
func (cb *CircuitBreaker) Allow() bool {
	cb.mu.RLock()
	defer cb.mu.RUnlock()

	maxOpenExceeded := !cb.firstOpenTime.IsZero() &&
		time.Since(cb.firstOpenTime) > cb.config.MaxOpenTime

	switch cb.state {
	case StateClosed:
		return true
	case StateOpen:
		return maxOpenExceeded || time.Since(cb.lastFailureTime) > cb.config.Timeout
	case StateHalfOpen:
		return maxOpenExceeded || cb.halfOpenAttempts < cb.config.HalfOpenMax
	default:
		return false
	}
}

// ReleaseProbe returns a half-open probe slot taken by CanMakeRequest when
// the request was never sent (or was cancelled by the caller), so the
// breaker is not left waiting for a result that never comes.
func (cb *CircuitBreaker) ReleaseProbe() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if cb.state == StateHalfOpen && cb.halfOpenAttempts > 0 {
		cb.halfOpenAttempts--
	}
}

// RecordSuccess records a successful request.
func (cb *CircuitBreaker) RecordSuccess() {
	if cb.recordSuccess() {
		cb.notify(false)
	}
}

// recordSuccess is RecordSuccess; true when the client works again after an
// announced outage.
func (cb *CircuitBreaker) recordSuccess() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case StateClosed:
		// Reset failure count on success
		cb.failures = 0

	case StateHalfOpen:
		cb.halfOpenSuccess++
		// If all half-open requests succeeded, close the circuit
		if cb.halfOpenSuccess < cb.config.HalfOpenMax {
			break
		}

		cb.state = StateClosed
		cb.failures = 0
		cb.halfOpenSuccess = 0
		cb.halfOpenAttempts = 0
		cb.firstOpenTime = time.Time{} // Clear open time tracker

	default:
		// StateOpen: success while open has no effect
		return false
	}

	recovered := cb.announced && cb.state == StateClosed
	if recovered {
		cb.announced = false
	}

	return recovered
}

// RecordFailure records a failed request.
func (cb *CircuitBreaker) RecordFailure() {
	if cb.recordFailure() {
		cb.notify(true)
	}
}

// recordFailure is RecordFailure; true when the breaker opened for a new
// outage.
func (cb *CircuitBreaker) recordFailure() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.failures++

	cb.lastFailureTime = time.Now()

	switch cb.state {
	case StateClosed:
		// Open circuit if threshold is reached
		if cb.failures >= cb.config.Threshold {
			cb.state = StateOpen
			cb.firstOpenTime = time.Now() // Track when circuit first opened
		}

	case StateHalfOpen:
		// Any failure in half-open state reopens the circuit
		cb.state = StateOpen
		cb.halfOpenSuccess = 0
		cb.halfOpenAttempts = 0
		// Don't reset firstOpenTime - keep tracking total open duration

	default:
		// StateOpen: circuit already open, failures tracked but no state change
	}

	opened := cb.state == StateOpen && !cb.announced
	if opened {
		cb.announced = true
	}

	return opened
}

// GetState returns the current circuit breaker state.
func (cb *CircuitBreaker) GetState() string {
	cb.mu.RLock()
	defer cb.mu.RUnlock()

	return string(cb.state)
}

// GetFailureCount returns the current failure count.
func (cb *CircuitBreaker) GetFailureCount() int {
	cb.mu.RLock()
	defer cb.mu.RUnlock()

	return cb.failures
}

// Reset manually resets the circuit breaker to closed state.
func (cb *CircuitBreaker) Reset() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.state = StateClosed
	cb.failures = 0
	cb.halfOpenSuccess = 0
	cb.halfOpenAttempts = 0
	cb.firstOpenTime = time.Time{}
}
