package api

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type rateBucket struct {
	tokens   float64
	lastSeen time.Time
}

// ipRateLimiter is a bounded per-key token bucket limiter with lazy cleanup.
type ipRateLimiter struct {
	mu          sync.Mutex
	buckets     map[string]*rateBucket
	refillPerMs float64
	burst       float64
	lastCleanup time.Time
}

func newRateLimiter(perMinute float64, burst int) *ipRateLimiter {
	if burst < 1 {
		burst = 1
	}
	return &ipRateLimiter{
		buckets:     make(map[string]*rateBucket),
		refillPerMs: perMinute / 60000.0,
		burst:       float64(burst),
		lastCleanup: time.Now(),
	}
}

func (l *ipRateLimiter) allow(key string) bool {
	if key == "" {
		key = "unknown"
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) > 2048 || now.Sub(l.lastCleanup) > 5*time.Minute {
		cutoff := now.Add(-10 * time.Minute)
		for k, b := range l.buckets {
			if b.lastSeen.Before(cutoff) {
				delete(l.buckets, k)
			}
		}
		l.lastCleanup = now
	}

	b, ok := l.buckets[key]
	if !ok {
		l.buckets[key] = &rateBucket{tokens: l.burst - 1, lastSeen: now}
		return true
	}
	elapsed := float64(now.Sub(b.lastSeen).Milliseconds())
	if elapsed > 0 {
		b.tokens += elapsed * l.refillPerMs
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
	}
	b.lastSeen = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func clientIPKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func isLoopbackRequest(r *http.Request) bool {
	ipStr := clientIPKey(r)
	ip := net.ParseIP(ipStr)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) limitByIP(l *ipRateLimiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if l != nil && !l.allow(clientIPKey(r)) {
			http.Error(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
			return
		}
		next(w, r)
	}
}
