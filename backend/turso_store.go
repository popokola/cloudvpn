package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"
)

//go:embed turso-schema.sql
var tursoSchema string

type tursoStore struct {
	client       *tursoClient
	revision     int64
	blocked      error
	saved        store
	savedLogins  map[string]loginSession
	historyCount int
}

const storeStateSQL = "SELECT CAST(revision AS TEXT), commit_id FROM cloudvpn_store_state WHERE singleton = 1"

type tursoColumn struct{ name, definition string }

func (t *tursoStore) ensureColumns(ctx context.Context, table string, columns []tursoColumn) error {
	result, err := t.client.execute(ctx, statement("PRAGMA table_info("+table+")"))
	if err != nil {
		return err
	}
	existing := make(map[string]bool)
	for _, row := range result[0].Rows {
		if len(row) > 1 {
			if name, ok := row[1].Value.(string); ok {
				existing[name] = true
			}
		}
	}
	for _, column := range columns {
		if !existing[column.name] {
			query := "ALTER TABLE " + table + " ADD COLUMN " + column.name + " " + column.definition
			if _, err := t.client.execute(ctx, statement(query)); err != nil {
				return fmt.Errorf("migration de %s : %w", table, err)
			}
		}
	}
	return nil
}

func (t *tursoStore) load() (store, map[string]loginSession, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	var schema []tursoRequest
	for _, query := range strings.Split(tursoSchema, ";") {
		if query = strings.TrimSpace(query); query != "" {
			schema = append(schema, statement(query))
		}
	}
	if _, err := t.client.execute(ctx, schema...); err != nil {
		return store{}, nil, fmt.Errorf("schéma Turso : %w", err)
	}
	if err := t.migrateAccountColumns(ctx); err != nil {
		return store{}, nil, fmt.Errorf("migration des comptes Turso : %w", err)
	}

	for _, migration := range []struct {
		table   string
		columns []tursoColumn
	}{
		{"cloudvpn_usage", []tursoColumn{
			{"vultr_bytes", "INTEGER NOT NULL DEFAULT 0"},
			{"hetzner_bytes", "INTEGER NOT NULL DEFAULT 0"},
			{"linode_bytes", "INTEGER NOT NULL DEFAULT 0"},
		}},
		{"cloudvpn_login_sessions", []tursoColumn{
			{"device_id", "TEXT NOT NULL DEFAULT ''"},
			{"client", "TEXT NOT NULL DEFAULT ''"},
		}},
		{"cloudvpn_vps_sessions", []tursoColumn{
			{"shared_config", "TEXT NOT NULL DEFAULT '{}'"},
			{"destination_name", "TEXT NOT NULL DEFAULT ''"},
		}},
		{"cloudvpn_audit_log", []tursoColumn{
			{"hourly_usd", "REAL NOT NULL DEFAULT 0"},
			{"monthly_usd", "REAL NOT NULL DEFAULT 0"},
		}},
	} {
		if err := t.ensureColumns(ctx, migration.table, migration.columns); err != nil {
			return store{}, nil, err
		}
	}

	results, err := t.client.execute(ctx, statement("BEGIN"),
		statement(storeStateSQL),
		statement(`SELECT json_object(
			'ID',id,'FirstName',first_name,'LastName',last_name,'Email',email,
			'Admin',json(CASE is_admin WHEN 1 THEN 'true' ELSE 'false' END),
			'Disabled',json(CASE disabled WHEN 1 THEN 'true' ELSE 'false' END),
			'Salt',password_salt,'PasswordHash',password_hash,'Version',version,'Preferences',json(preferences)
		) FROM cloudvpn_users`),
		statement(`SELECT json_object(
			'Name',name,'OwnerID',owner_id,'Provider',provider,'Region',region,'DestinationName',destination_name,'ID',instance_id,
			'IP',ip_address,'Status',status,'Error',last_error,'ServerPublic',server_public_key,
			'ClientPrivate',client_private_key,'ClientPublic',client_public_key,'Created',created_at,
			'Expires',expires_at,'CheckAfter',check_after,'DeleteBy',delete_by,
			'Auto',json(CASE automatic WHEN 1 THEN 'true' ELSE 'false' END),'PingMS',ping_ms,'Shared',json(shared_config)
		) FROM cloudvpn_vps_sessions`),
		statement(`SELECT json_object(
			'at',occurred_at,'action',action,'name',vps_name,'destination',destination,
			'provider',provider,'owner',subject_email,'actor',actor_email,'hourly_usd',hourly_usd,'monthly_usd',monthly_usd
		) FROM cloudvpn_audit_log ORDER BY id`),
		statement(`SELECT json_object('Hash',token_hash,'DeviceID',device_id,'Client',client,'UserID',user_id,'Expires',expires_at)
			FROM cloudvpn_login_sessions`),
		statement("COMMIT"),
	)
	if err != nil {
		return store{}, nil, err
	}
	t.revision, _, err = readStoreState(results[1])
	if err != nil {
		return store{}, nil, err
	}
	users, err := decodeRows[account](results[2])
	if err != nil {
		return store{}, nil, err
	}
	sessions, err := decodeRows[Session](results[3])
	if err != nil {
		return store{}, nil, err
	}
	history, err := decodeRows[auditEvent](results[4])
	if err != nil {
		return store{}, nil, err
	}
	tokens, err := decodeRows[struct {
		Hash, UserID, DeviceID, Client string
		Expires                        time.Time
	}](results[5])
	if err != nil {
		return store{}, nil, err
	}
	db := store{Users: make(map[string]account), Sessions: make(map[string]Session), History: history}
	login := make(map[string]loginSession)
	for _, user := range users {
		db.Users[user.ID] = user
	}
	for _, session := range sessions {
		db.Sessions[session.Name] = session
	}
	for _, token := range tokens {
		login[token.Hash] = loginSession{userID: token.UserID, expires: token.Expires, deviceID: token.DeviceID, client: token.Client}
	}
	t.remember(db, login)
	return db, login, nil
}

