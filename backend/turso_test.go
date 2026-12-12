package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const sqlitePipeline = `
import json
import sqlite3
import sys

streams = {}
counter = 0

def encoded(value):
    if isinstance(value, str): return {"type": "text", "value": value}
    if isinstance(value, int): return {"type": "integer", "value": str(value)}
    if isinstance(value, float): return {"type": "float", "value": value}
    return {"type": "null"}

for line in sys.stdin:
    message = json.loads(line)
    baton = message.get("baton")
    if not baton:
        counter += 1
        baton = str(counter)
        streams[baton] = sqlite3.connect(sys.argv[1], isolation_level=None)
    con = streams[baton]
    results = []
    for req in message["requests"]:
        try:
            if req["type"] == "close":
                streams.pop(baton).close()
                baton = None
                response = {"type": "close"}
            else:
                stmt = req["stmt"]
                args = [int(arg["value"]) if arg["type"] == "integer" else arg.get("value")
                        for arg in stmt.get("args", [])]
                cur = con.execute(stmt["sql"], args)
                rows = [[encoded(v) for v in row] for row in cur.fetchall()]
                response = {"type": "execute", "result": {"rows": rows, "affected_row_count": max(0, cur.rowcount)}}
            results.append({"type": "ok", "response": response})
        except sqlite3.Error as error:
            results.append({"type": "error", "error": {"code": getattr(error, "sqlite_errorname", "SQLITE_ERROR")}})
    print(json.dumps({"baton": baton, "base_url": None, "results": results}), flush=True)
`

func localTurso(t *testing.T) *tursoClient {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 requis pour simuler Turso avec SQLite")
	}
	process := exec.Command(python, "-u", "-c", sqlitePipeline, filepath.Join(t.TempDir(), "local.sqlite"))
	writer, err := process.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := process.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		writer.Close()
		if err := process.Wait(); err != nil {
			t.Error(err)
		}
	})
	reader := bufio.NewReader(stdout)
	client, err := newTursoClient("libsql://test.turso.io", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.String() != "https://test.turso.io/v2/pipeline" || r.Header.Get("Authorization") != "Bearer test-token" {
			return nil, fmt.Errorf("requête de test inattendue")
		}
		var payload json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			return nil, err
		}
		if _, err := fmt.Fprintln(writer, string(payload)); err != nil {
			return nil, err
		}
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(line))}, nil
	})
	return client
}

