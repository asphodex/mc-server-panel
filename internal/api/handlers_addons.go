package api

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"mc-server-panel/internal/models"
)

// disabledSuffix parks a downloaded add-on under a name the loader ignores, so
// switching it back on is a rename rather than another download.
const disabledSuffix = ".disabled"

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

// addonPath is where an add-on's file currently lives, honoring the disabled
// suffix.
func addonPath(dir, loader string, a models.Addon) string {
	name := a.Filename
	if !a.Enabled {
		name += disabledSuffix
	}
	return filepath.Join(dir, addonSubdir(loader, a.Kind), name)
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
		if modLoader(sv.Loader) {
			kind = "mod"
		} else {
			kind = "plugin"
		}
	}
	// An empty modpackId keeps the upload as a standalone add-on.
	modpackID, ok := a.resolveModpackID(w, r, sv.ID, r.URL.Query().Get("modpackId"))
	if !ok {
		return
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
			ID: newID(), ServerID: sv.ID, ModpackID: modpackID, Name: hdr.Filename,
			Filename: hdr.Filename, Kind: kind, Enabled: true, SizeBytes: size,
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
			ID: newID(), ServerID: sv.ID, ModpackID: modpackID, Name: firstNonEmpty(body.Name, fname),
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

// handleUpdateAddon edits an installed add-on: switch it off without losing the
// download, rename it, or move it into (or out of) a collection.
func (a *App) handleUpdateAddon(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	addon, err := a.Store.GetAddon(r.Context(), r.PathValue("addonId"))
	if err != nil || addon.ServerID != sv.ID {
		writeErr(w, http.StatusNotFound, "addon not found")
		return
	}
	var in struct {
		Enabled   *bool   `json:"enabled"`
		ModpackID *string `json:"modpackId"`
		Name      *string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if in.ModpackID != nil {
		if _, ok := a.resolveModpackID(w, r, sv.ID, *in.ModpackID); !ok {
			return
		}
	}
	if in.Enabled != nil {
		addon.Enabled = *in.Enabled
	}
	if in.ModpackID != nil {
		addon.ModpackID = *in.ModpackID
	}
	if in.Name != nil && *in.Name != "" {
		addon.Name = *in.Name
	}
	if err := a.Store.UpdateAddon(r.Context(), addon); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := a.syncAddonFile(r.Context(), sv, addon); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "addon.update", sv.ID,
		map[string]any{"name": addon.Name, "enabled": addon.Enabled})
	writeJSON(w, http.StatusOK, addon)
}

// syncAddonFile makes the on-disk name match the add-on's state. Two
// collections can bring the same jar, so the file stays enabled while any
// add-on pointing at it is still on.
func (a *App) syncAddonFile(ctx context.Context, sv *models.Server, ad *models.Addon) error {
	base := filepath.Join(a.Storage.ServerDir(sv.ID), addonSubdir(sv.Loader, ad.Kind), ad.Filename)
	wanted, err := a.Store.AnyAddonEnabled(ctx, sv.ID, ad.Kind, ad.Filename)
	if err != nil {
		return err
	}
	from, to := base, base+disabledSuffix
	if wanted {
		from, to = base+disabledSuffix, base
	}
	if _, err := os.Stat(from); err != nil {
		return nil // already in the wanted state (or gone entirely)
	}
	return os.Rename(from, to)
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
	if err := a.Store.DeleteAddon(r.Context(), addonID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// The same jar can be shared with another collection, so only drop the file
	// once nothing points at it any more.
	if n, err := a.Store.CountAddonsByFile(r.Context(), sv.ID, addon.Kind, addon.Filename); err == nil && n == 0 {
		base := filepath.Join(a.Storage.ServerDir(sv.ID), addonSubdir(sv.Loader, addon.Kind), addon.Filename)
		_ = os.Remove(base)
		_ = os.Remove(base + disabledSuffix)
	}
	// A studio-built addon would be redeployed by the next build; removing it
	// here means the user no longer wants it on this server.
	if modID, ok := strings.CutPrefix(addon.SourceURL, "studio:"); ok {
		_ = a.Store.UnlinkStudioMod(r.Context(), modID, sv.ID)
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "addon.delete", sv.ID, map[string]any{"name": addon.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
