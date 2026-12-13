package main

import (
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimiterConcurrent(t *testing.T) {
	limiter := newRateLimiter(5, time.Minute)
	now := time.Now()
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			if _, wait := limiter.reserve("user1", now); wait == 0 {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if allowed.Load() != 5 {
		t.Fatal(allowed.Load())
	}
	if _, wait := limiter.reserve("user1", now.Add(22*time.Second)); wait != 38*time.Second {
		t.Fatal(wait)
	}
	refund, wait := limiter.reserve("user2", now)
	if wait != 0 {
		t.Fatal("unrelated key blocked")
	}
	refund()
	refund()
	if _, wait := limiter.reserve("user1", now.Add(time.Minute)); wait != 0 {
		t.Fatal("window not renewed")
	}
}

func TestLoginLimits(t *testing.T) {
	a, _, _, _ := testDashboard(t)
	a.loginByIdentity = newRateLimiter(2, time.Minute)
	a.loginByIP = newRateLimiter(3, 10*time.Minute)
	login := func(email, password string, code int) {
		r := dashboardRequest(a, "", "POST", "/api/login", `{"email":"`+email+`","password":"`+password+`"}`)
		if r.Code != code {
			t.Fatalf("%s: %d != %d", email, r.Code, code)
		}
		if code == 429 && r.Header().Get("Retry-After") == "" {
			t.Fatal("missing delay")
		}
	}
	login("admin@example.net", "bad", 401)
	login("admin@example.net", "long-test-password", 200)
	login(" ADMIN@example.net ", "bad", 429)
	login("another@example.net", "bad", 401)
	login("another@example.net", "bad", 401)
	login("third@example.net", "bad", 429)
}

func TestTrustedClientIP(t *testing.T) {
	a := &dashboard{httpsProxy: true}
	r := httptest.NewRequest("POST", "https://example.org/api/login", nil)
	r.RemoteAddr = "192.0.2.10:443"
	r.Header.Set("X-Forwarded-For", "192.0.2.4, 198.51.100.11, 192.0.2.9")
	if got := a.sourceIP(r); got != "192.0.2.10" {
		t.Fatal(got)
	}
	a.trustedProxies, _ = parseTrustedProxies("192.0.2.0/24")
	if got := a.sourceIP(r); got != "198.51.100.11" {
		t.Fatal(got)
	}
	if _, err := parseTrustedProxies("0.0.0.0/0"); err == nil {
		t.Fatal("all proxies trusted")
	}
}
