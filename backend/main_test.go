package main

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestKeys(t *testing.T) {
	p, u, e := keys()
	if e != nil {
		t.Fatal(e)
	}
	b, e := base64.StdEncoding.DecodeString(p)
	if e != nil {
		t.Fatal(e)
	}
	k, e := ecdh.X25519().NewPrivateKey(b)
	if e != nil || base64.StdEncoding.EncodeToString(k.PublicKey().Bytes()) != u {
		t.Fatal("key mismatch")
	}
}
func TestConfig(t *testing.T) {
	s := &Session{IP: "192.0.2.1", ClientPrivate: "private", ServerPublic: "public"}
	c := config(s)
	for _, v := range []string{"Endpoint = 192.0.2.1:51820", "AllowedIPs = 0.0.0.0/0, ::/0", "PrivateKey = private"} {
		if !strings.Contains(c, v) {
			t.Fatal(v)
		}
	}
}

func TestDurationAndPing(t *testing.T) {
	for _, h := range []int64{1, 4, 24, 720, 768} {
		if !validHours(h, true) || validHours(h, false) != (h <= 4) {
			t.Fatalf("unexpected duration limits for %d", h)
		}
	}
	for _, h := range []int64{-1, 0, 769, 9223372036854775807} {
		if validHours(h, true) || validHours(h, false) {
			t.Fatalf("accepted duration %d", h)
		}
	}
	if parsePing("rtt min/avg/max/mdev = 12.0/15.5/19.0/2.0 ms") != 15.5 {
		t.Fatal("ping parser")
	}
}

