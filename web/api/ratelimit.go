package api

import (
	"sync"
	"time"
)

type attemptEntry struct {
	failures     []time.Time
	lockedUntil  time.Time
	lastActivity time.Time
}

// AttemptLimiter tracks failed authentication or second-factor attempts per key
// inside a rolling time window and temporarily locks out excessive failures.
type AttemptLimiter struct {
	mu        sync.Mutex
	window    time.Duration
	maxFails  int
	lockout   time.Duration
	entries   map[string]*attemptEntry
	lastSweep time.Time
}

var (
	// LoginAttemptLimiter limits password and login 2FA brute-force attempts.
	LoginAttemptLimiter = NewAttemptLimiter(5*time.Minute, 10, 5*time.Minute)
	// TwoFAAttemptLimiter limits sensitive TOTP verification brute-force attempts.
	TwoFAAttemptLimiter = NewAttemptLimiter(5*time.Minute, 8, 5*time.Minute)
)

// NewAttemptLimiter constructs a sliding-window failure limiter.
func NewAttemptLimiter(window time.Duration, maxFails int, lockout time.Duration) *AttemptLimiter {
	return &AttemptLimiter{
		window:    window,
		maxFails:  maxFails,
		lockout:   lockout,
		entries:   make(map[string]*attemptEntry),
		lastSweep: time.Now(),
	}
}

// Allow reports whether attempts for any of the non-empty keys may proceed.
// When blocked, it returns the remaining lockout duration and false.
func (l *AttemptLimiter) Allow(keys ...string) (time.Duration, bool) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	l.sweepLocked(now)

	var maxWait time.Duration
	for _, key := range keys {
		if key == "" {
			continue
		}
		entry, ok := l.entries[key]
		if !ok {
			continue
		}
		if entry.lockedUntil.After(now) {
			if wait := entry.lockedUntil.Sub(now); wait > maxWait {
				maxWait = wait
			}
		}
	}
	if maxWait > 0 {
		return maxWait, false
	}
	return 0, true
}

// RecordFailure records a failed attempt against all non-empty keys.
func (l *AttemptLimiter) RecordFailure(keys ...string) {
	now := time.Now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.sweepLocked(now)

	for _, key := range keys {
		if key == "" {
			continue
		}
		entry, ok := l.entries[key]
		if !ok {
			entry = &attemptEntry{}
			l.entries[key] = entry
		}
		kept := entry.failures[:0]
		for _, ts := range entry.failures {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		kept = append(kept, now)
		entry.failures = kept
		entry.lastActivity = now
		if len(entry.failures) >= l.maxFails {
			entry.lockedUntil = now.Add(l.lockout)
			entry.failures = entry.failures[:0]
		}
	}
}

// Reset clears failure history for all non-empty keys upon successful verification.
func (l *AttemptLimiter) Reset(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range keys {
		if key != "" {
			delete(l.entries, key)
		}
	}
}

func (l *AttemptLimiter) sweepLocked(now time.Time) {
	if now.Sub(l.lastSweep) < l.window && len(l.entries) < 4096 {
		return
	}
	l.lastSweep = now
	expireBefore := now.Add(-l.window)
	if l.lockout > l.window {
		expireBefore = now.Add(-l.lockout)
	}
	for k, entry := range l.entries {
		if entry.lockedUntil.Before(now) && entry.lastActivity.Before(expireBefore) {
			delete(l.entries, k)
		}
	}
}
