// This file limits password login attempts by client address and normalized email.
package httpapi

import (
	"sync"
	"time"

	authcontract "mainplatform/module/auth/contract"
)

type loginLimiter struct {
	mu      sync.Mutex
	resetAt time.Time
	byIP    map[string]int
	byEmail map[string]int
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{byIP: make(map[string]int), byEmail: make(map[string]int)}
}

// retryAfter reserves an attempt and returns the seconds to wait if the limit was reached.
func (l *loginLimiter) retryAfter(ip, email string, now time.Time) int {
	const (
		ipLimit    = 20
		emailLimit = 5
		maxKeys    = 10_000
	)

	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.resetAt) {
		l.resetAt = now.Add(time.Minute)
		clear(l.byIP)
		clear(l.byEmail)
	}
	trackEmail := email != "" && len(email) <= authcontract.MaxEmailBytes
	ipAttempts := l.byIP[ip]
	emailAttempts := l.byEmail[email]
	if ipAttempts >= ipLimit || (ipAttempts == 0 && len(l.byIP) >= maxKeys) ||
		(trackEmail && (emailAttempts >= emailLimit || (emailAttempts == 0 && len(l.byEmail) >= maxKeys))) {
		return int((l.resetAt.Sub(now) + time.Second - 1) / time.Second)
	}
	l.byIP[ip]++
	if trackEmail {
		l.byEmail[email]++
	}
	return 0
}
