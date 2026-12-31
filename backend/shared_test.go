package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func sharedFixture(t *testing.T) (*dashboard, account, account, account, Session, string) {
	t.Helper()
	a, owner, other, admin := testDashboard(t)
	now := time.Now().UTC().Truncate(time.Second)
	token := strings.Repeat("a", 64)
	s := Session{
		Name: "cvpn-shared", Provider: "vultr", Region: "ams", IP: "192.0.2.1",
		OwnerID: admin.ID, Status: "profile-ready", ServerPublic: "test-server-key",
		Created: now, Expires: now.Add(time.Hour),
		Shared: sharedVPN{TokenHash: loginKey(token), RateMbps: defaultPeerMbps},
	}
	a.db.Sessions[s.Name] = s
	return a, owner, other, admin, s, token
}

func agentRequest(a *dashboard, s Session, token, applied string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "http://"+a.host+"/api/shared-agent/"+s.Name+"?applied="+applied, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	return w
}

func TestSharedVPNCapacityAndProfiles(t *testing.T) {
	a, _, _, admin, server, token := sharedFixture(t)
	base := "/api/sessions/" + server.Name
	if got := agentRequest(a, server, strings.Repeat("b", 64), "").Code; got != http.StatusNotFound {
		t.Fatalf("wrong agent token returned %d", got)
	}
	if got := agentRequest(a, server, token, "").Code; got != http.StatusOK {
		t.Fatalf("agent registration returned %d", got)
	}

	ids := make([]string, sharedCapacity+1)
	for index := range ids {
		id := fmt.Sprintf("client-%d", index)
		ids[index] = id
		a.db.Users[id] = account{ID: id, Email: id + "@example.net"}
		a.login[loginKey(id)] = loginSession{userID: id, expires: time.Now().Add(time.Hour)}
	}
	var requests sync.WaitGroup
	for _, id := range ids {
		requests.Go(func() {
			got := dashboardRequest(a, id, http.MethodPost, base+"/join", "{}").Code
			if got != http.StatusAccepted && got != http.StatusConflict {
				t.Errorf("unexpected join status %d", got)
			}
		})
	}
	requests.Wait()

	saved := a.db.Sessions[server.Name]
	var joined [sharedCapacity]string
	privateKeys := map[string]bool{}
	for index, peer := range saved.Shared.Peers {
		if peer.UserID == "" || peer.PrivateKey == "" || privateKeys[peer.PrivateKey] {
			t.Fatalf("slot %d lacked a distinct profile", index+1)
		}
		joined[index] = peer.UserID
		privateKeys[peer.PrivateKey] = true
	}

	again := dashboardRequest(a, joined[0], http.MethodPost, base+"/join", "{}")
	if again.Code != http.StatusAccepted || a.db.Sessions[server.Name] != saved {
		t.Fatal("retry allocated a second profile")
	}
	if got := dashboardRequest(a, joined[0], http.MethodGet, base+"/config", "").Code; got != http.StatusConflict {
		t.Fatalf("profile was exposed before agent reconciliation: %d", got)
	}
	_, revision := a.desiredPeers(saved)
	agent := agentRequest(a, server, token, revision)
	for index, peer := range saved.Shared.Peers {
		if strings.Contains(agent.Body.String(), peer.PrivateKey) {
			t.Fatal("agent received a client private key")
		}
		profile := dashboardRequest(a, joined[index], http.MethodGet, base+"/config", "")
		if profile.Code != http.StatusOK || !strings.Contains(profile.Body.String(), peer.PrivateKey) ||
			!strings.Contains(profile.Body.String(), fmt.Sprintf("10.77.0.%d/32", index+2)) {
			t.Fatalf("wrong profile for slot %d", index+1)
		}
	}
	if got := dashboardRequest(a, admin.ID, http.MethodGet, base+"/config", "").Code; got != http.StatusNotFound {
		t.Fatalf("server owner without a slot received a profile: %d", got)
	}

	var views []sessionView
	adminList := dashboardRequest(a, admin.ID, http.MethodGet, "/api/sessions?shared=1", "")
	if err := json.Unmarshal(adminList.Body.Bytes(), &views); err != nil || len(views) != 1 ||
		views[0].Shared == nil || views[0].Shared.Used != sharedCapacity || len(views[0].Shared.Peers) != sharedCapacity {
		t.Fatalf("admin did not receive capacity and slots: %v", err)
	}
	clientList := dashboardRequest(a, joined[0], http.MethodGet, "/api/sessions?shared=1", "")
	if strings.Contains(clientList.Body.String(), a.db.Users[joined[1]].Email) {
		t.Fatal("client received another user's identity")
	}
	legacyList := dashboardRequest(a, joined[0], http.MethodGet, "/api/sessions", "")
	if strings.TrimSpace(legacyList.Body.String()) != "[]" {
		t.Fatal("legacy clients received an unsupported shared row")
	}

	restarted, err := openStore(a.dir, a.host, true, false)
	if err != nil || restarted.db.Sessions[server.Name] != saved {
		t.Fatalf("shared slots or their expiry were lost on restart: %v", err)
	}
}

