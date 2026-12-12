package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestAccountUsage(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("turso=%t", remote), func(t *testing.T) {
			a, user, other, _ := testDashboard(t)
			if remote {
				a.turso = &tursoStore{client: localTurso(t)}
				if _, _, err := a.turso.load(); err != nil {
					t.Fatal(err)
				}
				if err := a.save(); err != nil {
					t.Fatal(err)
				}
			}
			_, hour := usageWindow()
			first := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			second := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
			path := "/api/me/usage"
			post := func(device string, n int64, code int) {
				body := fmt.Sprintf(`{"device":"%s","buckets":[{"hour":%d,"received":%d,"sent":10,"observed":1000,"protected":800}]}`, device, hour, n)
				res := dashboardRequest(a, user.ID, "POST", path, body)
				if res.Code != code {
					t.Fatalf("post: %d %s", res.Code, res.Body)
				}
			}
			post(first, 20, 204)
			post(first, 25, 204)
			post(first, 25, 204)
			post(first, 15, 204)
			post(second, 8, 204)
			post(first, -1, 400)
			if !remote {
				if err := a.loadLocal(); err != nil {
					t.Fatal(err)
				}
			}
			for except, want := range map[string]int64{"": 33, first: 8, second: 25} {
				res := dashboardRequest(a, user.ID, "GET", path+"?except="+except, "")
				var rows []usageBucket
				if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].Received != want {
					t.Fatalf("read: %d %s", res.Code, res.Body)
				}
			}
			if r := dashboardRequest(a, other.ID, "GET", path, ""); r.Code != 200 || r.Body.String() != "[]\n" {
				t.Fatal("cross-account data")
			}
			if r := dashboardRequest(a, "", "GET", path, ""); r.Code != 401 {
				t.Fatal("authentication")
			}
		})
	}
}