func TestOpenMacPreparesWireGuardImport(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	a, owner, _, _ := testDashboard(t)
	dir := a.dir
	session := Session{Name: "cvpn-test", OwnerID: owner.ID, Region: "ewr", Provider: "vultr", Status: "profile-ready", IP: "192.0.2.1", Expires: time.Now().Add(time.Hour)}
	a.db.Sessions[session.Name] = session
	t.Setenv("PATH", dir)
	open := "#!/bin/sh\n[ \"$#\" -eq 2 ] && [ \"$1\" = '-b' ] && [ \"$2\" = com.wireguard.macos ] && [ -s \"${0%/*}/profiles/cvpn-test/cloudvpn-new-york.conf\" ]\n"
	if err := os.WriteFile(filepath.Join(dir, "open"), []byte(open), 0700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n[ \"$#\" -eq 3 ] && [ \"$1\" = '-e' ] && [ -f \"$3\" ]\n"
	scriptPath := filepath.Join(dir, "osascript")
	if err := os.WriteFile(scriptPath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	profilePath := filepath.Join(dir, "profiles", session.Name, "cloudvpn-new-york.conf")
	for _, wantPrepared := range []bool{true, false} {
		if !wantPrepared {
			if err := os.Remove(scriptPath); err != nil {
				t.Fatal(err)
			}
		}
		w := dashboardRequest(a, owner.ID, http.MethodPost, "/api/sessions/cvpn-test/open-mac", "")
		if w.Code != http.StatusOK {
			t.Fatalf("got %d: %s", w.Code, w.Body)
		}
		var result struct {
			Prepared bool
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Prepared != wantPrepared {
			t.Fatalf("unexpected import response: %+v", result)
		}
	}
	info, err := os.Stat(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected profile permissions: %o", info.Mode().Perm())
	}
	data, err := os.ReadFile(profilePath)
	if err != nil || string(data) != config(&session) {
		t.Fatalf("expected the current WireGuard profile: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestStopVultrWithoutID(t *testing.T) {
	const instance = `{"id":"vm-id","label":"cvpn-test","region":"par"}`
	for _, tc := range []struct {
		name        string
		pages       []string
		status      int
		deleteCode  int
		wantBlocked bool
	}{
		{"recover on second page", []string{
			`{"instances":[{"id":"other","label":"cvpn-test-old","region":"par"}],"meta":{"links":{"next":"next+page"}}}`,
			`{"instances":[` + instance + `]}`,
		}, 200, 204, false},
		{"already absent", []string{`{"instances":[]}`}, 200, 0, false},
		{"ambiguous", []string{`{"instances":[` + instance + `,{"id":"duplicate","label":"cvpn-test","region":"par"}]}`}, 200, 0, true},
		{"lookup failure", []string{`{"error":"unavailable"}`}, 503, 0, true},
		{"invalid response", []string{`{}`}, 200, 0, true},
		{"delete failure", []string{`{"instances":[` + instance + `]}`}, 200, 503, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldClient := client
			t.Cleanup(func() { client = oldClient })
			t.Setenv("VULTR_API_KEY", "test-token")
			a, owner, _, _ := testDashboard(t)
			session := Session{Name: "cvpn-test", Provider: "vultr", Region: "par", Status: "cleanup-error", OwnerID: owner.ID}
			a.db.Sessions[session.Name] = session
			requests, deletes := 0, 0
			client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				response := &http.Response{StatusCode: tc.status}
				switch r.Method {
				case http.MethodGet:
					if requests >= len(tc.pages) {
						t.Fatalf("unexpected lookup %s", r.URL)
					}
					query := r.URL.Query()
					if r.URL.Path != "/v2/instances" || query.Get("label") != "cvpn-test" || query.Get("region") != "par" {
						t.Fatalf("unexpected lookup %s", r.URL)
					}
					if requests == 1 && query.Get("cursor") != "next+page" {
						t.Fatalf("unexpected cursor %q", query.Get("cursor"))
					}
					response.Body = io.NopCloser(strings.NewReader(tc.pages[requests]))
					requests++
				case http.MethodDelete:
					if tc.deleteCode == 0 || r.URL.Path != "/v2/instances/vm-id" {
						t.Fatalf("unexpected deletion %s", r.URL)
					}
					deletes++
					response.StatusCode = tc.deleteCode
					response.Body = io.NopCloser(strings.NewReader(""))
				default:
					t.Fatalf("unexpected method %s", r.Method)
				}
				return response, nil
			})}

			a.cleanSession(session, owner.Email)

			if requests != len(tc.pages) || (deletes == 1) != (tc.deleteCode != 0) {
				t.Fatalf("got %d lookups and %d deletes", requests, deletes)
			}
			data, err := os.ReadFile(filepath.Join(a.dir, "dashboard.json"))
			if err != nil {
				t.Fatal(err)
			}
			var saved store
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			remaining, exists := saved.Sessions[session.Name]
			if tc.wantBlocked {
				if !exists || remaining.Status != "cleanup-error" {
					t.Fatal("cleanup failure should keep the session blocked")
				}
				if tc.deleteCode == 503 && remaining.ID != "vm-id" {
					t.Fatal("cleanup retry should keep the recovered ID")
				}
			} else if exists {
				t.Fatal("completed cleanup should allow a new session")
			}
		})
	}
}

func TestRestartExpiresPersistedSessions(t *testing.T) {
	t.Setenv("VULTR_API_KEY", "test-token")
	a, owner, _, _ := testDashboard(t)
	now := time.Now().UTC().Truncate(time.Second)
	expired := Session{
		Name: "cvpn-expired", ID: "expired-id", OwnerID: owner.ID, Provider: "vultr",
		Status: "profile-ready", Created: now.Add(-2 * time.Hour), Expires: now.Add(-time.Hour),
	}
	active := Session{
		Name: "cvpn-active", ID: "active-id", OwnerID: owner.ID, Provider: "vultr",
		Status: "profile-ready", Created: now.Add(-time.Hour), Expires: now.Add(time.Hour),
	}
	a.db.Sessions[expired.Name], a.db.Sessions[active.Name] = expired, active
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	restarted, err := openStore(a.dir, a.host, true, false)
	if err != nil {
		t.Fatal(err)
	}
	persisted := restarted.db.Sessions[expired.Name]
	if !persisted.Created.Equal(expired.Created) || !persisted.Expires.Equal(expired.Expires) {
		t.Fatalf("timestamps lost on restart: %+v", persisted)
	}

	oldClient := client
	t.Cleanup(func() { client = oldClient })
	requested := make(chan string, 2)
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requested <- r.Method + " " + r.URL.Path
		onDisk, err := openStore(a.dir, a.host, true, false)
		if err != nil {
			t.Error(err)
			return nil, err
		}
		pending := onDisk.db.Sessions[expired.Name]
		if pending.Status != "deleting" || pending.DeleteBy != "Expiration automatique" {
			t.Errorf("deletion intent was not persisted before calling the provider: %s", pending.Status)
		}
		// The provider may already have deleted the VPS before a previous crash.
		return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
	})}

	restarted.checkSessions(now)
	deadline := time.Now().Add(2 * time.Second)
	for {
		restarted.mu.Lock()
		running := len(restarted.jobs) != 0
		restarted.mu.Unlock()
		if !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("expiration job did not finish")
		}
		time.Sleep(time.Millisecond)
	}

	close(requested)
	if got := <-requested; got != "DELETE /v2/instances/expired-id" {
		t.Fatalf("unexpected provider request: %q", got)
	}
	if got, extra := <-requested; extra {
		t.Fatalf("unexpected extra request: %q", got)
	}
	final, err := openStore(a.dir, a.host, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := final.db.Sessions[expired.Name]; exists {
		t.Fatal("expired session persisted after confirmed deletion")
	}
	if _, exists := final.db.Sessions[active.Name]; !exists {
		t.Fatal("active session was removed before its deadline")
	}
}