func TestSharedAssignmentRevocationAndSlotReuse(t *testing.T) {
	a, owner, other, admin, server, token := sharedFixture(t)
	agentRequest(a, server, token, "")
	base := "/api/sessions/" + server.Name
	assign := fmt.Sprintf(`{"email":%q}`, owner.Email)
	if got := dashboardRequest(a, other.ID, http.MethodPost, base+"/join", assign).Code; got != http.StatusForbidden {
		t.Fatalf("regular account could assign another user: %d", got)
	}
	if got := dashboardRequest(a, admin.ID, http.MethodPost, base+"/join", assign).Code; got != http.StatusAccepted {
		t.Fatalf("admin assignment failed: %d", got)
	}
	first := a.db.Sessions[server.Name].Shared.Peers[0]
	ref := fmt.Sprintf(`{"ref":%q}`, loginKey(first.PublicKey))
	if got := dashboardRequest(a, other.ID, http.MethodDelete, base+"/peers/1", ref).Code; got != http.StatusNotFound {
		t.Fatalf("regular account could revoke a different user: %d", got)
	}
	if got := dashboardRequest(a, admin.ID, http.MethodPatch, "/api/admin/users/"+owner.ID, `{"disabled":true}`).Code; got != http.StatusOK {
		t.Fatalf("account disable failed: %d", got)
	}
	if got := dashboardRequest(a, other.ID, http.MethodPost, base+"/join", "{}").Code; got != http.StatusAccepted {
		t.Fatalf("revoked slot was not available: %d", got)
	}
	if got := dashboardRequest(a, admin.ID, http.MethodDelete, base+"/peers/1", ref).Code; got != http.StatusPreconditionFailed {
		t.Fatalf("stale revocation affected reused slot: %d", got)
	}
	if response := agentRequest(a, server, token, ""); strings.Contains(response.Body.String(), first.PublicKey) {
		t.Fatal("revoked peer appeared in desired configuration")
	}
	second := a.db.Sessions[server.Name].Shared.Peers[0]
	ref = fmt.Sprintf(`{"ref":%q}`, loginKey(second.PublicKey))
	if got := dashboardRequest(a, other.ID, http.MethodDelete, base+"/peers/1", ref).Code; got != http.StatusNoContent {
		t.Fatalf("client could not release its own slot: %d", got)
	}
	server.Expires = time.Now().Add(-time.Second)
	a.db.Sessions[server.Name] = server
	if got := agentRequest(a, server, token, "").Code; got != http.StatusGone {
		t.Fatalf("expired VPN remains available to its agent: %d", got)
	}
}

