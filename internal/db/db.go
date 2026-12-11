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

-- Mod Studio: agent-built mods/plugins with a chat history per mod.
CREATE TABLE IF NOT EXISTS studio_mods (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    platform    TEXT NOT NULL,
    mc_version  TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'draft',
    jar_path    TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Chat history: content is a JSON array of blocks
-- (text | reasoning | tool_call | tool_result | summary).
CREATE TABLE IF NOT EXISTS studio_messages (
    id      BIGSERIAL PRIMARY KEY,
    mod_id  TEXT NOT NULL REFERENCES studio_mods(id) ON DELETE CASCADE,
    role    TEXT NOT NULL,
    content JSONB NOT NULL DEFAULT '[]',
    ts      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS studio_builds (
    id       BIGSERIAL PRIMARY KEY,
    mod_id   TEXT NOT NULL REFERENCES studio_mods(id) ON DELETE CASCADE,
    ok       BOOLEAN NOT NULL,
    log      TEXT NOT NULL DEFAULT '',
    jar_path TEXT NOT NULL DEFAULT '',
    ts       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A linked server receives the mod jar on every successful build.
CREATE TABLE IF NOT EXISTS studio_links (
    mod_id    TEXT NOT NULL REFERENCES studio_mods(id) ON DELETE CASCADE,
    server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    PRIMARY KEY (mod_id, server_id)
);

-- Downloaded platform documentation, indexed for the agent's full-text search.
CREATE TABLE IF NOT EXISTS docs_pages (
    id       BIGSERIAL PRIMARY KEY,
    platform TEXT NOT NULL,
    version  TEXT NOT NULL,
    path     TEXT NOT NULL,
    title    TEXT NOT NULL DEFAULT '',
    content  TEXT NOT NULL,
    tsv      tsvector GENERATED ALWAYS AS (to_tsvector('english', title || ' ' || content)) STORED
);

-- An installed Modrinth modpack. Its mods are addons rows carrying this id, so
-- a collection stays editable and separate from individually installed mods.
-- "files" lists the non-addon files (configs, overrides) the pack wrote, so
-- removing the pack can clean them up again.
CREATE TABLE IF NOT EXISTS modpacks (
    id             TEXT PRIMARY KEY,
    server_id      TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    source         TEXT NOT NULL DEFAULT 'modrinth',
    project_id     TEXT NOT NULL DEFAULT '',
    version_id     TEXT NOT NULL DEFAULT '',
    version_name   TEXT NOT NULL DEFAULT '',
    summary        TEXT NOT NULL DEFAULT '',
    icon_url       TEXT NOT NULL DEFAULT '',
    mc_version     TEXT NOT NULL DEFAULT '',
    loader         TEXT NOT NULL DEFAULT '',
    loader_version TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT 'ready',
    error          TEXT NOT NULL DEFAULT '',
    progress       INTEGER NOT NULL DEFAULT 0,
    total          INTEGER NOT NULL DEFAULT 0,
    files          JSONB NOT NULL DEFAULT '[]',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit_log (ts DESC);
CREATE INDEX IF NOT EXISTS idx_modpacks_server ON modpacks (server_id);
CREATE INDEX IF NOT EXISTS idx_studio_messages_mod ON studio_messages (mod_id, id);
CREATE INDEX IF NOT EXISTS idx_studio_builds_mod ON studio_builds (mod_id, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_docs_pages_path ON docs_pages (platform, version, path);
CREATE INDEX IF NOT EXISTS idx_docs_pages_tsv ON docs_pages USING GIN (tsv);
CREATE INDEX IF NOT EXISTS idx_addons_server ON addons (server_id);
CREATE INDEX IF NOT EXISTS idx_login_attempts_ip ON login_attempts (ip, ts DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_whitelist_name ON whitelist_entries (server_id, lower(name));

-- Additive migrations (idempotent).
ALTER TABLE worlds ADD COLUMN IF NOT EXISTS seed TEXT NOT NULL DEFAULT '';
ALTER TABLE addons ADD COLUMN IF NOT EXISTS environment TEXT NOT NULL DEFAULT '';
ALTER TABLE addons ADD COLUMN IF NOT EXISTS modpack_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_addons_modpack ON addons (modpack_id);
`
