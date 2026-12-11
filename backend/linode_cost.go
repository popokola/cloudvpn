package main

import (
	"math"
	"net/http"
	"time"
)

type linodeMonthCost struct {
	From        time.Time `json:"from"`
	AmountUSD   float64   `json:"amount_usd"`
	Tracked     int       `json:"tracked"`
	MissingRate int       `json:"missing_rate"`
}

type linodeCostWindow struct {
	requested, created, deleted time.Time
	rate                        linodeRate
}

func monthlyLinodeCost(history []auditEvent, sessions map[string]Session, now time.Time) linodeMonthCost {
	now = now.UTC()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	result := linodeMonthCost{From: from}
	windows := make(map[string]linodeCostWindow)
	for _, event := range history {
		if event.Provider != "linode" || !validSessionName(event.Name) || event.At.After(now) {
			continue
		}
		window := windows[event.Name]
		switch event.Action {
		case "create-requested":
			window.requested = event.At
			window.rate = linodeRate{Hourly: event.HourlyUSD, Monthly: event.MonthlyUSD}
		case "created":
			window.created = event.At
		case "recovered":
			if window.created.IsZero() {
				window.created = window.requested
			}
		case "deleted":
			window.deleted = event.At
		default:
			continue
		}
		windows[event.Name] = window
	}
	for name, session := range sessions {
		if session.Provider != "linode" || session.ID == "" || session.ID == "0" || !validSessionName(name) {
			continue
		}
		window := windows[name]
		if window.created.IsZero() {
			window.created = session.Created
			windows[name] = window
		}
	}
	for _, window := range windows {
		if window.created.IsZero() {
			continue
		}
		start := window.created
		if start.Before(from) {
			start = from
		}
		end := now
		if !window.deleted.IsZero() {
			end = window.deleted
		}
		if end.Before(start) || (end.Equal(from) && start.Equal(from) && window.created.Before(from)) {
			continue
		}
		if window.rate.Hourly <= 0 {
			result.MissingRate++
			continue
		}
		hours := max(1, math.Ceil(end.Sub(start).Hours()))
		amount := hours * window.rate.Hourly
		if window.rate.Monthly > 0 {
			amount = min(amount, window.rate.Monthly)
		}
		result.AmountUSD += amount
		result.Tracked++
	}
	result.AmountUSD = math.Round(result.AmountUSD*1e6) / 1e6
	return result
}

func (a *dashboard) linodeCost(w http.ResponseWriter, _ *http.Request, _ account) {
	a.mu.Lock()
	cost := monthlyLinodeCost(a.db.History, a.db.Sessions, time.Now())
	a.mu.Unlock()
	reply(w, cost)
}
