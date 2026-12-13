package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestGlobalUsage(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("turso=%t", remote), func(t *testing.T) {
			a, owner, other, admin := testDashboard(t)
			for i := 1; i <= 11; i++ {
				id := fmt.Sprintf("u%02d", i)
				a.db.Users[id] = account{ID: id, Email: id + "@example.org"}
				a.login[loginKey(id)] = loginSession{userID: id, expires: time.Now().Add(time.Hour)}
			}
			if remote {
				a.turso = &tursoStore{client: localTurso(t)}
				if _, err := a.turso.client.execute(t.Context(), statement("CREATE TABLE cloudvpn_usage(user_id TEXT,hour INTEGER,device TEXT,received INTEGER,sent INTEGER,protected_ms INTEGER,observed_ms INTEGER,PRIMARY KEY(user_id,hour,device))")); err != nil {
					t.Fatal(err)
				}
				if _, _, err := a.turso.load(); err != nil {
					t.Fatal(err)
				}
				if err := a.save(); err != nil {
					t.Fatal(err)
				}
			}
			_, h := usageWindow()
			post := func(user string, hour int64, extra string, code int) {
				body := fmt.Sprintf(`{"device":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","buckets":[{"hour":%d,"observed":1000,"protected":750,%s}]}`, hour, extra)
				if r := dashboardRequest(a, user, "POST", "/api/me/usage", body); r.Code != code {
					t.Fatalf("%s %d %s", user, r.Code, r.Body)
				}
			}
			post(owner.ID, h, `"received":200,"sent":100,"linode":301`, 400)
			post(owner.ID, h, `"received":200,"sent":100,"linode":200,"vultr":100`, 204)
			post(owner.ID, h, `"received":100,"sent":0,"linode":100`, 204)
			post(other.ID, h, `"received":50,"sent":1`, 204)
			post(other.ID, h-hourMS, `"received":9000,"hetzner":9000`, 204)
			for i := 1; i <= 11; i++ {
				post(fmt.Sprintf("u%02d", i), h, fmt.Sprintf(`"sent":%d,"hetzner":%d`, i, i), 204)
			}
			path := fmt.Sprintf("/api/admin/usage?from=%d&until=%d", h, h+hourMS)
			for id, want := range map[string]int{"": 401, owner.ID: 403, other.ID: 403} {
				if r := dashboardRequest(a, id, "GET", path, ""); r.Code != want {
					t.Fatal(r.Code)
				}
			}
			r := dashboardRequest(a, admin.ID, "GET", path, "")
			var result usageReport
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || len(result.Hours) != 1 || len(result.Top) != 10 {
				t.Fatal(r.Code, r.Body)
			}
			row := result.Hours[0]
			if row.Vultr != 100 || row.Hetzner != 66 || row.Linode != 200 || row.Received != 250 || row.Sent != 167 || row.Protected != 9750 {
				t.Fatal(row)
			}
			if result.Top[0].Email != owner.Email || result.Top[1].Email != other.Email || result.Top[9].Sent != 4 {
				t.Fatal(result.Top)
			}
		})
	}
}
