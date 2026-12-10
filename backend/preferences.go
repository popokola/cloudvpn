package main

import (
	"net/http"
	"strconv"
)

type preferences struct {
	Theme          string `json:"theme,omitempty"`
	Provider       string `json:"provider,omitempty"`
	Location       string `json:"location,omitempty"`
	Hours          string `json:"hours"`
	Mode           string `json:"mode,omitempty"`
	SharedRateMbps int    `json:"shared_rate_mbps,omitempty"`
}

type preferencesPatch struct {
	Theme          *string `json:"theme"`
	Provider       *string `json:"provider"`
	Location       *string `json:"location"`
	Hours          *string `json:"hours"`
	Mode           *string `json:"mode"`
	SharedRateMbps *int    `json:"shared_rate_mbps"`
}

func (a *dashboard) updatePreferences(w http.ResponseWriter, r *http.Request, user account) {
	var patch preferencesPatch
	if !decodeBody(w, r, &patch) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	current, ok := a.db.Users[user.ID]
	if !ok || current.Disabled {
		http.Error(w, "Connexion requise.", http.StatusUnauthorized)
		return
	}
	updated := current
	p := &updated.Preferences
	if patch.Theme != nil {
		p.Theme = *patch.Theme
	}
	if patch.Provider != nil {
		p.Provider = *patch.Provider
	}
	if patch.Location != nil {
		p.Location = *patch.Location
	}
	if patch.Hours != nil {
		p.Hours = *patch.Hours
	}
	if patch.Mode != nil {
		p.Mode = *patch.Mode
	}
	if patch.SharedRateMbps != nil {
		if !current.Admin {
			http.Error(w, "Action réservée aux administrateurs.", http.StatusForbidden)
			return
		}
		if *patch.SharedRateMbps < 1 || *patch.SharedRateMbps > 100 {
			http.Error(w, "Le débit doit être compris entre 1 et 100 Mbit/s.", http.StatusBadRequest)
			return
		}
		p.SharedRateMbps = *patch.SharedRateMbps
	}
	hours, hourErr := strconv.Atoi(p.Hours)
	if (p.Theme != "" && p.Theme != "light" && p.Theme != "dark" && p.Theme != "system") ||
		(p.Provider != "" && p.Provider != "vultr" && p.Provider != "hetzner") ||
		(p.Mode != "" && p.Mode != "local" && p.Mode != "mobile") || len(p.Location) > 40 ||
		(p.Hours != "" && (hourErr != nil || hours < 0 || hours > 9999)) {
		http.Error(w, "Préférences invalides.", http.StatusBadRequest)
		return
	}
	if current.Preferences != updated.Preferences {
		a.db.Users[user.ID] = updated
		if err := a.save(); err != nil {
			a.db.Users[user.ID] = current
			a.serverError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
