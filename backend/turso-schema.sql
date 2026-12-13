CREATE TABLE IF NOT EXISTS cloudvpn_store_state (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    revision INTEGER NOT NULL CHECK (revision >= 0),
    commit_id TEXT NOT NULL
);

INSERT OR IGNORE INTO cloudvpn_store_state (singleton, revision, commit_id)
VALUES (1, 0, '');

CREATE TABLE IF NOT EXISTS cloudvpn_users (
    id TEXT PRIMARY KEY NOT NULL,
    first_name TEXT NOT NULL,
    last_name TEXT NOT NULL,
    email TEXT NOT NULL COLLATE NOCASE UNIQUE,
    is_admin INTEGER NOT NULL CHECK (is_admin IN (0, 1)),
    disabled INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    password_salt TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version >= 0),
    preferences TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS cloudvpn_login_sessions (
    token_hash TEXT PRIMARY KEY NOT NULL,
    device_id TEXT NOT NULL DEFAULT '',
    client TEXT NOT NULL DEFAULT '',
    user_id TEXT NOT NULL REFERENCES cloudvpn_users (id) ON DELETE CASCADE,
    expires_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS cloudvpn_login_sessions_user
ON cloudvpn_login_sessions (user_id);

CREATE TABLE IF NOT EXISTS cloudvpn_vps_sessions (
    name TEXT PRIMARY KEY NOT NULL,
    owner_id TEXT NOT NULL REFERENCES cloudvpn_users (id),
    provider TEXT NOT NULL,
    region TEXT NOT NULL,
    destination_name TEXT NOT NULL DEFAULT '',
    instance_id TEXT NOT NULL,
    ip_address TEXT NOT NULL,
    status TEXT NOT NULL,
    last_error TEXT NOT NULL,
    server_public_key TEXT NOT NULL,
    client_private_key TEXT NOT NULL,
    client_public_key TEXT NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    check_after TEXT NOT NULL,
    delete_by TEXT NOT NULL,
    automatic INTEGER NOT NULL CHECK (automatic IN (0, 1)),
    shared_config TEXT NOT NULL DEFAULT '{}',
    ping_ms REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS cloudvpn_vps_sessions_owner
ON cloudvpn_vps_sessions (owner_id);

CREATE TABLE IF NOT EXISTS cloudvpn_audit_log (
    id INTEGER PRIMARY KEY,
    occurred_at TEXT NOT NULL,
    action TEXT NOT NULL,
    vps_name TEXT NOT NULL,
    destination TEXT NOT NULL,
    provider TEXT NOT NULL,
    subject_email TEXT NOT NULL,
    actor_email TEXT NOT NULL,
    hourly_usd REAL NOT NULL DEFAULT 0,
    monthly_usd REAL NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS cloudvpn_usage (
    user_id TEXT NOT NULL REFERENCES cloudvpn_users (id) ON DELETE CASCADE,
    hour INTEGER NOT NULL,
    device TEXT NOT NULL,
    received INTEGER NOT NULL,
    sent INTEGER NOT NULL,
    protected_ms INTEGER NOT NULL,
    observed_ms INTEGER NOT NULL,
    vultr_bytes INTEGER NOT NULL DEFAULT 0,
    hetzner_bytes INTEGER NOT NULL DEFAULT 0,
    linode_bytes INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, hour, device)
);

CREATE INDEX IF NOT EXISTS cloudvpn_usage_hour ON cloudvpn_usage (hour);
