package core

import (
	"sync"
	"time"
)

// Limiter locks a key (device ID or user) after too many failed PIN attempts.
// A 4-digit PIN is only safe together with a tight attempt limit.
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	lock   time.Duration
	state  map[string]*limitState
}

type limitState struct {
	fails       int
	first       time.Time
	lockedUntil time.Time
}

func NewLimiter(max int, window, lock time.Duration) *Limiter {
	l := &Limiter{max: max, window: window, lock: lock, state: map[string]*limitState{}}
	go func() {
		for range time.Tick(10 * time.Minute) {
			l.gc()
		}
	}()
	return l
}

// Allowed reports whether the key may attempt again, and if not, for how long it is locked.
func (l *Limiter) Allowed(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.state[key]
	if st == nil {
		return true, 0
	}
	if wait := time.Until(st.lockedUntil); wait > 0 {
		return false, wait
	}
	return true, 0
}

// Fail records a failed attempt.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	st := l.state[key]
	if st == nil || now.Sub(st.first) > l.window {
		st = &limitState{first: now}
		l.state[key] = st
	}
	st.fails++
	if st.fails >= l.max {
		st.lockedUntil = now.Add(l.lock)
		st.fails = 0
		st.first = now
	}
}

// Reset clears the failure count after a success.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.state, key)
}

func (l *Limiter) gc() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for k, st := range l.state {
		if now.After(st.lockedUntil) && now.Sub(st.first) > l.window {
			delete(l.state, k)
		}
	}
}