func TestTursoMigrationAndLogin(t *testing.T) {
	a, owner, _, admin := testDashboard(t)
	now := time.Now().UTC()
	a.db.Sessions["cvpn-existing"] = Session{
		Name: "cvpn-existing", OwnerID: owner.ID, Provider: "linode", Region: "us-iad-2", DestinationName: "Washington DC",
		Created: now, Expires: now.Add(time.Hour), Status: "profile-ready", ClientPrivate: "fixture-private-key",
	}
	a.record(a.db.Sessions["cvpn-existing"], "created", owner.Email)
	a.db.History[len(a.db.History)-1].HourlyUSD = 0.0075
	a.db.History[len(a.db.History)-1].MonthlyUSD = 5
	if err := a.save(); err != nil {
		t.Fatal(err)
	}

	dbClient := localTurso(t)
	remote := &tursoStore{client: dbClient}
	if _, _, err := remote.load(); err != nil {
		t.Fatal(err)
	}
	a.turso = remote
	clear(a.login)
	if err := a.loadLocal(); err != nil {
		t.Fatal(err)
	}
	login := dashboardRequest(a, "", "POST", "/api/login?client=web", `{"email":"admin@example.net","password":"long-test-password"}`)
	if login.Code != http.StatusOK {
		t.Fatalf("connexion après migration : %d %s", login.Code, login.Body)
	}
	cookie := login.Result().Cookies()[0].Value
	if r := dashboardRequest(a, cookie, "POST", "/api/admin/users", `{"email":"new@example.net","password":"long-initial-password"}`); r.Code != http.StatusCreated {
		t.Fatalf("création du compte : %d %s", r.Code, r.Body)
	}

	restart := &tursoStore{client: dbClient}
	db, loginSessions, err := restart.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(db.Users) != 4 || db.Sessions["cvpn-existing"].ClientPrivate != "fixture-private-key" || len(db.History) != 3 {
		t.Fatalf("données non retrouvées : %d comptes, %d VPS, %d événements", len(db.Users), len(db.Sessions), len(db.History))
	}
	if destination(db.Sessions["cvpn-existing"]) != "Washington DC" || db.Sessions["cvpn-existing"].Region != "us-iad-2" {
		t.Fatal("la ville et le site Linode doivent être restaurés séparément")
	}
	if db.History[0].HourlyUSD != 0.0075 || db.History[0].MonthlyUSD != 5 {
		t.Fatal("les tarifs Linode doivent être restaurés")
	}
	if !db.Users[admin.ID].matchesPassword("long-test-password") ||
		loginSessions[loginKey(cookie)].userID != admin.ID {
		t.Fatal("compte ou connexion non restaurés")
	}
	if _, exists := loginSessions[cookie]; exists {
		t.Fatal("le cookie brut a été stocké")
	}
	pair := loginSessions[refreshPrefix+loginKey(cookie)]
	if pair.deviceID == "" || pair.client != "Navigateur web" {
		t.Fatal("métadonnées de connexion perdues")
	}
	a.db, a.login, a.turso = db, loginSessions, restart
	if r := dashboardRequest(a, cookie, "POST", "/api/logout", ""); r.Code != http.StatusNoContent {
		t.Fatalf("déconnexion : %d %s", r.Code, r.Body)
	}
	db, loginSessions, err = (&tursoStore{client: dbClient}).load()
	if err != nil || len(loginSessions) != 0 || db.History[len(db.History)-1].Action != "logout" {
		t.Fatal("déconnexion non enregistrée")
	}
}

func TestTursoRollsBackRejectedWrite(t *testing.T) {
	dbClient := localTurso(t)
	first := &tursoStore{client: dbClient}
	db, login, err := first.load()
	if err != nil {
		t.Fatal(err)
	}
	db.Users["admin"] = account{ID: "admin", Email: "admin@example.net", Admin: true}
	login["orphan"] = loginSession{userID: "missing", expires: time.Now().Add(time.Hour)}
	if err := first.save(db, login); err == nil {
		t.Fatal("clé étrangère invalide acceptée")
	}
	second := &tursoStore{client: dbClient}
	snapshot, _, err := second.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Users) != 0 || second.revision != 0 {
		t.Fatal("écriture partielle conservée")
	}
	delete(login, "orphan")
	if err := first.save(db, login); err != nil {
		t.Fatal(err)
	}
	snapshot.Users["stale"] = account{ID: "stale", Email: "stale@example.net"}
	if err := second.save(snapshot, nil); err == nil {
		t.Fatal("une autre instance a écrasé l’état distant")
	}
}

