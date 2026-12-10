package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestAdminAccountControls(t *testing.T) {
	a, owner, other, admin := testDashboard(t)
	const password = "test-temporary-password"
	if err := owner.setPassword(password); err != nil {
		t.Fatal(err)
	}
	a.db.Users[owner.ID] = owner
	target := "/api/admin/users/" + owner.ID
	adminPath := "/api/admin/users/" + admin.ID

	for _, tc := range []struct {
		who, method, path, body string
		want                    int
	}{
		{other.ID, "PATCH", target, `{"disabled":true}`, 403},
		{admin.ID, "PATCH", adminPath, `{"disabled":true}`, 403},
		{admin.ID, "DELETE", adminPath, "", 403},
		{admin.ID, "PATCH", target, `{}`, 400},
		{admin.ID, "PATCH", target, `{"disabled":true}`, 200},
		{owner.ID, "GET", "/api/me", "", 401},
		{"", "POST", "/api/login", `{"email":"owner@example.net","password":"test-temporary-password"}`, 403},
		{admin.ID, "PATCH", target, `{"disabled":false}`, 200},
		{owner.ID, "GET", "/api/me", "", 401},
		{"", "POST", "/api/login", `{"email":"owner@example.net","password":"test-temporary-password"}`, 200},
	} {
		got := dashboardRequest(a, tc.who, tc.method, tc.path, tc.body)
		if got.Code != tc.want {
			t.Fatalf("%s %s: got %d, want %d: %s", tc.method, tc.path, got.Code, tc.want, got.Body)
		}
	}
	a.db.Sessions["cvpn-owned"] = Session{Name: "cvpn-owned", OwnerID: owner.ID}
	if got := dashboardRequest(a, admin.ID, "DELETE", target, ""); got.Code != 409 {
		t.Fatalf("delete with session: %d %s", got.Code, got.Body)
	}
	delete(a.db.Sessions, "cvpn-owned")
	if got := dashboardRequest(a, admin.ID, "DELETE", target, ""); got.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", got.Code, got.Body)
	}
	if _, exists := a.db.Users[owner.ID]; exists {
		t.Fatal("account was not removed")
	}
	for _, login := range a.login {
		if login.userID == owner.ID {
			t.Fatal("deleted user's login remains")
		}
	}
	if a.db.History[len(a.db.History)-1].Action != "account-deleted" {
		t.Fatal("deletion was not audited")
	}
}

func TestAdminListFiltersAndPagination(t *testing.T) {
	a, owner, other, admin := testDashboard(t)
	owner.FirstName, owner.LastName, owner.Disabled = "Marie", "Martin", true
	a.db.Users[owner.ID] = owner
	a.db.History = []auditEvent{
		{At: time.Now().Add(-48 * time.Hour), Action: "provision-error", Provider: "vultr", Name: "cvpn-test-old", Owner: owner.Email},
		{At: time.Now(), Action: "created", Provider: "hetzner", Name: "cvpn-test-hetzner", Owner: owner.Email},
		{At: time.Now(), Action: "create-rejected", Provider: "vultr", Name: "cvpn-test-new", Owner: owner.Email},
		{At: time.Now(), Action: "delete-error", Provider: "vultr", Name: "cvpn-test-latest", Owner: owner.Email},
		{At: time.Now(), Action: "logout", Owner: other.Email},
	}

	getUsers := func(query string) (pageInfo, []accountView) {
		t.Helper()
		w := dashboardRequest(a, admin.ID, "GET", "/api/admin/users?"+query, "")
		var result struct {
			pageInfo
			Users []accountView
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); w.Code != 200 || err != nil {
			t.Fatalf("users: %d %s", w.Code, w.Body)
		}
		return result.pageInfo, result.Users
	}

	p, users := getUsers("status=disabled&q=MARIE+MARTIN")
	if p.Total != 1 || len(users) != 1 || users[0].ID != owner.ID {
		t.Fatalf("unexpected filtered users: %+v %+v", p, users)
	}
	p, users = getUsers("role=user&limit=1&page=80")
	if p.Total != 2 || p.Page != 1 || p.HasMore || len(users) != 1 || users[0].Admin {
		t.Fatalf("unexpected users page: %+v %+v", p, users)
	}

	for page, want := range []string{"cvpn-test-latest", "cvpn-test-new"} {
		url := "/api/admin/history?category=errors&provider=vultr&period=24h&q=owner&limit=1"
		if page == 1 {
			url += "&page=1"
		}
		w := dashboardRequest(a, admin.ID, "GET", url, "")
		var result struct {
			pageInfo
			Events []auditEvent
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); w.Code != 200 || err != nil {
			t.Fatalf("history: %d %s", w.Code, w.Body)
		}
		if result.Total != 2 || result.Page != page || result.HasMore != (page == 0) || len(result.Events) != 1 || result.Events[0].Name != want {
			t.Fatalf("unexpected history page: %+v", result)
		}
	}
}