func (t *tursoStore) migrateAccountColumns(ctx context.Context) error {
	columns, err := t.client.execute(ctx, statement("PRAGMA table_info(cloudvpn_users)"))
	if err != nil {
		return err
	}
	known := make(map[string]bool)
	for _, row := range columns[0].Rows {
		if len(row) > 1 {
			if name, ok := row[1].Value.(string); ok {
				known[name] = true
			}
		}
	}
	if !known["disabled"] {
		if _, err := t.client.execute(ctx, statement(`ALTER TABLE cloudvpn_users
			ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1))`)); err != nil {
			return err
		}
	}
	if !known["preferences"] {
		_, err = t.client.execute(ctx, statement(`ALTER TABLE cloudvpn_users
			ADD COLUMN preferences TEXT NOT NULL DEFAULT '{}'`))
	}
	return err
}

func readStoreState(result sqlResult) (int64, string, error) {
	if len(result.Rows) != 1 || len(result.Rows[0]) != 2 {
		return 0, "", errors.New("état Turso manquant")
	}
	value, okRevision := result.Rows[0][0].Value.(string)
	commit, okCommit := result.Rows[0][1].Value.(string)
	revision, err := strconv.ParseInt(value, 10, 64)
	if !okRevision || !okCommit || err != nil || revision < 0 {
		return 0, "", errors.New("état Turso invalide")
	}
	return revision, commit, nil
}

func decodeRows[T any](result sqlResult) ([]T, error) {
	values := make([]T, 0, len(result.Rows))
	for _, row := range result.Rows {
		if len(row) != 1 {
			return nil, errors.New("ligne Turso incomplète")
		}
		data, ok := row[0].Value.(string)
		if !ok {
			return nil, errors.New("ligne Turso invalide")
		}
		var value T
		if err := json.Unmarshal([]byte(data), &value); err != nil {
			return nil, fmt.Errorf("lecture des données Turso : %w", err)
		}
		values = append(values, value)
	}
	return values, nil
}

func (t *tursoStore) remember(db store, login map[string]loginSession) {
	t.saved.Users = maps.Clone(db.Users)
	t.saved.Sessions = maps.Clone(db.Sessions)
	t.savedLogins = maps.Clone(login)
	t.historyCount = len(db.History)
}

