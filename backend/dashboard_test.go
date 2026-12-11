package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testDashboard(t *testing.T) (*dashboard, account, account, account) {
	t.Helper()
	t.Setenv("CLOUDVPN_ADMIN_EMAIL", "admin@example.net")
	t.Setenv("CLOUDVPN_ADMIN_PASSWORD", "long-test-password")
	a, err := openStore(t.TempDir(), "127.0.0.1:8080", true, false)
	if err != nil {
		t.Fatal(err)
	}
	owner := account{ID: "owner", Email: "owner@example.net"}
	other := account{ID: "other", Email: "other@example.net"}
	admin := a.byEmail("admin@example.net")
	a.db.Users[owner.ID], a.db.Users[other.ID] = owner, other
	for _, id := range []string{admin.ID, owner.ID, other.ID} {
		a.login[loginKey(id)] = loginSession{userID: id, expires: time.Now().Add(time.Hour)}
	}
	return a, owner, other, admin
}

func dashboardRequest(a *dashboard, id, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+a.host+path, strings.NewReader(body))
	if id != "" {
		r.AddCookie(&http.Cookie{Name: a.cookieName(), Value: id})
	}
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	return w
}

func TestLoginProfileAndAuthorization(t *testing.T) {
	a, _, _, admin := testDashboard(t)
	r := dashboardRequest(a, "", "POST", "/api/login", `{"email":"ADMIN@example.net","password":"long-test-password"}`)
	if r.Code != http.StatusOK {
		t.Fatalf("login: %d %s", r.Code, r.Body)
	}
	cookies := r.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("invalid session cookie: %v", cookies)
	}
	if dashboardRequest(a, "", "GET", "/api/sessions", "").Code != http.StatusUnauthorized {
		t.Fatal("anonymous access to sessions")
	}
	if dashboardRequest(a, "owner", "GET", "/api/admin/history", "").Code != http.StatusForbidden ||
		dashboardRequest(a, "owner", "GET", "/api/admin/balance", "").Code != http.StatusForbidden {
		t.Fatal("standard user gained admin access")
	}
	r = dashboardRequest(a, admin.ID, "POST", "/api/admin/users", `{"first_name":"Marie","email":"marie@example.net","password":"temporary-password"}`)
	if r.Code != http.StatusCreated || strings.Contains(r.Body.String(), "temporary-password") || strings.Contains(r.Body.String(), "PasswordHash") {
		t.Fatalf("account creation: %d %s", r.Code, r.Body)
	}
	login := dashboardRequest(a, "", "POST", "/api/login", `{"email":"marie@example.net","password":"temporary-password"}`)
	if login.Code != http.StatusOK {
		t.Fatalf("member login: %d %s", login.Code, login.Body)
	}
	oldToken := login.Result().Cookies()[0].Value
	if r := dashboardRequest(a, oldToken, "PATCH", "/api/me", `{"email":"marie@example.net","password":"different-password","current_password":"wrong"}`); r.Code != http.StatusForbidden {
		t.Fatalf("bad current password accepted: %d", r.Code)
	}
	update := dashboardRequest(a, oldToken, "PATCH", "/api/me", `{"first_name":"Marie","last_name":"Martin","email":"new@example.net","password":"different-password","current_password":"temporary-password"}`)
	if update.Code != http.StatusOK || len(update.Result().Cookies()) != 1 {
		t.Fatalf("profile update: %d %s", update.Code, update.Body)
	}
	if dashboardRequest(a, oldToken, "GET", "/api/me", "").Code != http.StatusUnauthorized {
		t.Fatal("prior login survived password change")
	}
	restarted, err := openStore(a.dir, a.host, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if r := dashboardRequest(restarted, "", "POST", "/api/login", `{"email":"new@example.net","password":"different-password"}`); r.Code != http.StatusOK {
		t.Fatalf("profile did not persist across restart: %d %s", r.Code, r.Body)
	}
	data, err := os.ReadFile(filepath.Join(a.dir, "dashboard.json"))
	if err != nil || strings.Contains(string(data), "different-password") {
		t.Fatal("unexpected password storage")
	}
}

func TestOriginAndHost(t *testing.T) {
	a, _, _, _ := testDashboard(t)
	for _, tc := range []struct{ host, origin string }{
		{"evil.example", ""}, {a.host, "https://evil.example"},
	} {
		r := httptest.NewRequest("POST", "http://"+tc.host+"/api/login", strings.NewReader("{}"))
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("unexpected status for host %s and origin %s: %d", tc.host, tc.origin, w.Code)
		}
	}
}

