package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDesktopSession(t *testing.T) {
	a, _, _, admin := testDashboard(t)
	post := func(path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://"+a.host+"/api/"+path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w
	}
	r := httptest.NewRequest("POST", "http://"+a.host+"/api/login", strings.NewReader(`{"email":"admin@example.net","password":"long-test-password"}`))
	r.Header.Set("X-CloudVPN-Client", "desktop")
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	access := w.Result().Cookies()[0]
	refresh := w.Header().Get("X-CloudVPN-Refresh")
	if access.MaxAge != 900 || len(refresh) != 64 || time.Until(a.login[refreshPrefix+loginKey(access.Value)].expires) < refreshTTL-time.Minute {
		t.Fatal("invalid desktop credentials")
	}
	me := func(cookie string) int { return dashboardRequest(a, cookie, "GET", "/api/me", "").Code }
	if me(access.Value) != 200 || me(refresh) != 401 || post("refresh", access.Value).Code != 401 {
		t.Fatal("wrong token scope")
	}
	delete(a.login, loginKey(access.Value))
	next := post("refresh", refresh)
	if next.Code != 200 || post("refresh", refresh).Code != 401 {
		t.Fatal("expected single-use rotation")
	}
	access2 := next.Result().Cookies()[0].Value
	refresh2 := next.Header().Get("X-CloudVPN-Refresh")
	if me(access2) != 200 || post("desktop/logout", refresh2).Code != 204 || me(access2) != 401 || post("refresh", refresh2).Code != 401 {
		t.Fatal("logout did not revoke pair")
	}
	token, secret := a.issuePair(admin.ID, random(), "desktop")
	a.login[refreshPrefix+loginKey(token)] = loginSession{userID: admin.ID, expires: time.Now().Add(-time.Hour)}
	if post("refresh", secret).Code != 401 {
		t.Fatal("expired refresh accepted")
	}
	_, secret = a.issuePair(admin.ID, random(), "desktop")
	admin.Disabled = true
	a.db.Users[admin.ID] = admin
	if post("refresh", secret).Code != 401 {
		t.Fatal("disabled account refreshed")
	}
	admin.Disabled = false
	a.db.Users[admin.ID] = admin
	a.revokeLogins(admin.ID)
	if post("refresh", secret).Code != 401 {
		t.Fatal("revoked session refreshed")
	}
}
