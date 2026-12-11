# MC Server Panel

A self-hosted control panel for running, configuring and backing up Minecraft
servers across machines (laptop, Raspberry Pi, VDS). Clone the repo onto a
target machine, bring it up with Docker, and manage everything from a modern
**liquid-glass** web UI — cores, versions, worlds, plugins/mods, properties,
live console, metrics and config import/export.

<br>

## Highlights

| Area | What you get |
| --- | --- |
| **Cores** | Pick `vanilla`, `paper`, `purpur`, `fabric` or `forge` in the UI, choose a version, and the server jar is **downloaded automatically** from the official provider. |
| **Live versions** | Version lists are parsed straight from each provider (Mojang manifest, PaperMC, Purpur, Fabric meta, Forge promotions) and cached briefly — new releases appear with no code changes. |
| **Worlds** | A world registry decoupled from servers. Add worlds from a URL zip, a mounted path (USB/media), or generate fresh **with a chosen seed**. Assign a world to a server and it's **cloned** into the instance (a seed is applied as `level-seed`). |
| **Add-ons** | Upload plugins/mods/datapacks, **or browse Modrinth & CurseForge in-app** — results are filtered to the server's loader + version, **client-only mods are hidden** (server-incompatible content is excluded), filterable **by category**, and one click downloads and installs. Everything is **packed into exports**. |
| **Properties** | Edit `server.properties` (MOTD, difficulty, gamemode, PvP, view distance…) from a graphical form. |
| **Lifecycle** | Start / stop / restart, send console commands, stream logs live, see PID, RAM, CPU, players and uptime. |
| **Parallel + collisions** | Run multiple servers at once; the panel **warns on port conflicts** at config time and **blocks** a start that collides with a running server. |
| **Import / export** | One-click export to a portable **`.mcsp`** bundle (config + add-ons). Importing re-downloads the core and unpacks the add-ons. |
| **Realtime** | Server-Sent Events push status changes, metrics, console output and toast notifications (started / stopped / crashed). |
| **Audit & transparency** | Every action is recorded to an append-only audit log, visible in the UI. |
| **Auth** | Login required. The admin account is seeded from `.env` and can be changed in-app (stored hashed in Postgres). |

<br>

## Architecture

```
┌──────────────┐   HTTP/SSE    ┌────────────────────────────┐
│  React SPA   │ ───────────►  │  Go backend (net/http)     │
│ liquid glass │ ◄───────────  │  • auth (JWT, bcrypt)      │
└──────────────┘   events      │  • providers (core fetch)  │
                               │  • runner (java processes) │
                               │  • storage (data dir)      │
                               │  • audit + event bus       │
                               └─────────┬──────────┬───────┘
                                         │          │
                                    ┌────▼───┐  ┌───▼─────────┐
                                    │Postgres│  │ /data volume│
                                    └────────┘  │ servers,    │
                                                │ worlds,jars │
                                                └─────────────┘
```

- **Backend** — Go, standard-library HTTP router. Only two external deps:
  `pgx` (Postgres) and `golang.org/x/crypto` (bcrypt). JWT, SSE and storage are
  stdlib. The compiled SPA is embedded into the binary.
- **Frontend** — React + TypeScript + Vite. Custom liquid-glass design system
  (no UI framework).
- **State** — Postgres for metadata, a single `DATA_DIR` for jars / worlds /
  server working directories (easy to back up or mount as a volume).

<br>

## Quick start (Docker)

```bash
cp .env.example .env
# edit .env — set ADMIN_USER, ADMIN_PASSWORD and JWT_SECRET
docker compose up -d --build
```

Open **http://localhost:8080** and sign in with the admin credentials from
`.env`. Minecraft server ports `25565–25600` are published for parallel
instances (adjust the range in `docker-compose.yml`).

## Local development

```bash
# 1) Postgres
docker run -d --name mcpanel-pg -e POSTGRES_USER=mcpanel \
  -e POSTGRES_PASSWORD=mcpanel -e POSTGRES_DB=mcpanel -p 5432:5432 postgres:16-alpine

# 2) Backend (serves API on :8080)
export DATABASE_URL="postgres://mcpanel:mcpanel@localhost:5432/mcpanel?sslmode=disable"
export ADMIN_USER=admin ADMIN_PASSWORD=admin JWT_SECRET=dev-secret
go run ./cmd/server

# 3) Frontend dev server (proxies /api to :8080)
cd web && npm install && npm run dev    # http://localhost:5173
```

`java` must be on `PATH` (or set `JAVA_BIN`) for the panel to launch servers.

<br>

## The `.mcsp` format

A `.mcsp` file is a ZIP containing:

```
manifest.json      # loader, version, port, memory, jvm args, properties, addon list
addons/<kind>/...  # the actual plugin/mod jars
```

The **core jar is intentionally not bundled** — on import it is re-downloaded
from the provider for the recorded loader/version, keeping bundles small while
remaining fully reproducible. Worlds are managed separately via the registry.

<br>

## Configuration (`.env`)

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADMIN_USER` / `ADMIN_PASSWORD` | `admin` / `admin` | Bootstrap admin login (override in-app). |
| `JWT_SECRET` | — | Secret for signing session tokens. **Change it.** |
| `DATABASE_URL` | local dsn | Postgres connection string. |
| `DATA_DIR` | `./data` | Root for jars, worlds and server working dirs. |
| `HTTP_ADDR` | `:8080` | Listen address. |
| `JAVA_BIN` | `java` | Java executable used to launch servers. |
| `CURSEFORGE_API_KEY` | — | Optional. Enables the CurseForge browse tab (Modrinth needs no key). |

<br>

## Notes & limits

- Forge uses the official installer (`--installServer`); the panel runs it and
  auto-detects the generated launch target. Modern (1.17+) and legacy layouts
  are both handled.
- CPU/memory metrics are read from `/proc`, so live process stats are
  Linux-specific (the typical deployment target).
- The panel launches servers as child processes of its own container/host, so
  it needs a JRE available where it runs (the Docker image ships one).
