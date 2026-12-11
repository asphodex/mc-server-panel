package api

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"

	"mc-server-panel/internal/audit"
	"mc-server-panel/internal/auth"
	"mc-server-panel/internal/config"
	"mc-server-panel/internal/events"
	"mc-server-panel/internal/providers"
	"mc-server-panel/internal/registry"
	"mc-server-panel/internal/runner"
	"mc-server-panel/internal/storage"
	"mc-server-panel/internal/store"
	"mc-server-panel/internal/studio"
)

// App bundles all dependencies and exposes the HTTP handler.
type App struct {
	Cfg       *config.Config
	Store     *store.Store
	Auth      *auth.Service
	Runner    *runner.Manager
	Providers *providers.Registry
	Mods      *registry.Registry
	Storage   *storage.Storage
	Bus       *events.Bus
	Audit     *audit.Logger
	StudioWS  *studio.Workspace
	Agent     *studio.Agent
	Caches    *studio.CacheStore
	WebFS     fs.FS // embedded SPA assets (may be nil in dev)
}

// Handler builds the top-level HTTP handler with routing and middleware.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public endpoints.
	mux.HandleFunc("POST /api/login", a.handleLogin)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Authenticated API mux.
	api := http.NewServeMux()
	api.HandleFunc("GET /api/me", a.handleMe)
	api.HandleFunc("POST /api/account", a.handleChangeCredentials)

	api.HandleFunc("GET /api/dashboard", a.handleDashboard)
	api.HandleFunc("GET /api/events", a.handleEvents)
	api.HandleFunc("GET /api/audit", a.handleAudit)
	api.HandleFunc("DELETE /api/audit", a.handleClearAudit)

	api.HandleFunc("GET /api/loaders", a.handleLoaders)
	api.HandleFunc("GET /api/loaders/{loader}/versions", a.handleVersions)

	api.HandleFunc("GET /api/servers", a.handleListServers)
	api.HandleFunc("POST /api/servers", a.handleCreateServer)
	api.HandleFunc("GET /api/servers/{id}", a.handleGetServer)
	api.HandleFunc("PUT /api/servers/{id}", a.handleUpdateServer)
	api.HandleFunc("DELETE /api/servers/{id}", a.handleDeleteServer)
	api.HandleFunc("POST /api/servers/{id}/start", a.handleStartServer)
	api.HandleFunc("POST /api/servers/{id}/stop", a.handleStopServer)
	api.HandleFunc("POST /api/servers/{id}/command", a.handleCommand)
	api.HandleFunc("GET /api/servers/{id}/console", a.handleConsole)
	api.HandleFunc("POST /api/servers/{id}/install-core", a.handleInstallCore)
	api.HandleFunc("GET /api/servers/{id}/export", a.handleExportServer)
	api.HandleFunc("GET /api/servers/{id}/client-pack", a.handleClientPack)

	api.HandleFunc("GET /api/servers/{id}/addons", a.handleListAddons)
	api.HandleFunc("POST /api/servers/{id}/addons", a.handleUploadAddon)
	api.HandleFunc("PUT /api/servers/{id}/addons/{addonId}", a.handleUpdateAddon)
	api.HandleFunc("DELETE /api/servers/{id}/addons/{addonId}", a.handleDeleteAddon)

	api.HandleFunc("GET /api/servers/{id}/modpacks", a.handleListModpacks)
	api.HandleFunc("GET /api/servers/{id}/modpacks/search", a.handleSearchModpacks)
	api.HandleFunc("GET /api/servers/{id}/modpacks/versions", a.handleModpackVersions)
	api.HandleFunc("POST /api/servers/{id}/modpacks", a.handleInstallModpack)
	api.HandleFunc("POST /api/servers/{id}/modpacks/{packId}/retry", a.handleRetryModpack)
	api.HandleFunc("DELETE /api/servers/{id}/modpacks/{packId}", a.handleDeleteModpack)

	api.HandleFunc("GET /api/mod-sources", a.handleModSources)
	api.HandleFunc("GET /api/servers/{id}/mods/categories", a.handleModCategories)
	api.HandleFunc("GET /api/servers/{id}/mods/search", a.handleSearchMods)
	api.HandleFunc("POST /api/servers/{id}/mods/install", a.handleInstallMod)

	api.HandleFunc("GET /api/servers/{id}/resourcepacks/search", a.handleSearchResourcePacks)
	api.HandleFunc("POST /api/servers/{id}/resourcepack", a.handleSetResourcePack)
	api.HandleFunc("DELETE /api/servers/{id}/resourcepack", a.handleClearResourcePack)

	api.HandleFunc("GET /api/servers/{id}/whitelist", a.handleServerWhitelist)
	api.HandleFunc("POST /api/servers/{id}/whitelist", a.handleAddServerWhitelist)
	api.HandleFunc("DELETE /api/servers/{id}/whitelist/{entryId}", a.handleDeleteServerWhitelist)

	api.HandleFunc("GET /api/whitelist", a.handleListGlobalWhitelist)
	api.HandleFunc("POST /api/whitelist", a.handleAddGlobalWhitelist)
	api.HandleFunc("DELETE /api/whitelist/{entryId}", a.handleDeleteGlobalWhitelist)

	api.HandleFunc("GET /api/security/logins", a.handleSecurityLogins)
	api.HandleFunc("DELETE /api/security/bans/{ip}", a.handleUnbanIP)
	api.HandleFunc("DELETE /api/security/attempts", a.handleClearLoginAttempts)

	api.HandleFunc("GET /api/studio/llm", a.handleStudioLLMGet)
	api.HandleFunc("PUT /api/studio/llm", a.handleStudioLLMPut)
	api.HandleFunc("GET /api/studio/search", a.handleStudioSearchGet)
	api.HandleFunc("PUT /api/studio/search", a.handleStudioSearchPut)
	api.HandleFunc("GET /api/studio/caches", a.handleStudioCaches)
	api.HandleFunc("POST /api/studio/caches/export", a.handleStudioCacheExport)
	api.HandleFunc("POST /api/studio/caches/upload", a.handleStudioCacheUpload)
	api.HandleFunc("POST /api/studio/caches/{name}/import", a.handleStudioCacheImport)
	api.HandleFunc("DELETE /api/studio/caches/{name}", a.handleStudioCacheDelete)
	api.HandleFunc("GET /api/studio/caches/{name}/download", a.handleStudioCacheDownload)

	api.HandleFunc("GET /api/studio/mods", a.handleStudioList)
	api.HandleFunc("POST /api/studio/mods", a.handleStudioCreate)
	api.HandleFunc("GET /api/studio/mods/{id}", a.handleStudioGet)
	api.HandleFunc("PUT /api/studio/mods/{id}", a.handleStudioUpdate)
	api.HandleFunc("DELETE /api/studio/mods/{id}", a.handleStudioDelete)
	api.HandleFunc("GET /api/studio/mods/{id}/messages", a.handleStudioMessages)
	api.HandleFunc("POST /api/studio/mods/{id}/chat", a.handleStudioChat)
	api.HandleFunc("POST /api/studio/mods/{id}/stop", a.handleStudioStop)
	api.HandleFunc("POST /api/studio/mods/{id}/clear", a.handleStudioClear)
	api.HandleFunc("POST /api/studio/mods/{id}/compact", a.handleStudioCompact)
	api.HandleFunc("GET /api/studio/mods/{id}/stream", a.handleStudioStream)
	api.HandleFunc("GET /api/studio/mods/{id}/files", a.handleStudioFiles)
	api.HandleFunc("GET /api/studio/mods/{id}/file", a.handleStudioFileGet)
	api.HandleFunc("PUT /api/studio/mods/{id}/file", a.handleStudioFilePut)
	api.HandleFunc("POST /api/studio/mods/{id}/build", a.handleStudioBuild)
	api.HandleFunc("GET /api/studio/mods/{id}/builds", a.handleStudioBuilds)
	api.HandleFunc("GET /api/studio/mods/{id}/download", a.handleStudioDownload)
	api.HandleFunc("POST /api/studio/mods/{id}/docs/fetch", a.handleStudioDocsFetch)
	api.HandleFunc("POST /api/studio/mods/{id}/links", a.handleStudioLink)
	api.HandleFunc("DELETE /api/studio/mods/{id}/links/{serverId}", a.handleStudioUnlink)

	api.HandleFunc("POST /api/import", a.handleImportServer)

	api.HandleFunc("GET /api/worlds", a.handleListWorlds)
	api.HandleFunc("POST /api/worlds", a.handleCreateWorld)
	api.HandleFunc("DELETE /api/worlds/{id}", a.handleDeleteWorld)

	// Wrap authed mux with auth middleware.
	authed := a.Auth.Middleware(api)

	mux.Handle("/api/", authed)

	// SPA / static assets.
	if a.WebFS != nil {
		mux.Handle("/", a.spaHandler())
	}

	return withCORS(mux)
}

// spaHandler serves embedded frontend assets, falling back to index.html for
// client-side routes.
func (a *App) spaHandler() http.Handler {
	fileServer := http.FileServer(http.FS(a.WebFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		if _, err := fs.Stat(a.WebFS, path); err != nil {
			// Unknown path -> serve SPA entry point.
			r2 := new(http.Request)
			*r2 = *r
			r2.URL.Path = "/"
			b, err := fs.ReadFile(a.WebFS, "index.html")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(b)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization,Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

func (a *App) actor(ctx context.Context) string { return auth.UserFromContext(ctx) }