func TestTursoAccountColumnsMigration(t *testing.T) {
	client := localTurso(t)
	legacy := strings.Replace(tursoSchema,
		"    disabled INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),\n", "", 1)
	legacy = strings.Replace(legacy, "CHECK (version >= 0),\n    preferences TEXT NOT NULL DEFAULT '{}'", "CHECK (version >= 0)", 1)
	legacy = strings.Replace(legacy, "    destination_name TEXT NOT NULL DEFAULT '',\n", "", 1)
	legacy = strings.Replace(legacy, "    shared_config TEXT NOT NULL DEFAULT '{}',\n", "", 1)
	for _, query := range strings.Split(legacy, ";") {
		if query = strings.TrimSpace(query); query != "" {
			if _, err := client.execute(t.Context(), statement(query)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := client.execute(t.Context(), statement(`INSERT INTO cloudvpn_users
		(id,first_name,last_name,email,is_admin,password_salt,password_hash,version)
		VALUES ('legacy','','','legacy@example.net',0,'','',0)`)); err != nil {
		t.Fatal(err)
	}
	stored := &tursoStore{client: client}
	db, login, err := stored.load()
	if err != nil || db.Users["legacy"].Disabled {
		t.Fatalf("old account was not migrated as active: %v", err)
	}
	a := &dashboard{db: db, login: login, turso: stored, host: "127.0.0.1:8080", local: true}
	a.login[loginKey("legacy")] = loginSession{userID: "legacy", expires: time.Now().Add(time.Hour)}
	w := dashboardRequest(a, "legacy", "PATCH", "/api/me/preferences", `{"theme":"dark","provider":"vultr","location":"ams","hours":"4"}`)
	if w.Code != http.StatusNoContent {
		t.Fatalf("préférences : %d %s", w.Code, w.Body)
	}
	restart := &tursoStore{client: client}
	db, login, err = restart.load()
	if err != nil {
		t.Fatal(err)
	}
	if got := db.Users["legacy"].Preferences; got.Theme != "dark" || got.Provider != "vultr" || got.Location != "ams" || got.Hours != "4" {
		t.Fatalf("préférences perdues : %+v", got)
	}
	legacyAccount := db.Users["legacy"]
	legacyAccount.Disabled = true
	legacyAccount.Version++
	db.Users["legacy"] = legacyAccount
	if err := restart.save(db, login); err != nil {
		t.Fatal(err)
	}
	db, login, err = restart.load()
	if err != nil || !db.Users["legacy"].Disabled {
		t.Fatalf("disabled status not persisted: %v", err)
	}
	delete(db.Users, "legacy")
	if err := restart.save(db, login); err != nil {
		t.Fatal(err)
	}
	db, _, err = (&tursoStore{client: client}).load()
	if err != nil || len(db.Users) != 0 {
		t.Fatalf("account deletion not persisted: %v", err)
	}
}

func TestTursoSharedProfilesPersist(t *testing.T) {
	a, owner, _, admin, server, token := sharedFixture(t)
	client := localTurso(t)
	a.turso = &tursoStore{client: client}
	if _, _, err := a.turso.load(); err != nil {
		t.Fatal(err)
	}
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	if got := dashboardRequest(a, owner.ID, http.MethodPatch, "/api/me/preferences", `{"vultr_budget_cents":125}`).Code; got != http.StatusForbidden {
		t.Fatalf("client changed the admin-only default: %d", got)
	}
	if got := dashboardRequest(a, admin.ID, http.MethodPatch, "/api/me/preferences", `{"shared_rate_mbps":18,"vultr_budget_cents":125,"vultr_default_plan":"vc2-1c-1gb"}`).Code; got != http.StatusNoContent {
		t.Fatalf("saving the administrator default failed: %d", got)
	}
	agentRequest(a, server, token, "")
	if got := dashboardRequest(a, owner.ID, http.MethodPost, "/api/sessions/"+server.Name+"/join", "{}").Code; got != http.StatusAccepted {
		t.Fatalf("join failed: %d", got)
	}
	snapshot, _, err := (&tursoStore{client: client}).load()
	if err != nil || snapshot.Sessions[server.Name] != a.db.Sessions[server.Name] {
		t.Fatalf("shared configuration did not survive a database reload: %v", err)
	}
	if snapshot.Users[admin.ID].Preferences.SharedRateMbps != 18 {
		t.Fatal("administrator default rate did not survive a database reload")
	}
	if got := snapshot.Users[admin.ID].Preferences.vultrPolicy(); got != (vultrPolicy{125, "vc2-1c-1gb"}) {
		t.Fatalf("Vultr settings did not survive a database reload: %+v", got)
	}
}