func TestHTTPSProxy(t *testing.T) {
	a, _, _, _ := testDashboard(t)
	a.local, a.httpsProxy, a.host = false, true, "vpn.example.test"
	for _, tc := range []struct {
		host, path, proto string
		want              int
	}{
		{a.host, "/", "", 403},
		{a.host, "/", "http", 403},
		{"other.example.test", "/", "https", 403},
		{a.host, "/", "https", 404},
		{"127.0.0.1:8080", "/healthz", "", 204},
	} {
		r := httptest.NewRequest("GET", "http://"+tc.host+tc.path, nil)
		if tc.proto != "" {
			r.Header.Set("X-Forwarded-Proto", tc.proto)
		}
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("%+v: got %d", tc, w.Code)
		}
	}
}

func TestAPIOnly(t *testing.T) {
	a, _, _, _ := testDashboard(t)
	for _, path := range []string{"/", "/theme-init.js", "/assets/index.js"} {
		if page := dashboardRequest(a, "", "GET", path, ""); page.Code != http.StatusNotFound {
			t.Fatalf("%s : HTTP %d", path, page.Code)
		}
	}
}

func TestWebOriginCORS(t *testing.T) {
	a, owner, _, _ := testDashboard(t)
	const origin = "https://dashboard.example.test"
	a.webOrigins = []string{origin}
	for _, tc := range []struct {
		method, origin, preflight string
		want                      int
		allowed                   bool
	}{
		{"OPTIONS", origin, "PATCH", http.StatusNoContent, true},
		{"PATCH", origin, "", http.StatusNoContent, true},
		{"PATCH", "https://other.example.test", "", http.StatusForbidden, false},
		{"GET", "null", "", http.StatusForbidden, false},
		{"GET", "", "", http.StatusMethodNotAllowed, false},
	} {
		r := httptest.NewRequest(tc.method, "http://"+a.host+"/api/me/preferences", strings.NewReader(`{"theme":"dark"}`))
		if tc.method != "OPTIONS" {
			r.AddCookie(&http.Cookie{Name: a.cookieName(), Value: owner.ID})
		}
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Access-Control-Request-Method", tc.preflight)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("%s %q : HTTP %d, attendu %d", tc.method, tc.origin, w.Code, tc.want)
		}
		gotOrigin := w.Header().Get("Access-Control-Allow-Origin")
		gotCredentials := w.Header().Get("Access-Control-Allow-Credentials")
		if tc.allowed && (gotOrigin != origin || gotCredentials != "true") ||
			!tc.allowed && (gotOrigin != "" || gotCredentials != "") {
			t.Fatalf("%s %q : en-têtes CORS %v", tc.method, tc.origin, w.Header())
		}
		if tc.preflight != "" && (!strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "PATCH") ||
			w.Header().Get("Access-Control-Allow-Headers") != "Content-Type") {
			t.Fatalf("préflight incomplet : %v", w.Header())
		}
	}
}

func TestSessionIsolationAndFilenames(t *testing.T) {
	a, owner, other, admin := testDashboard(t)
	s := Session{Name: "cvpn-owned", OwnerID: owner.ID, Provider: "vultr", Region: "ewr", ClientPrivate: "PRIVATE", Status: "profile-ready", IP: "192.0.2.1", Expires: time.Now().Add(time.Hour)}
	a.db.Sessions[s.Name] = s
	for _, member := range []account{other, admin} {
		r := dashboardRequest(a, member.ID, "GET", "/api/sessions/cvpn-owned/config", "")
		if r.Code != http.StatusNotFound {
			t.Fatalf("profile leaked to %s: %d", member.ID, r.Code)
		}
	}
	r := dashboardRequest(a, other.ID, "DELETE", "/api/sessions/cvpn-owned", "")
	if r.Code != http.StatusNotFound {
		t.Fatal("another user can delete the session")
	}
	for _, test := range []struct {
		user     account
		wantName bool
	}{{other, false}, {admin, true}, {owner, true}} {
		r := dashboardRequest(a, test.user.ID, "GET", "/api/sessions", "")
		if strings.Contains(r.Body.String(), s.Name) != test.wantName || strings.Contains(r.Body.String(), "PRIVATE") {
			t.Fatalf("unexpected session listing for %s: %s", test.user.ID, r.Body)
		}
	}
	r = dashboardRequest(a, owner.ID, "GET", "/api/sessions/cvpn-owned/config", "")
	if r.Code != 200 || r.Header().Get("Content-Disposition") != `attachment; filename="cloudvpn-new-york.conf"` || !strings.Contains(r.Body.String(), "PRIVATE") {
		t.Fatalf("profile download: %d %s", r.Code, r.Body)
	}
}

