package app

import (
	"sync"
	"time"
)

// limiter bounds request work per API process; an ingress is still required for distributed limits.
type limiter struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func newLimiter(rate, burst int) *limiter {
	if rate < 1 {
		rate = 50
	}
	if burst < 1 {
		burst = 100
	}
	return &limiter{rate: float64(rate), burst: float64(burst), tokens: float64(burst)}
}
func (l *limiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.last.IsZero() {
		elapsed := now.Sub(l.last).Seconds()
		if elapsed > 0 {
			l.tokens += elapsed * l.rate
			if l.tokens > l.burst {
				l.tokens = l.burst
			}
		}
	}
	l.last = now
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}
