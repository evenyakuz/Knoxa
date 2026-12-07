package app

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	l := newLimiter(1, 2)
	now := time.Now()
	if !l.allow(now) || !l.allow(now) || l.allow(now) {
		t.Fatal("burst not enforced")
	}
	if !l.allow(now.Add(time.Second)) || l.allow(now.Add(time.Second)) {
		t.Fatal("refill not enforced")
	}
}