func TestVultrCatalogCacheAndFreshBudgetCheck(t *testing.T) {
	a, owner, _, _ := testDashboard(t)
	t.Setenv("VULTR_API_KEY", "test")
	t.Setenv("VULTR_PLAN", "")
	t.Setenv("VULTR_OS_ID", "1")
	old := client
	var regionCalls, catalogCalls int
	hourly := "0.5"
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/v2/regions/ams/availability", "/v2/regions/nrt/availability":
			regionCalls++
			body = `{"available_plans":["vc2-test"]}`
		case "/v2/plans":
			catalogCalls++
			body = `{"plans":[{"id":"vc2-test","type":"vc2","storage_type":"local_storage","deploy_ondemand":true,"hourly_cost":` + hourly + `,"monthly_cost":100}]}`
		default:
			t.Errorf("unexpected Vultr request: %s %s", r.Method, r.URL.Path)
			return &http.Response{StatusCode: 500, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	t.Cleanup(func() { client = old })

	for _, location := range []string{"ams", "nrt"} {
		r := dashboardRequest(a, owner.ID, "GET", "/api/vultr/offers?location="+location, "")
		var options vultrOptions
		if err := json.Unmarshal(r.Body.Bytes(), &options); r.Code != 200 || err != nil ||
			options.Cheapest.estimate(1) != 0.5 || options.BudgetCents != 95 {
			t.Fatalf("cached preview: %d %s (%v)", r.Code, r.Body, err)
		}
	}
	if regionCalls != 2 || catalogCalls != 1 || time.Until(a.vultrCatalog.expires) <= 59*time.Minute {
		t.Fatalf("preview used %d region calls and %d catalog calls, cache expires %s", regionCalls, catalogCalls, a.vultrCatalog.expires)
	}

	hourly = "1"
	r := dashboardRequest(a, owner.ID, "POST", "/api/sessions", `{"location":"ams","hours":1}`)
	if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "0.95") || regionCalls != 3 || catalogCalls != 2 {
		t.Fatalf("fresh budget check: %d %s, calls %d/%d", r.Code, r.Body, regionCalls, catalogCalls)
	}
	if len(a.db.Sessions) != 0 || len(a.db.History) != 0 {
		t.Fatal("over-budget plan created a session or audit event")
	}

	a.vultrCatalog.expires = time.Now().Add(-time.Second)
	r = dashboardRequest(a, owner.ID, "GET", "/api/vultr/offers?location=ams", "")
	if r.Code != 200 || catalogCalls != 3 {
		t.Fatalf("expired catalog was not refreshed: %d, calls %d", r.Code, catalogCalls)
	}
}