func TestPublicVPNReleasesAndReusesLastSlot(t *testing.T) {
	a, owner, other, _, server, token := sharedFixture(t)
	server.Shared.PublicSlots = publicCapacity
	server.Shared.RateMbps = 8.5
	for slot := 0; slot < publicCapacity-1; slot++ {
		id := fmt.Sprintf("public-%d", slot)
		a.db.Users[id] = account{ID: id, Email: id + "@example.net"}
		server.Shared.PublicPeers[slot] = sharedPeer{UserID: id, PublicKey: id}
	}
	a.db.Sessions[server.Name] = server
	report := func(revision, expiredKey string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"expired":[%q]}`, expiredKey)
		r := httptest.NewRequest(http.MethodPost, "http://"+a.host+"/api/shared-agent/"+server.Name+"?applied="+revision, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w
	}
	if got := report("", "").Code; got != http.StatusOK {
		t.Fatalf("public agent registration returned %d", got)
	}
	base := "/api/sessions/" + server.Name
	if got := dashboardRequest(a, owner.ID, http.MethodPost, base+"/join", "{}").Code; got != http.StatusAccepted {
		t.Fatalf("join of last available slot returned %d", got)
	}
	if got := dashboardRequest(a, other.ID, http.MethodPost, base+"/join", "{}").Code; got != http.StatusConflict {
		t.Fatalf("full VPN accepted an additional client: %d", got)
	}
	saved := a.db.Sessions[server.Name]
	peer := saved.Shared.PublicPeers[publicCapacity-1]
	_, revision := a.desiredPeers(saved)
	if got := report(revision, "").Code; got != http.StatusOK {
		t.Fatalf("applying peer list returned %d", got)
	}
	if got := dashboardRequest(a, owner.ID, http.MethodGet, base+"/config", ""); got.Code != http.StatusOK ||
		!strings.Contains(got.Body.String(), "10.77.0.101/32") {
		t.Fatalf("last public slot did not receive its profile: %d", got.Code)
	}
	if got := report(revision, peer.PublicKey); got.Code != http.StatusOK || strings.Contains(got.Body.String(), peer.PublicKey) {
		t.Fatalf("expired peer remained in the agent's desired list: %d", got.Code)
	}
	if got := dashboardRequest(a, owner.ID, http.MethodGet, base+"/config", "").Code; got != http.StatusNotFound {
		t.Fatalf("expired client could still fetch its profile: %d", got)
	}
	if got := dashboardRequest(a, other.ID, http.MethodPost, base+"/join", "{}").Code; got != http.StatusAccepted {
		t.Fatalf("the next client could not claim the expired slot: %d", got)
	}
	if got := report(revision, peer.PublicKey).Code; got != http.StatusOK {
		t.Fatalf("retry of an old agent report failed: %d", got)
	}
	replacement := a.db.Sessions[server.Name].Shared.PublicPeers[publicCapacity-1]
	if replacement.UserID != other.ID || replacement.PublicKey == peer.PublicKey {
		t.Fatal("reuse failed to issue a fresh key or an old report affected the replacement")
	}
	ref := fmt.Sprintf(`{"ref":%q}`, loginKey(replacement.PublicKey))
	if got := dashboardRequest(a, other.ID, http.MethodDelete, base+"/peers/100", ref).Code; got != http.StatusNoContent {
		t.Fatalf("explicit disconnect returned %d", got)
	}
}

func TestSharedVPNRetriesIPAndWaitsForAgent(t *testing.T) {
	a, owner, _, admin, server, token := sharedFixture(t)
	server.ID, server.IP, server.Status = "delayed-id", "", "error"
	a.db.Sessions[server.Name] = server
	t.Setenv("VULTR_API_KEY", "test-token")
	oldClient := client
	t.Cleanup(func() { client = oldClient })
	attempts := 0
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/instances/delayed-id" {
			return nil, fmt.Errorf("unexpected provider request: %s %s", r.Method, r.URL.Path)
		}
		attempts++
		if attempts == 1 {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
			`{"instance":{"main_ip":"192.0.2.31"}}`))}, nil
	})}

	check := func() Session {
		t.Helper()
		a.checkSessions(time.Now())
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			a.mu.Lock()
			running := a.jobs[server.Name] != ""
			current := a.db.Sessions[server.Name]
			a.mu.Unlock()
			if !running {
				return current
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("provider check did not finish")
		return Session{}
	}
	if current := check(); current.Status != "creating" || current.IP != "" {
		t.Fatalf("transient provider failure stopped the retry: %s, %q", current.Status, current.IP)
	}
	server = check()
	if server.Status != "profile-ready" || server.IP != "192.0.2.31" || a.sharedReady(server, time.Now()) {
		t.Fatal("an assigned IP must still wait for the WireGuard agent")
	}
	path := "/api/sessions/" + server.Name + "/diagnostic"
	if got := dashboardRequest(a, owner.ID, http.MethodGet, path, "").Code; got != http.StatusForbidden {
		t.Fatalf("diagnostic was available to a regular client: %d", got)
	}
	response := dashboardRequest(a, admin.ID, http.MethodGet, path, "")
	var diagnostic map[string]bool
	if err := json.Unmarshal(response.Body.Bytes(), &diagnostic); err != nil ||
		!diagnostic["provider_ip_available"] || diagnostic["agent_ready"] {
		t.Fatalf("diagnostic did not distinguish provider IP from agent readiness: %v", err)
	}
	agentRequest(a, server, token, "")
	if !a.sharedReady(server, time.Now()) {
		t.Fatal("a late agent should make the VPS available without another provider creation")
	}
}

func TestPublicLimitsRequireAdminAndAgentConfirmation(t *testing.T) {
	a, owner, _, admin, server, token := sharedFixture(t)
	server.Shared.PublicSlots = 10
	server.Shared.PublicPeers[7] = sharedPeer{UserID: owner.ID, PublicKey: "existing"}
	a.db.Sessions[server.Name] = server
	path := "/api/sessions/" + server.Name + "/limits"
	report := func(body string) string {
		r := httptest.NewRequest(http.MethodPost, "http://"+a.host+"/api/shared-agent/"+server.Name, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatal(w.Code)
		}
		return a.sharedView(a.db.Sessions[server.Name], admin).LimitsStatus
	}
	const next = `{"public_slots":20,"rate_mbps":42.5}`
	if report("{}") != "upgrade" {
		t.Fatal("old agent should require upgrade")
	}
	if got := dashboardRequest(a, admin.ID, http.MethodPatch, path, next).Code; got != http.StatusConflict {
		t.Fatal(got)
	}
	if report(`{"limits":{"public_slots":10,"rate_mbps":10}}`) != "applied" {
		t.Fatal("expected current limits")
	}
	if got := dashboardRequest(a, owner.ID, http.MethodPatch, path, next).Code; got != http.StatusForbidden {
		t.Fatal(got)
	}
	if got := dashboardRequest(a, admin.ID, http.MethodPatch, path, `{"public_slots":7,"rate_mbps":10}`).Code; got != http.StatusConflict {
		t.Fatal(got)
	}
	if got := dashboardRequest(a, admin.ID, http.MethodPatch, path, next).Code; got != http.StatusNoContent {
		t.Fatal(got)
	}
	if report(`{"limits":{"public_slots":10,"rate_mbps":10}}`) != "pending" {
		t.Fatal("limits not yet acknowledged")
	}
	if report(`{"limits":`+next+`}`) != "applied" || a.db.Sessions[server.Name].Shared.PublicPeers[7].UserID != owner.ID {
		t.Fatal("limits or peer lost")
	}
}
