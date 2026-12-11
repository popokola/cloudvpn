package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLinodeCreationAndExpiry(t *testing.T) {
	a, owner, _, _ := testDashboard(t)
	t.Setenv("LINODE_TOKEN", "test-token")
	t.Setenv("LINODE_PLAN", "g6-nanode-1")
	old := client
	oldQueue := linodeRequests
	oldCatalog := linodeCatalog
	linodeCatalog = &linodeCatalogCache{}
	linodeRequests = &linodeQueue{changed: make(chan struct{})}
	defer func() {
		client = old
		linodeRequests = oldQueue
		linodeCatalog = oldCatalog
	}()
	var createAttempts int
	var firstCreate time.Time
	var catalogRequests int
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.linode.com" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected Linode request: %s %s", r.Method, r.URL)
		}
		body := "{}"
		code := http.StatusOK
		headers := make(http.Header)
		switch r.Method + " " + r.URL.Path {
		case "GET /v4/regions":
			catalogRequests++
			if r.URL.Query().Get("page") == "1" {
				body = `{"pages":2,"data":[
					{"id":"fr-par","country":"fr","label":"Paris, FR","site_type":"core","status":"ok","capabilities":["Linodes","Metadata"]},
					{"id":"us-iad","country":"us","label":"Washington, DC","site_type":"core","status":"ok","capabilities":["Linodes","Metadata"]}
				]}`
			} else {
				body = `{"pages":2,"data":[
					{"id":"us-iad-2","country":"us","label":"Washington 2, DC","site_type":"core","status":"ok","capabilities":["Linodes","Metadata"]},
					{"id":"us-lax","country":"us","label":"Los Angeles, CA","site_type":"core","status":"ok","capabilities":["Linodes"]},
					{"id":"gb-lon","country":"gb","label":"London 2, UK","site_type":"core","status":"ok","capabilities":["Linodes","Metadata"]}
				]}`
			}
		case "GET /v4/regions/availability":
			catalogRequests++
			if r.Header.Get("X-Filter") != `{"plan":"g6-nanode-1"}` {
				t.Error("catalog request must filter availability by plan")
			}
			body = `{"pages":1,"data":[
				{"region":"fr-par","plan":"g6-nanode-1","available":true},
				{"region":"us-iad","plan":"g6-nanode-1","available":true},
				{"region":"us-iad-2","plan":"g6-nanode-1","available":true},
				{"region":"us-lax","plan":"g6-nanode-1","available":true},
				{"region":"gb-lon","plan":"g6-nanode-1","available":false}
			]}`
		case "GET /v4/linode/types/g6-nanode-1":
			catalogRequests++
			body = `{"price":{"hourly":0.0075},"region_prices":[{"id":"us-iad-2","hourly":0.006}]}`
		case "POST /v4/linode/instances":
			var payload struct {
				Label, Region, Type, Image string
				Booted                     bool
				Metadata                   struct {
					UserData string `json:"user_data"`
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			userData, err := base64.StdEncoding.DecodeString(payload.Metadata.UserData)
			if err != nil || !strings.Contains(string(userData), "wireguard") || !validSessionName(payload.Label) ||
				payload.Region != "us-iad-2" || payload.Type != "g6-nanode-1" || payload.Image != "linode/ubuntu24.04" || !payload.Booted {
				t.Error("invalid Linode provisioning payload")
			}
			createAttempts++
			if createAttempts == 1 {
				firstCreate = time.Now()
				code = http.StatusTooManyRequests
				headers.Set("Retry-After", "1")
			} else {
				if time.Since(firstCreate) < time.Second {
					t.Error("creation retried before Retry-After")
				}
				body = `{"id":42}`
			}
		case "GET /v4/linode/instances/42":
			body = `{"status":"running","ipv4":["192.0.2.1"]}`
		case "DELETE /v4/linode/instances/42":
			code = http.StatusTooManyRequests
			headers.Set("Retry-After", "9")
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: code, Header: headers, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	for range 2 {
		response := dashboardRequest(a, owner.ID, "GET", "/api/linode/locations", "")
		var locations []Location
		if err := json.Unmarshal(response.Body.Bytes(), &locations); response.Code != http.StatusOK || err != nil {
			t.Fatalf("locations HTTP %d: %s (%v)", response.Code, response.Body, err)
		}
		if len(locations) != 2 || locations[0].Name != "Paris" || locations[0].HourlyUSD != 0.0075 ||
			locations[1].Name != "Washington DC" || locations[1].Region != "us-iad-2" || locations[1].HourlyUSD != 0.006 {
			t.Fatalf("unexpected grouped destinations: %+v", locations)
		}
	}
	w := dashboardRequest(a, owner.ID, "POST", "/api/sessions", `{"location":"linode-us-washington-dc","hours":1}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("create HTTP %d: %s", w.Code, w.Body)
	}
	session := waitForLinodeSession(t, a, "profile-ready")
	if catalogRequests != 4 || destination(session) != "Washington DC" || createAttempts != 2 || session.ID != "42" || session.IP != "192.0.2.1" ||
		session.Expires.Sub(session.Created) != 59*time.Minute {
		t.Fatalf("unexpected Linode session: %s, expiry after %s", session.Status, session.Expires.Sub(session.Created))
	}
	if next := a.checkSessions(session.Expires.Add(-time.Second)); !next.Equal(session.Expires) {
		t.Fatalf("scheduler wakes at %s instead of %s", next, session.Expires)
	}
	a.checkSessions(session.Expires)
	retry := waitForLinodeSession(t, a, "cleanup-error")
	if retry.DeleteBy == "" || time.Until(retry.CheckAfter) < 7*time.Second {
		t.Fatalf("cleanup retry did not retain Retry-After: %s", retry.CheckAfter)
	}
}

func waitForLinodeSession(t *testing.T, a *dashboard, status string) Session {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		for name, session := range a.db.Sessions {
			if session.Status == status && a.jobs[name] == "" {
				a.mu.Unlock()
				return session
			}
		}
		a.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("session did not reach %s", status)
	return Session{}
}

func TestLinodeQueuePrioritizesDeletion(t *testing.T) {
	q := linodeQueue{changed: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := q.acquire(ctx, linodeStandard, false); err != nil {
		t.Fatal(err)
	}
	order := make(chan linodeBucket, 2)
	enqueue := func(bucket linodeBucket, priority bool, index int) {
		t.Helper()
		go func() {
			if q.acquire(ctx, bucket, priority) == nil {
				order <- bucket
				q.release(bucket, nil)
			}
		}()
		for ctx.Err() == nil {
			q.mu.Lock()
			pending := q.pending[index].Len()
			q.mu.Unlock()
			if pending == 1 {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("request did not enter the queue")
	}
	enqueue(linodeCreate, false, 1)
	enqueue(linodeStandard, true, 0)
	q.release(linodeStandard, nil)
	for _, want := range []linodeBucket{linodeStandard, linodeCreate} {
		select {
		case got := <-order:
			if got != want {
				t.Fatalf("first eligible request was %v, wanted %v", got, want)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestLinodeCatalogKeepsLastSnapshotDuringRateLimit(t *testing.T) {
	t.Setenv("LINODE_TOKEN", "test-token")
	oldClient, oldQueue := client, linodeRequests
	defer func() { client, linodeRequests = oldClient, oldQueue }()
	linodeRequests = &linodeQueue{changed: make(chan struct{})}
	calls := 0
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"120"}}, Body: http.NoBody}, nil
	})}
	snapshot := &linodeCatalogSnapshot{}
	cache := linodeCatalogCache{snapshot: snapshot, fetchedAt: time.Now().Add(-11 * time.Minute), plan: linodePlan()}
	for range 2 {
		result, err := cache.get()
		if err != nil || result != snapshot {
			t.Fatalf("last snapshot unavailable: %v", err)
		}
	}
	if calls != 1 || time.Until(cache.retryAt) < 119*time.Second {
		t.Fatalf("unexpected catalog retry schedule: %d calls, retry at %s", calls, cache.retryAt)
	}
	cache.fetchedAt = time.Now().Add(-time.Hour)
	if result, err := cache.get(); result != nil || err == nil || calls != 1 {
		t.Fatalf("expired catalog reused during cooldown: %v", err)
	}
}
