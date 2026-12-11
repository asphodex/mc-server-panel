package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"mc-server-panel/internal/studio"
)

// Toolchain cache endpoints. Exports/imports move hundreds of megabytes, so
// they run in the background and report through the event bus; the UI refreshes
// its list when the notification arrives.

func (a *App) handleStudioCaches(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Caches.Status())
}

func (a *App) handleStudioCacheExport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform  string `json:"platform"`
		MCVersion string `json:"mcVersion"`
	}
	if err := readJSON(r, &body); err != nil || body.Platform == "" || body.MCVersion == "" {
		writeErr(w, http.StatusBadRequest, "platform and mcVersion are required")
		return
	}
	actor := a.actor(r.Context())
	go func() {
		if err := a.Caches.Export(body.Platform, body.MCVersion); err != nil {
			a.Bus.Publish("notification", map[string]any{
				"level": "error", "title": "Cache export failed", "msg": err.Error()})
			return
		}
		a.Audit.Log(context.Background(), actor, "studio.cache.export",
			studio.BundleFor(body.Platform, body.MCVersion), nil)
	}()
	writeJSON(w, http.StatusOK, map[string]string{"status": "started"})
}

func (a *App) handleStudioCacheImport(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	actor := a.actor(r.Context())
	go func() {
		if err := a.Caches.Import(name); err != nil {
			a.Bus.Publish("notification", map[string]any{
				"level": "error", "title": "Cache import failed", "msg": err.Error()})
			return
		}
		a.Audit.Log(context.Background(), actor, "studio.cache.import", name, nil)
	}()
	writeJSON(w, http.StatusOK, map[string]string{"status": "started"})
}

func (a *App) handleStudioCacheDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := a.Caches.Delete(name); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "studio.cache.delete", name, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *App) handleStudioCacheDownload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	path, err := a.Caches.BundlePath(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, "bundle not found")
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	http.ServeFile(w, r, path)
}

func (a *App) handleStudioCacheUpload(w http.ResponseWriter, r *http.Request) {
	// Bundles are large; stream straight to disk instead of buffering.
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid upload: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()

	name := strings.TrimSpace(header.Filename)
	if err := a.Caches.Save(name, file); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "studio.cache.upload", name,
		map[string]any{"bytes": header.Size})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
