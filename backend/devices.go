package main

import (
	"maps"
	"net/http"
	"sort"
	"strings"
	"time"
)

func browserName(agent string) string {
	name := "Navigateur web"
	for _, entry := range [][2]string{{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"}, {"Chrome/", "Chrome"}, {"CriOS/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(agent, entry[0]) {
			name = entry[1]
			break
		}
	}
	for _, entry := range [][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Macintosh", "macOS"}, {"Windows", "Windows"}, {"Linux", "Linux"}} {
		if strings.Contains(agent, entry[0]) {
			return name + " sur " + entry[1]
		}
	}
	return name
}

type deviceView struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Current bool      `json:"current"`
	Seen    time.Time `json:"seen"`
}

func deviceID(key string, session loginSession) string {
	if session.deviceID != "" {
		return session.deviceID
	}
	return loginKey("device:" + key)
}

// The refresh record outlives the access record. Show each pair only once.
func (a *dashboard) userDevices(userID, current string) map[string]deviceView {
	devices := make(map[string]deviceView)
	now := time.Now()
	for hash, session := range a.login {
		if session.userID != userID || !session.expires.After(now) {
			continue
		}
		key, paired := strings.CutPrefix(hash, refreshPrefix)
		name, ttl := "Session classique", loginTTL
		if paired {
			name, ttl = session.client, refreshTTL
			if name == "" || name == "desktop" {
				name = "CloudVPN pour Mac"
			}
		} else if a.login[refreshPrefix+key].expires.After(now) {
			continue
		}
		devices[key] = deviceView{deviceID(key, session), name, key == current, session.expires.Add(-ttl)}
	}
	return devices
}

func (a *dashboard) devices(w http.ResponseWriter, r *http.Request, user account) {
	cookie, _ := r.Cookie(a.cookieName())
	a.mu.Lock()
	devices := a.userDevices(user.ID, loginKey(cookie.Value))
	a.mu.Unlock()
	list := make([]deviceView, 0, len(devices))
	for _, device := range devices {
		list = append(list, device)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Current != list[j].Current {
			return list[i].Current
		}
		return list[i].Seen.After(list[j].Seen)
	})
	reply(w, list)
}

func (a *dashboard) revokeDevice(w http.ResponseWriter, r *http.Request, user account) {
	cookie, _ := r.Cookie(a.cookieName())
	a.mu.Lock()
	defer a.mu.Unlock()
	current := loginKey(cookie.Value)
	if !a.login[current].expires.After(time.Now()) {
		http.Error(w, "Session expirée.", http.StatusUnauthorized)
		return
	}
	for key, device := range a.userDevices(user.ID, current) {
		if device.ID != r.PathValue("id") {
			continue
		}
		if device.Current {
			http.Error(w, "Utilise la déconnexion pour cet appareil.", http.StatusConflict)
			return
		}
		previous := maps.Clone(a.login)
		a.removeLogin(key)
		a.recordAccount("logout", user.Email, user.Email)
		if err := a.save(); err != nil {
			a.login = previous
			a.undoEvent()
			a.serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Error(w, "Session introuvable.", http.StatusNotFound)
}
