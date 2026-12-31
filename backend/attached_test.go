package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAttachmentEnrollmentAndDetachment(t *testing.T) {
	t.Run("local", func(t *testing.T) { testAttachmentEnrollmentAndDetachment(t, false) })
	t.Run("Turso avec redémarrage", func(t *testing.T) { testAttachmentEnrollmentAndDetachment(t, true) })
}

func testAttachmentEnrollmentAndDetachment(t *testing.T, useTurso bool) {
	t.Helper()
	a, owner, _, admin := testDashboard(t)
	a.agentOrigin = "https://" + a.host
	if useTurso {
		a.turso = &tursoStore{client: localTurso(t)}
		if _, _, err := a.turso.load(); err != nil {
			t.Fatal(err)
		}
	}
	const input = `{"label":"VPS externe","ip":"192.0.2.15","port":51821,"public_slots":100,"rate_mbps":8.5}`
	if got := dashboardRequest(a, owner.ID, http.MethodPost, "/api/attachments", input).Code; got != http.StatusForbidden {
		t.Fatalf("standard account could register a VPS: %d", got)
	}
	created := dashboardRequest(a, admin.ID, http.MethodPost, "/api/attachments", input)
	if created.Code != http.StatusOK {
		t.Fatalf("registration returned %d: %s", created.Code, created.Body.String())
	}
	var command struct {
		Command string
		Expires time.Time
	}
	if err := json.Unmarshal(created.Body.Bytes(), &command); err != nil {
		t.Fatal(err)
	}
	token := regexp.MustCompile("[0-9a-f]{64}").FindString(command.Command)
	if token == "" || time.Until(command.Expires) <= 0 || time.Until(command.Expires) > enrollmentLifetime {
		t.Fatal("command lacked a token or valid expiration")
	}
	var pending Session
	for _, s := range a.db.Sessions {
		pending = s
	}
	if pending.Shared.EnrollmentHash != loginKey(token) || pending.Shared.TokenHash != "" {
		t.Fatal("pending registration did not keep enrollment and agent credentials separate")
	}

	_, serverKey, err := keys()
	if err != nil {
		t.Fatal(err)
	}
	enroll := func(secret string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://"+a.host+"/api/attachments/"+pending.Name+"/enroll",
			strings.NewReader(fmt.Sprintf(`{"public_key":%q}`, serverKey)))
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w
	}
	if got := enroll(strings.Repeat("b", 64)).Code; got != http.StatusNotFound {
		t.Fatalf("wrong enrollment token accepted: %d", got)
	}
	expired := pending
	expired.Expires = time.Now().Add(-time.Second)
	a.db.Sessions[pending.Name] = expired
	if got := enroll(token).Code; got != http.StatusNotFound {
		t.Fatalf("expired enrollment token accepted: %d", got)
	}
	a.db.Sessions[pending.Name] = pending

	var successful, rejected *httptest.ResponseRecorder
	var first, second *httptest.ResponseRecorder
	var requests sync.WaitGroup
	requests.Go(func() { first = enroll(token) })
	requests.Go(func() { second = enroll(token) })
	requests.Wait()
	if first.Code == http.StatusOK {
		successful, rejected = first, second
	} else {
		successful, rejected = second, first
	}
	if successful.Code != http.StatusOK || rejected.Code != http.StatusNotFound {
		t.Fatalf("one-time enrollment returned %d and %d", first.Code, second.Code)
	}
	var response struct {
		Settings struct{ Token string }
	}
	if err := json.Unmarshal(successful.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if useTurso {
		restarted := &tursoStore{client: a.turso.client}
		snapshot, login, err := restarted.load()
		if err != nil {
			t.Fatal(err)
		}
		a.db, a.login, a.turso = snapshot, login, restarted
	}
	attached := a.db.Sessions[pending.Name]
	if attached.ServerPublic != serverKey {
		t.Fatal("enrollment did not preserve the server's WireGuard public key")
	}
	if attached.Shared.EnrollmentHash != "" ||
		attached.Shared.TokenHash != loginKey(response.Settings.Token) || response.Settings.Token == token {
		t.Fatal("enrollment did not consume the token and issue a distinct agent credential")
	}
	if attached.effectiveExpiry().Before(attached.Created.AddDate(0, 2, 0)) {
		t.Fatal("an attached host inherited the cloud provider lease limit")
	}

	syncAgent := func(revision string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://"+a.host+"/api/shared-agent/"+attached.Name+"?applied="+revision,
			strings.NewReader(`{"expired":[]}`))
		r.Header.Set("Authorization", "Bearer "+response.Settings.Token)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w
	}
	path := "/api/sessions/" + attached.Name
	if got := syncAgent("").Code; got != http.StatusOK {
		t.Fatalf("agent sync returned %d", got)
	}
	if got := dashboardRequest(a, owner.ID, http.MethodPost, path+"/join", "{}").Code; got != http.StatusAccepted {
		t.Fatalf("client join returned %d", got)
	}
	_, revision := a.desiredPeers(a.db.Sessions[attached.Name])
	syncAgent(revision)
	profile := dashboardRequest(a, owner.ID, http.MethodGet, path+"/config", "")
	if profile.Code != http.StatusOK || !strings.Contains(profile.Body.String(), "192.0.2.15:51821") ||
		!strings.Contains(profile.Body.String(), "10.78.0.2/32, fd78::2/128") {
		t.Fatalf("attached VPN did not issue a profile for its port and subnet: %d", profile.Code)
	}
	addressPath := "/api/attachments/" + attached.Name + "/address"
	const newAddress = `{"ip":"198.51.100.15"}`
	if got := dashboardRequest(a, owner.ID, http.MethodPatch, addressPath, newAddress).Code; got != http.StatusForbidden {
		t.Fatalf("member could change the attachment address: %d", got)
	}
	if got := dashboardRequest(a, admin.ID, http.MethodPatch, addressPath, `{"ip":"10.0.0.1"}`).Code; got != http.StatusBadRequest {
		t.Fatalf("private address accepted: %d", got)
	}
	if got := dashboardRequest(a, admin.ID, http.MethodPatch, addressPath, newAddress).Code; got != http.StatusNoContent {
		t.Fatalf("address update returned %d", got)
	}
	corrected := dashboardRequest(a, owner.ID, http.MethodGet, path+"/config", "")
	expected := strings.Replace(profile.Body.String(), "192.0.2.15:51821", "198.51.100.15:51821", 1)
	if corrected.Code != http.StatusOK || corrected.Body.String() != expected {
		t.Fatalf("corrected profile did not preserve the slot, keys, and port: %d", corrected.Code)
	}
	if got := syncAgent(revision).Code; got != http.StatusOK {
		t.Fatalf("updating the address invalidated the agent: %d", got)
	}
	oldClient := client
	t.Cleanup(func() { client = oldClient })
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Errorf("detachment attempted a provider request to %s", r.URL.Host)
		return nil, fmt.Errorf("unexpected provider request")
	})}
	if got := dashboardRequest(a, admin.ID, http.MethodDelete, path, "").Code; got != http.StatusAccepted {
		t.Fatalf("detachment returned %d", got)
	}
	deadline := time.Now().Add(time.Second)
	for {
		a.mu.Lock()
		_, exists := a.db.Sessions[attached.Name]
		a.mu.Unlock()
		if !exists {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("attached VPS remained in CloudVPN after detachment")
		}
		time.Sleep(time.Millisecond)
	}
	if got := syncAgent(revision).Code; got != http.StatusNotFound {
		t.Fatalf("detached agent remained authorized: %d", got)
	}
}
