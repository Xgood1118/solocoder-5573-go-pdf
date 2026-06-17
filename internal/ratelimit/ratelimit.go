package ratelimit

import (
	"sync"
	"time"

	"github.com/pdfmaster/pdfcore/internal/config"
)

type bucket struct {
	tokens  int
	lastRefill time.Time
}

type RateLimiter struct {
	cfg     config.RateLimitConfig
	mu      sync.Mutex
	ipMap   map[string]*bucket
	userMap map[string]*bucket
}

func New(cfg config.RateLimitConfig) *RateLimiter {
	return &RateLimiter{
		cfg:     cfg,
		ipMap:   make(map[string]*bucket),
		userMap: make(map[string]*bucket),
	}
}

func (r *RateLimiter) refill(b *bucket, max int) {
	now := time.Now()
	elapsed := now.Sub(b.lastRefill)
	refillAmount := int(elapsed / r.cfg.Window * time.Duration(max))
	if refillAmount > 0 {
		b.tokens += refillAmount
		if b.tokens > max {
			b.tokens = max
		}
		b.lastRefill = now
	}
	if b.lastRefill.IsZero() {
		b.lastRefill = now
	}
}

func (r *RateLimiter) AllowIP(ip string) bool {
	if !r.cfg.Enabled {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.ipMap[ip]
	if !ok {
		b = &bucket{tokens: r.cfg.PerIP, lastRefill: time.Now()}
		r.ipMap[ip] = b
	}
	r.refill(b, r.cfg.PerIP)
	if b.tokens > 0 {
		b.tokens--
		return true
	}
	return false
}

func (r *RateLimiter) AllowUser(userID string) bool {
	if !r.cfg.Enabled {
		return true
	}
	if userID == "" {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.userMap[userID]
	if !ok {
		b = &bucket{tokens: r.cfg.PerUser, lastRefill: time.Now()}
		r.userMap[userID] = b
	}
	r.refill(b, r.cfg.PerUser)
	if b.tokens > 0 {
		b.tokens--
		return true
	}
	return false
}

func (r *RateLimiter) Allow(ip, userID string) bool {
	return r.AllowIP(ip) && r.AllowUser(userID)
}

func (r *RateLimiter) Cleanup() {
	r.mu.Lock()
	defer r.mu.Unlock()
	cutoff := time.Now().Add(-2 * r.cfg.Window)
	for k, b := range r.ipMap {
		if b.lastRefill.Before(cutoff) {
			delete(r.ipMap, k)
		}
	}
	for k, b := range r.userMap {
		if b.lastRefill.Before(cutoff) {
			delete(r.userMap, k)
		}
	}
}

func (r *RateLimiter) StartCleanup() {
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for range t.C {
			r.Cleanup()
		}
	}()
}
