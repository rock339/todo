package main

import (
	"sync"
	"time"
)

// loginRateLimiter is an in-memory sliding window keyed by client IP.
// It complements per-account lockout: unknown emails never touch the database,
// but repeated failures from one address are still throttled.
type loginRateLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   map[string][]time.Time
}

func newLoginRateLimiter(limit int, window time.Duration) *loginRateLimiter {
	return &loginRateLimiter{
		limit:  limit,
		window: window,
		hits:   make(map[string][]time.Time),
	}
}

// allow reports whether a login attempt from ip may proceed, plus how long to wait.
func (l *loginRateLimiter) allow(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-l.window)
	entries := l.hits[ip][:0]
	for _, at := range l.hits[ip] {
		if at.After(cutoff) {
			entries = append(entries, at)
		}
	}
	if len(entries) == 0 {
		delete(l.hits, ip)
	} else {
		l.hits[ip] = entries
	}
	if len(entries) >= l.limit {
		return false, entries[0].Add(l.window).Sub(now)
	}
	return true, 0
}

func (l *loginRateLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits[ip] = append(l.hits[ip], time.Now())
	// 粗粒度清理，避免异常流量把 map 撑大。
	if len(l.hits) > 10000 {
		cutoff := time.Now().Add(-l.window)
		for key, times := range l.hits {
			keep := times[:0]
			for _, at := range times {
				if at.After(cutoff) {
					keep = append(keep, at)
				}
			}
			if len(keep) == 0 {
				delete(l.hits, key)
			} else {
				l.hits[key] = keep
			}
		}
	}
}

func (l *loginRateLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, ip)
}
