package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestLinodeCostUsesOnlyCloudVPNSessions(t *testing.T) {
	a, owner, _, admin := testDashboard(t)
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	sample := monthStart.Add(4 * 24 * time.Hour)
	request := func(name string, at time.Time, hourly, monthly float64) auditEvent {
		return auditEvent{Name: name, At: at, Provider: "linode", Action: "create-requested", HourlyUSD: hourly, MonthlyUSD: monthly}
	}
	event := func(name, action string, at time.Time) auditEvent {
		return auditEvent{Name: name, At: at, Provider: "linode", Action: action}
	}
	history := []auditEvent{
		request("cvpn-old", monthStart.Add(-time.Hour), 0.02, 0.03),
		event("cvpn-old", "created", monthStart.Add(-time.Hour)),
		event("cvpn-old", "deleted", monthStart.Add(2*time.Hour)),
		request("cvpn-deleted", sample.Add(-2*time.Hour), 0.0075, 5),
		event("cvpn-deleted", "created", sample.Add(-2*time.Hour)),
		event("cvpn-deleted", "deleted", sample.Add(-61*time.Minute)),
		request("cvpn-active", sample.Add(-70*time.Minute), 0.0075, 0),
		event("cvpn-active", "created", sample.Add(-70*time.Minute)),
		request("cvpn-unconfirmed", sample.Add(-2*time.Hour), 0.50, 0),
		event("cvpn-unconfirmed", "verified-absent", sample),
		event("cvpn-legacy", "created", sample.Add(-time.Hour)),
		event("cvpn-legacy", "deleted", sample.Add(-time.Minute)),
		{Name: "cvpn-vultr", At: sample.Add(-time.Hour), Provider: "vultr", Action: "created", HourlyUSD: 5},
	}
	cost := monthlyLinodeCost(history, map[string]Session{
		"unrelated-vps": {Provider: "linode", ID: "1", Created: monthStart},
	}, sample)
	if cost.Tracked != 3 || cost.MissingRate != 1 || cost.AmountUSD != 0.0525 || !cost.From.Equal(monthStart) {
		t.Fatalf("unexpected Linode cost: %+v", cost)
	}
	for _, user := range []struct {
		id   string
		code int
	}{{admin.ID, http.StatusOK}, {owner.ID, http.StatusForbidden}} {
		w := dashboardRequest(a, user.id, http.MethodGet, "/api/admin/linode-cost", "")
		if w.Code != user.code {
			t.Fatalf("Linode cost HTTP %d: %s", w.Code, w.Body)
		}
		if w.Code == http.StatusOK {
			var empty linodeMonthCost
			if err := json.Unmarshal(w.Body.Bytes(), &empty); err != nil || empty.Tracked != 0 {
				t.Fatalf("unexpected empty Linode cost: %s", w.Body)
			}
		}
	}
}
