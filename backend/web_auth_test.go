package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebRotationAndDevices(t *testing.T) {
	a, owner, _, admin := testDashboard(t)
	a.local = false
	login := dashboardRequest(a, "", "POST", "/api/login?client=web", `{"email":"admin@example.net","password":"long-test-password"}`)
	pair := func(w *httptest.ResponseRecorder) (string, string) {
		t.Helper()
		cookies := w.Result().Cookies()
		if w.Code != 200 || len(cookies) != 2 || cookies[0].MaxAge != 900 || cookies[1].MaxAge != 2592000 || cookies[1].Name != "__Host-cloudvpn-refresh" || w.Header().Get("X-CloudVPN-Refresh") != "" {
			t.Fatal("invalid web credentials", w.Code)
		}
		for _, c := range cookies {
			if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || strings.Contains(w.Body.String(), c.Value) {
				t.Fatal("unsafe web cookie")
			}
		}
		return cookies[0].Value, cookies[1].Value
	}
	refresh := func(secret string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://"+a.host+"/api/web/refresh", nil)
		r.AddCookie(&http.Cookie{Name: a.refreshCookieName(), Value: secret})
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w
	}
	token, secret := pair(login)
	id := a.login[refreshPrefix+loginKey(token)].deviceID
	delete(a.login, loginKey(token))
	next, rotated := pair(refresh(secret))
	if rotated == secret || refresh(secret).Code != 401 || a.login[refreshPrefix+loginKey(next)].deviceID != id {
		t.Fatal("rotation failed")
	}
	mac, macSecret := a.issuePair(admin.ID, random(), "desktop")
	if refresh(macSecret).Code != 401 {
		t.Fatal("desktop secret accepted as web cookie")
	}
	w := dashboardRequest(a, next, "GET", "/api/me/devices", "")
	var devices []deviceView
	if json.Unmarshal(w.Body.Bytes(), &devices) != nil || len(devices) != 3 || !devices[0].Current || devices[0].ID != id || strings.Contains(w.Body.String(), loginKey(mac)) {
		t.Fatal("incorrect device list", w.Body)
	}
	macID := a.login[refreshPrefix+loginKey(mac)].deviceID
	revoke := func(cookie, target string) int {
		return dashboardRequest(a, cookie, "DELETE", "/api/me/devices/"+target, "").Code
	}
	if revoke(owner.ID, macID) != 404 || revoke(next, id) != 409 || revoke(next, macID) != 204 {
		t.Fatal("incorrect device permissions")
	}
	if dashboardRequest(a, mac, "GET", "/api/me", "").Code != 401 || a.login[refreshPrefix+loginKey(mac)].userID != "" {
		t.Fatal("remote session still active")
	}
	logout := dashboardRequest(a, next, "POST", "/api/logout", "")
	if logout.Code != 204 || len(logout.Result().Cookies()) != 2 || refresh(rotated).Code != 401 {
		t.Fatal("logout failed")
	}
}
