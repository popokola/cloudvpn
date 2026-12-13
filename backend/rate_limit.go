package main

import (
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Each operation gets its own limiter. Callers choose a key (IP, account ID,
// etc.) and may refund one reservation without clearing concurrent attempts.
type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string]*rateWindow
	cleanup time.Time
}
type rateWindow struct {
	used int
	end  time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{limit: limit, window: window, entries: make(map[string]*rateWindow)}
}
func (l *rateLimiter) reserve(key string, now time.Time) (refund func(), wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.cleanup) {
		for k, v := range l.entries {
			if !now.Before(v.end) {
				delete(l.entries, k)
			}
		}
		l.cleanup = now.Add(time.Minute)
	}
	bucket := l.entries[key]
	if bucket == nil || !now.Before(bucket.end) {
		bucket = &rateWindow{end: now.Add(l.window)}
		l.entries[key] = bucket
	}
	if bucket.used >= l.limit {
		return nil, bucket.end.Sub(now)
	}
	bucket.used++
	return sync.OnceFunc(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		bucket.used--
		if bucket.used == 0 && l.entries[key] == bucket {
			delete(l.entries, key)
		}
	}), 0
}

func (l *rateLimiter) allow(w http.ResponseWriter, key string) (func(), bool) {
	refund, wait := l.reserve(key, time.Now())
	if wait == 0 {
		return refund, true
	}
	secs := int((wait + time.Second - 1) / time.Second)
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	http.Error(w, fmt.Sprintf("Trop de tentatives. Réessaie dans %d s.", secs), http.StatusTooManyRequests)
	return nil, false
}

func parseTrustedProxies(value string) ([]netip.Prefix, error) {
	var result []netip.Prefix
	for _, s := range strings.Split(value, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(s)
		if err != nil || prefix.Bits() == 0 {
			return nil, fmt.Errorf("réseau proxy invalide %q", s)
		}
		result = append(result, prefix)
	}
	return result, nil
}

func (a *dashboard) trustedProxy(ip netip.Addr) bool {
	for _, p := range a.trustedProxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (a *dashboard) sourceIP(r *http.Request) string {
	if a.trustFly {
		if ip, err := netip.ParseAddr(r.Header.Get("Fly-Client-IP")); err == nil {
			return ip.Unmap().String()
		}
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	ip := peer.Addr().Unmap()
	if a.httpsProxy && a.trustedProxy(ip) {
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for i := len(hops) - 1; i >= 0 && a.trustedProxy(ip); i-- {
			next, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
			if err != nil || next.Zone() != "" {
				break
			}
			ip = next.Unmap()
		}
	}
	return ip.String()
}