func TestVultrUsesLowestRegionalPriceIncludingVX1(t *testing.T) {
	t.Setenv("VULTR_API_KEY", "test")
	old := client
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/v2/regions/ams/availability":
			body = `{"available_plans":["existing","vx1-c-2c-4g","vx1-c-2c-4g-120s","vx1-g-2c-8g-120s"]}`
		case "/v2/plans":
			body = `{"plans":[
				{"id":"existing","type":"vc2","storage_type":"local_storage","deploy_ondemand":true,"monthly_cost":30,"hourly_cost":0.04,"location_cost":{"ams":{"hourly_cost":0.06}}},
				{"id":"vx1-c-2c-4g","type":"vx1","storage_type":"block_storage","deploy_ondemand":true,"monthly_cost":30,"hourly_cost":0.03},
				{"id":"vx1-c-2c-4g-120s","type":"vx1","storage_type":"local_and_block_storage","deploy_ondemand":true,"monthly_cost":30,"hourly_cost":0.056},
				{"id":"vx1-g-2c-8g-120s","type":"vx1","storage_type":"local_and_block_storage","deploy_ondemand":true,"monthly_cost":30,"hourly_cost":0.076}
			]}`
		default:
			t.Errorf("unexpected Vultr request: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	t.Cleanup(func() { client = old })

	for _, tc := range []struct {
		policy vultrPolicy
		want   string
	}{
		{vultrPolicy{95, ""}, "vx1-c-2c-4g-120s"},
		{vultrPolicy{95, "existing"}, "existing"},
		{vultrPolicy{6, "vx1-g-2c-8g-120s"}, "vx1-c-2c-4g-120s"},
	} {
		options, err := availableVultrOptions("ams", tc.policy, fetchVultrCatalog)
		offer := options.selectOffer(1)
		if err != nil || !offer.withinBudget(1, options.BudgetCents) || offer.Plan != tc.want {
			t.Fatalf("policy %+v: offer = %+v, err = %v", tc.policy, offer, err)
		}
	}
}

func TestConcurrentQuotaAndHistory(t *testing.T) {
	a, owner, _, admin := testDashboard(t)
	t.Setenv("VULTR_API_KEY", "test")
	t.Setenv("VULTR_PLAN", "preferred, fallback, other")
	t.Setenv("VULTR_OS_ID", "1")
	old := client
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := `{"instance":{"id":"test-instance","main_ip":"192.0.2.1"}}`
		if r.Method == http.MethodGet && r.URL.Path == "/v2/regions/ams/availability" {
			body = `{"available_plans":["other","fallback"]}`
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v2/plans" {
			body = `{"plans":[{"id":"fallback","type":"vc2","storage_type":"local_storage","deploy_ondemand":true,"monthly_cost":30,"hourly_cost":0.04},{"id":"other","type":"vc2","storage_type":"local_storage","deploy_ondemand":true,"monthly_cost":30,"hourly_cost":0.03,"location_cost":{"ams":{"hourly_cost":0.05}}}]}`
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v2/instances" {
			var request struct{ Plan string }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Plan != "fallback" {
				t.Errorf("expected configured fallback plan, got %q (%v)", request.Plan, err)
			}
		}
		if r.Method == "DELETE" {
			return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	t.Cleanup(func() { client = old })
	if r := dashboardRequest(a, owner.ID, "POST", "/api/sessions", `{"location":"ams","hours":5}`); r.Code != 400 {
		t.Fatalf("regular account permitted 5 hours: %d", r.Code)
	}
	status := make(chan int, 2)
	var group sync.WaitGroup
	for i := 0; i < 2; i++ {
		group.Go(func() {
			status <- dashboardRequest(a, owner.ID, "POST", "/api/sessions", `{"location":"ams","hours":4}`).Code
		})
	}
	group.Wait()
	first, second := <-status, <-status
	if min(first, second) != 202 || max(first, second) != 409 {
		t.Fatalf("concurrent quota: %d, %d", first, second)
	}
	waitJobs(t, a)
	a.mu.Lock()
	var name string
	for key := range a.db.Sessions {
		name = key
	}
	a.mu.Unlock()
	if dashboardRequest(a, admin.ID, "DELETE", "/api/sessions/"+name, "").Code != 202 {
		t.Fatal("admin cannot remove another user's VPS")
	}
	waitJobs(t, a)
	r := dashboardRequest(a, admin.ID, "GET", "/api/admin/history", "")
	var result struct{ Events []auditEvent }
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil || len(result.Events) != 3 ||
		result.Events[0].Action != "deleted" || result.Events[0].Actor != admin.Email || result.Events[1].Action != "created" {
		t.Fatalf("unexpected audit: %s", r.Body)
	}
	if r := dashboardRequest(a, admin.ID, "PATCH", "/api/me/preferences", `{"vultr_budget_cents":4000}`); r.Code != 204 {
		t.Fatalf("set budget for long-duration quota test: %d %s", r.Code, r.Body)
	}
	for i := 0; i < 2; i++ {
		if r := dashboardRequest(a, admin.ID, "POST", "/api/sessions", `{"location":"ams","hours":768}`); r.Code != 202 {
			t.Fatalf("admin quota: %d %s", r.Code, r.Body)
		}
	}
	waitJobs(t, a)
}

func waitJobs(t *testing.T, a *dashboard) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		n := len(a.jobs)
		a.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("background operations did not finish")
}

func TestExpiryAndBalance(t *testing.T) {
	a, owner, _, admin := testDashboard(t)
	t.Setenv("VULTR_API_KEY", "test")
	a.db.Sessions["cvpn-expired"] = Session{
		Name: "cvpn-expired", ID: "test-instance", OwnerID: owner.ID, Region: "ams",
		Provider: "vultr", Status: "profile-ready", Expires: time.Now().Add(-time.Minute),
	}
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	var methods []string
	old := client
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		if r.Method == "DELETE" {
			return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
		}
		body := `{"account":{"balance":"17.25","pending_charges":0.95,"email":"provider@example.net"}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	t.Cleanup(func() { client = old })
	a.checkSessions(time.Now())
	waitJobs(t, a)
	if len(a.db.History) != 1 || a.db.History[0].Actor != "Expiration automatique" || len(a.db.Sessions) != 0 {
		t.Fatalf("unexpected expiry result: %+v", a.db.History)
	}
	balance := dashboardRequest(a, admin.ID, "GET", "/api/admin/balance", "")
	if balance.Code != 200 || !strings.Contains(balance.Body.String(), `"balance":17.25`) ||
		!strings.Contains(balance.Body.String(), `"pending_charges":0.95`) || strings.Contains(balance.Body.String(), "provider@example.net") {
		t.Fatalf("unexpected balance: %d %s", balance.Code, balance.Body)
	}
	if strings.Join(methods, ",") != "DELETE /v2/instances/test-instance,GET /v2/account" {
		t.Fatal(methods)
	}
}

func TestLegacySessionMigratesOnce(t *testing.T) {
	t.Setenv("CLOUDVPN_ADMIN_EMAIL", "admin@example.net")
	t.Setenv("CLOUDVPN_ADMIN_PASSWORD", "long-test-password")
	dir := t.TempDir()
	data := `{"Name":"cvpn-legacy","Status":"profile-ready","ID":"old-id","Region":"par","Provider":"vultr"}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := openStore(dir, "test.fly.dev", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if session := a.db.Sessions["cvpn-legacy"]; session.ID != "old-id" || session.OwnerID != a.byEmail("admin@example.net").ID {
		t.Fatalf("unexpected migrated session: %+v", session)
	}
	delete(a.db.Sessions, "cvpn-legacy")
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDVPN_ADMIN_PASSWORD", "")
	restarted, err := openStore(dir, "test.fly.dev", false, false)
	if err != nil || len(restarted.db.Sessions) != 0 {
		t.Fatalf("legacy session imported twice: %v", err)
	}
}

func TestMaximumVPSAge(t *testing.T) {
	a, owner, _, admin := testDashboard(t)
	t.Setenv("VULTR_API_KEY", "test")
	now := time.Now()
	old := Session{
		Name: "cvpn-old", ID: "old-instance", OwnerID: owner.ID, Region: "ams", Provider: "vultr",
		IP: "192.0.2.1", Status: "profile-ready", Created: now.Add(-33 * 24 * time.Hour), Expires: now.Add(time.Hour),
	}
	young := old
	young.Name, young.ID, young.Created = "cvpn-young", "young-instance", now.Add(-31*24*time.Hour)
	a.db.Sessions[old.Name], a.db.Sessions[young.Name] = old, young

	if r := dashboardRequest(a, admin.ID, "POST", "/api/sessions", `{"location":"ams","hours":769}`); r.Code != http.StatusBadRequest {
		t.Fatalf("duration over 32 days: %d %s", r.Code, r.Body)
	}
	if r := dashboardRequest(a, owner.ID, "GET", "/api/sessions/cvpn-old/config", ""); r.Code != http.StatusConflict {
		t.Fatalf("expired profile remains accessible: %d", r.Code)
	}
	originalClient := client
	client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == "DELETE" && r.URL.Path == "/v2/instances/old-instance" {
			return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 500, Body: http.NoBody}, nil
	})}
	t.Cleanup(func() { client = originalClient })
	a.checkSessions(now)
	waitJobs(t, a)

	if _, exists := a.db.Sessions[old.Name]; exists {
		t.Fatal("VPS over 32 days was kept")
	}
	if _, exists := a.db.Sessions[young.Name]; !exists {
		t.Fatal("VPS below 32 days was deleted early")
	}
	if len(a.db.History) != 1 || a.db.History[0].Actor != "Limite de 32 jours" {
		t.Fatalf("missing maximum age in audit history: %+v", a.db.History)
	}
}
