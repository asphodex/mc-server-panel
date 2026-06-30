package api

import (
	"net/http"
	"os"
	"path/filepath"

	"mc-server-panel/internal/models"
	"mc-server-panel/internal/registry"
)

func (a *App) handleModSources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Mods.Sources())
}

// handleSearchMods searches a distribution platform for content compatible with
// the server's loader and Minecraft version.
func (a *App) handleSearchMods(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	source := r.URL.Query().Get("source")
	query := r.URL.Query().Get("q")
	filter := registry.FilterFor(sv.Loader, sv.MCVersion)

	results, err := a.Mods.Search(r.Context(), source, query, filter)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if results == nil {
		results = []registry.ModResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": filter.Kind, "results": results})
}

// handleInstallMod resolves and downloads a project into the server, recording
// it as an add-on — the one-click install.
func (a *App) handleInstallMod(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	var in struct {
		Source    string `json:"source"`
		ProjectID string `json:"projectId"`
		FileID    string `json:"fileId"`
		Name      string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil || in.ProjectID == "" {
		writeErr(w, http.StatusBadRequest, "source and projectId are required")
		return
	}
	filter := registry.FilterFor(sv.Loader, sv.MCVersion)
	resolved, err := a.Mods.Resolve(r.Context(), in.Source, in.ProjectID, in.FileID, filter)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	dir, _ := a.Storage.EnsureServerDir(sv.ID)
	sub := filepath.Join(dir, addonSubdir(sv.Loader, filter.Kind))
	os.MkdirAll(sub, 0o755)
	dest := filepath.Join(sub, resolved.Filename)
	size, err := a.Storage.Download(r.Context(), resolved.URL, dest)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "download failed: "+err.Error())
		return
	}

	addon := &models.Addon{
		ID: newID(), ServerID: sv.ID, Name: firstNonEmpty(in.Name, resolved.Filename),
		Filename: resolved.Filename, Kind: filter.Kind, SourceURL: resolved.URL,
		Enabled: true, SizeBytes: size,
	}
	if err := a.Store.CreateAddon(r.Context(), addon); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "addon.install", sv.ID,
		map[string]any{"name": addon.Name, "source": in.Source, "kind": filter.Kind})
	a.Bus.Publish("notification", map[string]any{"level": "success", "title": "Installed " + addon.Name})
	writeJSON(w, http.StatusCreated, addon)
}
