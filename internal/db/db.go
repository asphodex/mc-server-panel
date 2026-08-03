package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DB wraps a pgx connection pool.
type DB struct {
	Pool *pgxpool.Pool
}

// Connect opens a pool, retrying for a while so the app can start alongside a
// freshly-booted Postgres container.
func Connect(ctx context.Context, url string) (*DB, error) {
	var pool *pgxpool.Pool
	var err error
	deadline := time.Now().Add(60 * time.Second)
	for {
		pool, err = pgxpool.New(ctx, url)
		if err == nil {
			pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = pool.Ping(pingCtx)
			cancel()
			if err == nil {
				return &DB{Pool: pool}, nil
			}
			pool.Close()
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("connect postgres: %w", err)
		}
		time.Sleep(2 * time.Second)
	}
}

// Migrate applies the embedded schema. It is idempotent.
func (d *DB) Migrate(ctx context.Context) error {
	_, err := d.Pool.Exec(ctx, schema)
	return err
}

// Close releases the pool.
func (d *DB) Close() { d.Pool.Close() }

const schema = `
CREATE TABLE IF NOT EXISTS servers (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    loader          TEXT NOT NULL,
    mc_version      TEXT NOT NULL,
    loader_version  TEXT NOT NULL DEFAULT '',
    port            INTEGER NOT NULL DEFAULT 25565,
    memory_mb       INTEGER NOT NULL DEFAULT 2048,
    jvm_args        TEXT NOT NULL DEFAULT '',
    world_id        TEXT,
    core_jar        TEXT NOT NULL DEFAULT '',
    properties      JSONB NOT NULL DEFAULT '{}',
    auto_restart    BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS worlds (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    mc_version  TEXT NOT NULL DEFAULT '',
    source      TEXT NOT NULL DEFAULT 'upload',
    size_bytes  BIGINT NOT NULL DEFAULT 0,
    notes       TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS addons (
    id          TEXT PRIMARY KEY,
    server_id   TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    filename    TEXT NOT NULL,
    kind        TEXT NOT NULL DEFAULT 'plugin',
    source_url  TEXT NOT NULL DEFAULT '',
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    size_bytes  BIGINT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS audit_log (
    id      BIGSERIAL PRIMARY KEY,
    ts      TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor   TEXT NOT NULL DEFAULT '',
    action  TEXT NOT NULL,
    target  TEXT NOT NULL DEFAULT '',
    details JSONB NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS login_attempts (
    id       BIGSERIAL PRIMARY KEY,
    ip       TEXT NOT NULL,
    username TEXT NOT NULL DEFAULT '',
    ts       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS ip_bans (
    ip         TEXT PRIMARY KEY,
    banned_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    reason     TEXT NOT NULL DEFAULT ''
);

-- Panel-managed whitelist; server_id='' marks the global list applied to all
-- servers. The panel produces each server's whitelist.json from these rows.
CREATE TABLE IF NOT EXISTS whitelist_entries (
    id         TEXT PRIMARY KEY,
    server_id  TEXT NOT NULL DEFAULT '',
    name       TEXT NOT NULL,
    uuid       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit_log (ts DESC);
CREATE INDEX IF NOT EXISTS idx_addons_server ON addons (server_id);
CREATE INDEX IF NOT EXISTS idx_login_attempts_ip ON login_attempts (ip, ts DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_whitelist_name ON whitelist_entries (server_id, lower(name));

-- Additive migrations (idempotent).
ALTER TABLE worlds ADD COLUMN IF NOT EXISTS seed TEXT NOT NULL DEFAULT '';
ALTER TABLE addons ADD COLUMN IF NOT EXISTS environment TEXT NOT NULL DEFAULT '';
`
