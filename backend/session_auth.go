package main

import (
	"maps"
	"net/http"
	"strings"
	"time"
)

const (
	accessTTL     = 15 * time.Minute
	refreshTTL    = 30 * 24 * time.Hour
	refreshPrefix = "refresh:"
)

// A one-way derivation lets us locate both records from the refresh secret.
// Only the unprefixed hash can authenticate a request with an access cookie.
func accessFromRefresh(refresh string) string {
	// Keep the initial desktop domain separator for existing pairs.
	return loginKey("desktop-access:" + refresh)
}

func (a *dashboard) newCredentials(r *http.Request, userID string) (string, string) {
	switch {
	case r.Header.Get("X-CloudVPN-Client") == "desktop":
		return a.issuePair(userID, random(), "desktop")
	case r.URL.Query().Get("client") == "web":
		return a.issuePair(userID, random(), browserName(r.UserAgent()))
	default:
		return a.issueLogin(userID), ""
	}
}

func (a *dashboard) issuePair(userID, deviceID, client string) (string, string) {
	refresh := random() + random()
	access := accessFromRefresh(refresh)
	key := loginKey(access)
	now := time.Now()
	a.login[key] = loginSession{userID: userID, expires: now.Add(accessTTL)}
	a.login[refreshPrefix+key] = loginSession{userID: userID, expires: now.Add(refreshTTL), deviceID: deviceID, client: client}
	return access, refresh
}

func (a *dashboard) removeLogin(key string) {
	delete(a.login, key)
	delete(a.login, refreshPrefix+key)
}

func (a *dashboard) refreshCookieName() string {
	return a.cookieName() + "-refresh"
}

func (a *dashboard) refreshCookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: a.refreshCookieName(), Value: value, Path: "/", MaxAge: age,
		HttpOnly: true, Secure: !a.local, SameSite: http.SameSiteStrictMode})
}

// Called with the login map locked, only after the new pair has been committed.
func (a *dashboard) sendCredentials(w http.ResponseWriter, access, refresh string) {
	if refresh == "" {
		a.cookie(w, access, int(loginTTL.Seconds()))
		return
	}
	a.cookie(w, access, int(accessTTL.Seconds()))
	if a.login[refreshPrefix+loginKey(access)].client == "desktop" {
		w.Header().Set("X-CloudVPN-Refresh", refresh)
	} else {
		a.refreshCookie(w, refresh, int(refreshTTL.Seconds()))
	}
}

func (a *dashboard) refreshWeb(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(a.refreshCookieName())
	if err != nil {
		http.Error(w, "Session expirée.", http.StatusUnauthorized)
		return
	}
	a.consumeRefresh(w, cookie.Value, true, true)
}

func (a *dashboard) refreshDesktop(w http.ResponseWriter, r *http.Request) {
	a.desktopRequest(w, r, true)
}

func (a *dashboard) logoutDesktop(w http.ResponseWriter, r *http.Request) {
	a.desktopRequest(w, r, false)
}

func (a *dashboard) desktopRequest(w http.ResponseWriter, r *http.Request, renew bool) {
	refresh, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer {
		http.Error(w, "Session expirée.", http.StatusUnauthorized)
		return
	}
	a.consumeRefresh(w, refresh, false, renew)
}

func (a *dashboard) consumeRefresh(w http.ResponseWriter, refresh string, web, renew bool) {
	key := loginKey(accessFromRefresh(refresh))
	a.mu.Lock()
	defer a.mu.Unlock()
	session := a.login[refreshPrefix+key]
	user, exists := a.db.Users[session.userID]
	// Pairs issued before device tracking were desktop-only.
	if session.client == "" {
		session.client = "desktop"
	}
	isWeb := session.client != "desktop"
	if web != isWeb || !session.expires.After(time.Now()) || !exists || user.Disabled {
		http.Error(w, "Session expirée.", http.StatusUnauthorized)
		return
	}

	previous := maps.Clone(a.login)
	a.removeLogin(key)
	var access, next string
	if renew {
		access, next = a.issuePair(user.ID, deviceID(key, session), session.client)
	} else {
		a.recordAccount("logout", user.Email, user.Email)
	}
	if err := a.save(); err != nil {
		a.login = previous
		if !renew {
			a.undoEvent()
		}
		a.serverError(w, err)
		return
	}
	if renew {
		a.sendCredentials(w, access, next)
		reply(w, user.view())
		return
	}
	a.cookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}