func dateValue(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func (t *tursoStore) changes(db store, login map[string]loginSession) []tursoRequest {
	var ops []tursoRequest
	for id, u := range db.Users {
		if p, ok := t.saved.Users[id]; ok && p.Version == u.Version && p.Preferences == u.Preferences {
			continue
		}
		ops = append(ops, statement(`INSERT INTO cloudvpn_users
			(id,first_name,last_name,email,is_admin,disabled,password_salt,password_hash,version,preferences)
			VALUES (?,?,?,?,?,?,?,?,?,json_object('theme',?,'provider',?,'location',?,'hours',?,'mode',?,'shared_rate_mbps',?,'vultr_budget_cents',?,'vultr_default_plan',?))
			ON CONFLICT(id) DO UPDATE SET first_name=excluded.first_name,last_name=excluded.last_name,
			email=excluded.email,is_admin=excluded.is_admin,disabled=excluded.disabled,password_salt=excluded.password_salt,
			password_hash=excluded.password_hash,version=excluded.version,preferences=excluded.preferences`,
			u.ID, u.FirstName, u.LastName, u.Email, u.Admin, u.Disabled,
			base64.StdEncoding.EncodeToString(u.Salt), base64.StdEncoding.EncodeToString(u.PasswordHash), u.Version,
			u.Preferences.Theme, u.Preferences.Provider, u.Preferences.Location, u.Preferences.Hours, u.Preferences.Mode, u.Preferences.SharedRateMbps,
			u.Preferences.VultrBudgetCents, u.Preferences.VultrDefaultPlan))
	}
	// Include locally recorded counters in the initial dashboard.json import.
	if t.revision == 0 && len(db.Usage) > 0 {
		first, last := usageWindow()
		for user, rows := range db.Usage {
			for key, row := range rows {
				device, _, _ := strings.Cut(key, "/")
				if usageDevice.MatchString(device) && row.valid(first, last) {
					ops = append(ops, usageStatement(user, device, row))
				}
			}
		}
	}
	for name, s := range db.Sessions {
		if p, ok := t.saved.Sessions[name]; ok && p == s {
			continue
		}
		sharedConfig, _ := json.Marshal(s.Shared)
		ops = append(ops, statement(`INSERT INTO cloudvpn_vps_sessions
			(name,owner_id,provider,region,destination_name,instance_id,ip_address,status,last_error,server_public_key,
			client_private_key,client_public_key,created_at,expires_at,check_after,delete_by,automatic,ping_ms,shared_config)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(name) DO UPDATE SET instance_id=excluded.instance_id,ip_address=excluded.ip_address,
			status=excluded.status,last_error=excluded.last_error,server_public_key=excluded.server_public_key,
			expires_at=excluded.expires_at,check_after=excluded.check_after,
			delete_by=excluded.delete_by,ping_ms=excluded.ping_ms,shared_config=excluded.shared_config`,
			s.Name, s.OwnerID, s.Provider, s.Region, s.DestinationName, s.ID, s.IP, s.Status, s.Error, s.ServerPublic,
			s.ClientPrivate, s.ClientPublic, dateValue(s.Created), dateValue(s.Expires), dateValue(s.CheckAfter),
			s.DeleteBy, s.Auto, s.PingMS, string(sharedConfig)))
	}
	for name := range t.saved.Sessions {
		if _, ok := db.Sessions[name]; !ok {
			ops = append(ops, statement("DELETE FROM cloudvpn_vps_sessions WHERE name=?", name))
		}
	}
	for hash, token := range login {
		if p, ok := t.savedLogins[hash]; ok && p == token {
			continue
		}
		ops = append(ops, statement(`INSERT INTO cloudvpn_login_sessions (token_hash,user_id,expires_at,device_id,client)
			VALUES (?,?,?,?,?) ON CONFLICT(token_hash) DO UPDATE SET expires_at=excluded.expires_at`,
			hash, token.userID, dateValue(token.expires), token.deviceID, token.client))
	}
	for hash := range t.savedLogins {
		if _, ok := login[hash]; !ok {
			ops = append(ops, statement("DELETE FROM cloudvpn_login_sessions WHERE token_hash=?", hash))
		}
	}
	for id := range t.saved.Users {
		if _, ok := db.Users[id]; !ok {
			ops = append(ops, statement("DELETE FROM cloudvpn_usage WHERE user_id=?", id), statement("DELETE FROM cloudvpn_users WHERE id=?", id))
		}
	}
	for _, event := range db.History[t.historyCount:] {
		ops = append(ops, statement(`INSERT INTO cloudvpn_audit_log
			(occurred_at,action,vps_name,destination,provider,subject_email,actor_email,hourly_usd,monthly_usd) VALUES (?,?,?,?,?,?,?,?,?)`,
			dateValue(event.At), event.Action, event.Name, event.Destination, event.Provider, event.Owner, event.Actor, event.HourlyUSD, event.MonthlyUSD))
	}
	return ops
}

func (t *tursoStore) save(db store, login map[string]loginSession) error {
	if t.blocked != nil {
		return t.blocked
	}
	if len(db.History) < t.historyCount {
		return errors.New("le journal Turso a changé")
	}
	ops := t.changes(db, login)
	if len(ops) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	stream := t.client.stream()
	defer func() {
		if stream.baton != "" {
			closeCtx, done := context.WithTimeout(context.Background(), 2*time.Second)
			defer done()
			_, _ = stream.call(closeCtx, tursoRequest{Type: "close"})
		}
	}()
	if _, err := stream.call(ctx, statement("PRAGMA foreign_keys=ON"), statement("BEGIN IMMEDIATE")); err != nil {
		return err
	}
	if stream.baton == "" {
		return errors.New("Turso n’a pas ouvert de transaction")
	}
	commitID := random()
	result, err := stream.call(ctx, statement(`UPDATE cloudvpn_store_state SET revision=revision+1, commit_id=?
		WHERE singleton=1 AND revision=?`, commitID, t.revision))
	if err != nil {
		return err
	}
	if result[0].Affected != 1 {
		t.blocked = errors.New("Turso a été modifié par une autre instance de CloudVPN : redémarrage nécessaire")
		return t.blocked
	}
	for len(ops) > 0 {
		size := min(len(ops), 100)
		if _, err := stream.call(ctx, ops[:size]...); err != nil {
			return err
		}
		ops = ops[size:]
	}
	if _, err := stream.call(ctx, statement("COMMIT"), tursoRequest{Type: "close"}); err != nil {
		if !t.confirmCommit(commitID) {
			t.blocked = fmt.Errorf("validation Turso incertaine, redémarrage nécessaire : %w", err)
			return t.blocked
		}
	}
	t.revision++
	t.remember(db, login)
	return nil
}

func (t *tursoStore) confirmCommit(id string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows, err := t.client.execute(ctx, statement(storeStateSQL))
	if err != nil {
		return false
	}
	revision, commit, err := readStoreState(rows[0])
	return err == nil && revision == t.revision+1 && commit == id
}
