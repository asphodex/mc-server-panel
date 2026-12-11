package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"mc-server-panel/internal/models"
	"mc-server-panel/internal/registry"
)

func (a *App) handleModSources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Mods.Sources())
}

// handleModCategories returns the selectable content categories for a server's
// project type (mod/plugin/datapack).
func (a *App) handleModCategories(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	filter := registry.FilterFor(sv.Loader, sv.MCVersion)
	cats, err := a.Mods.Categories(r.Context(), filter.ProjType)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if cats == nil {
		cats = []registry.Category{}
	}
	writeJSON(w, http.StatusOK, cats)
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
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	filter := registry.FilterFor(sv.Loader, sv.MCVersion)
	filter.Category = r.URL.Query().Get("category")

	page, err := a.Mods.Search(r.Context(), source, query, filter, offset)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if page.Results == nil {
		page.Results = []registry.ModResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"kind": filter.Kind, "results": page.Results, "total": page.Total, "offset": page.Offset,
	})
}

// handleInstallMod resolves and downloads a project into the server, recording
// it as an add-on — the one-click install.
func (a *App) handleInstallMod(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	var in struct {
		Source      string `json:"source"`
		ProjectID   string `json:"projectId"`
		FileID      string `json:"fileId"`
		Name        string `json:"name"`
		Environment string `json:"environment"`
		ModpackID   string `json:"modpackId"`
	}
	if err := readJSON(r, &in); err != nil || in.ProjectID == "" {
		writeErr(w, http.StatusBadRequest, "source and projectId are required")
		return
	}
	// A modpackId files the new mod into that collection instead of leaving it
	// standalone.
	modpackID, ok := a.resolveModpackID(w, r, sv.ID, in.ModpackID)
	if !ok {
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
		ID: newID(), ServerID: sv.ID, ModpackID: modpackID,
		Name:     firstNonEmpty(in.Name, resolved.Filename),
		Filename: resolved.Filename, Kind: filter.Kind, SourceURL: resolved.URL,
		Environment: in.Environment, Enabled: true, SizeBytes: size,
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

// handleSearchResourcePacks browses Modrinth resource packs compatible with the
// server's Minecraft version (resource packs are loader-independent).
func (a *App) handleSearchResourcePacks(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	query := r.URL.Query().Get("q")
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	filter := registry.FilterForResourcePack(sv.MCVersion)
	page, err := a.Mods.Search(r.Context(), "modrinth", query, filter, offset)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if page.Results == nil {
		page.Results = []registry.ModResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": page.Results, "total": page.Total, "offset": page.Offset})
}

// handleSetResourcePack applies a server resource pack. Either a Modrinth
// projectId (resolved to a URL + sha1) or a custom url/sha1 may be supplied.
// The settings are written into server.properties so clients receive the pack.
func (a *App) handleSetResourcePack(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	var in struct {
		ProjectID string `json:"projectId"`
		Name      string `json:"name"`
		URL       string `json:"url"`
		Sha1      string `json:"sha1"`
		Require   bool   `json:"require"`
		Prompt    string `json:"prompt"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	url, sha1, name := in.URL, in.Sha1, in.Name
	if in.ProjectID != "" {
		filter := registry.FilterForResourcePack(sv.MCVersion)
		resolved, err := a.Mods.Resolve(r.Context(), "modrinth", in.ProjectID, "", filter)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		url, sha1 = resolved.URL, resolved.Sha1
		if name == "" {
			name = resolved.Filename
		}
	}
	if url == "" {
		writeErr(w, http.StatusBadRequest, "projectId or url is required")
		return
	}
	if sv.Properties == nil {
		sv.Properties = map[string]string{}
	}
	sv.Properties["resource-pack"] = url
	sv.Properties["resource-pack-sha1"] = sha1
	sv.Properties["require-resource-pack"] = boolStr(in.Require)
	if in.Prompt != "" {
		sv.Properties["resource-pack-prompt"] = in.Prompt
	}
	if err := a.persistServerProps(r, sv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.resourcepack.set", sv.ID, map[string]any{"name": name})
	a.Bus.Publish("notification", map[string]any{"level": "success", "title": "Resource pack applied"})
	writeJSON(w, http.StatusOK, sv)
}

// handleClearResourcePack removes the configured server resource pack.
func (a *App) handleClearResourcePack(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	for _, k := range []string{"resource-pack", "resource-pack-sha1", "require-resource-pack", "resource-pack-prompt"} {
		delete(sv.Properties, k)
	}
	if err := a.persistServerProps(r, sv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.resourcepack.clear", sv.ID, nil)
	writeJSON(w, http.StatusOK, sv)
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
