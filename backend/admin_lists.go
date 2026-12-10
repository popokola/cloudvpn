package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type pageInfo struct {
	Page       int  `json:"page"`
	Limit      int  `json:"limit"`
	Total      int  `json:"total"`
	TotalPages int  `json:"total_pages"`
	HasMore    bool `json:"has_more"`
}

func paginate[T any](query url.Values, rows []T) (pageInfo, []T) {
	limit, _ := strconv.Atoi(query.Get("limit"))
	if limit < 1 || limit > 50 {
		limit = 10
	}
	page, _ := strconv.Atoi(query.Get("page"))
	total := len(rows)
	pages := 0
	if total > 0 {
		pages = (total-1)/limit + 1
	}
	page = max(0, min(page, pages-1))
	start := page * limit
	info := pageInfo{Page: page, Limit: limit, Total: total, TotalPages: pages, HasMore: page+1 < pages}
	return info, rows[start:min(total, start+limit)]
}

func matchesSearch(search string, values ...string) bool {
	search = strings.ToLower(strings.TrimSpace(search))
	if search == "" {
		return true
	}
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), search) {
			return true
		}
	}
	return false
}

func (a *dashboard) history(w http.ResponseWriter, r *http.Request, _ account) {
	query := r.URL.Query()
	search, provider, category := query.Get("q"), query.Get("provider"), query.Get("category")
	var since time.Time
	switch query.Get("period") {
	case "24h":
		since = time.Now().Add(-24 * time.Hour)
	case "7d":
		since = time.Now().Add(-7 * 24 * time.Hour)
	case "30d":
		since = time.Now().Add(-30 * 24 * time.Hour)
	}

	a.mu.Lock()
	events := make([]auditEvent, 0)
	for i := len(a.db.History) - 1; i >= 0; i-- {
		event := a.db.History[i]
		if event.At.Before(since) || (provider != "" && event.Provider != provider) {
			continue
		}
		if !matchesCategory(category, event) ||
			!matchesSearch(search, event.Owner, event.Actor, event.Name, event.Destination) {
			continue
		}
		events = append(events, event)
	}
	a.mu.Unlock()
	page, events := paginate(query, events)
	reply(w, struct {
		pageInfo
		Events []auditEvent `json:"events"`
	}{page, events})
}

func matchesCategory(category string, event auditEvent) bool {
	switch category {
	case "vps":
		return event.Name != ""
	case "access":
		return event.Action == "login" || event.Action == "logout"
	case "accounts":
		return strings.HasPrefix(event.Action, "account-")
	case "errors":
		return event.Action == "create-rejected" || strings.HasSuffix(event.Action, "-error")
	default:
		return true
	}
}
