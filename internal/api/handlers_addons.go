package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"

	"mc-server-panel/internal/models"
)

// addonSubdir maps an addon kind to the server working subdirectory.
func addonSubdir(loader, kind string) string {
	switch kind {
	case "mod":
		return "mods"
	case "datapack":
		return filepath.Join("world", "datapacks")
	default:
		// Plugins for Paper/Purpur; default bucket otherwise.
		return "plugins"
	}
}

func (a *App) handleListAddons(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	addons, err := a.Store.ListAddons(r.Context(), sv.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if addons == nil {
		addons = []models.Addon{}
	}
	writeJSON(w, http.StatusOK, addons)
}

// handleUploadAddon accepts either a multipart file upload or a JSON body with a
// downloadUrl to fetch the addon from.
func (a *App) handleUploadAddon(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		if sv.Loader == "fabric" || sv.Loader == "forge" {
			kind = "mod"
		} else {
			kind = "plugin"
		}
	}
	dir, _ := a.Storage.EnsureServerDir(sv.ID)
	sub := filepath.Join(dir, addonSubdir(sv.Loader, kind))
	os.MkdirAll(sub, 0o755)

	ct := r.Header.Get("Content-Type")
	var addon *models.Addon

	if len(ct) >= 19 && ct[:19] == "multipart/form-data" {
		if err := r.ParseMultipartForm(256 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "file field required")
			return
		}
		defer file.Close()
		dest := filepath.Join(sub, hdr.Filename)
		out, err := os.Create(dest)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		size, _ := io.Copy(out, file)
		out.Close()
		addon = &models.Addon{
			ID: newID(), ServerID: sv.ID, Name: hdr.Filename, Filename: hdr.Filename,
			Kind: kind, Enabled: true, SizeBytes: size,
		}
	} else {
		var body struct {
			Name        string `json:"name"`
			Filename    string `json:"filename"`
			DownloadURL string `json:"downloadUrl"`
		}
		if err := readJSON(r, &body); err != nil || body.DownloadURL == "" {
			writeErr(w, http.StatusBadRequest, "downloadUrl required")
			return
		}
		fname := body.Filename
		if fname == "" {
			fname = filepath.Base(body.DownloadURL)
		}
		dest := filepath.Join(sub, fname)
		size, err := a.Storage.Download(r.Context(), body.DownloadURL, dest)
		if err != nil {
			writeErr(w, http.StatusBadGateway, "download failed: "+err.Error())
			return
		}
		addon = &models.Addon{
			ID: newID(), ServerID: sv.ID, Name: firstNonEmpty(body.Name, fname),
			Filename: fname, Kind: kind, SourceURL: body.DownloadURL, Enabled: true, SizeBytes: size,
		}
	}

	if err := a.Store.CreateAddon(r.Context(), addon); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "addon.add", sv.ID, map[string]any{"name": addon.Name, "kind": kind})
	a.Bus.Publish("notification", map[string]any{"level": "success", "title": "Added " + addon.Name})
	writeJSON(w, http.StatusCreated, addon)
}

func (a *App) handleDeleteAddon(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	addonID := r.PathValue("addonId")
	addon, err := a.Store.GetAddon(r.Context(), addonID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "addon not found")
		return
	}
	dir := a.Storage.ServerDir(sv.ID)
	_ = os.Remove(filepath.Join(dir, addonSubdir(sv.Loader, addon.Kind), addon.Filename))
	if err := a.Store.DeleteAddon(r.Context(), addonID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "addon.delete", sv.ID, map[string]any{"name": addon.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
