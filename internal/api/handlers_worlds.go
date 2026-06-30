package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"

	"mc-server-panel/internal/models"
	"mc-server-panel/internal/storage"
)

func (a *App) handleListWorlds(w http.ResponseWriter, r *http.Request) {
	worlds, err := a.Store.ListWorlds(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if worlds == nil {
		worlds = []models.World{}
	}
	writeJSON(w, http.StatusOK, worlds)
}

func (a *App) handleCreateWorld(w http.ResponseWriter, r *http.Request) {
	// Two modes: JSON metadata (creates an empty registry slot / from URL), or
	// multipart upload of a world zip. We support JSON metadata + optional
	// downloadUrl here; uploads from removable media are copied server-side.
	var body struct {
		Name        string `json:"name"`
		MCVersion   string `json:"mcVersion"`
		Source      string `json:"source"`
		Seed        string `json:"seed"`
		Notes       string `json:"notes"`
		DownloadURL string `json:"downloadUrl"`
		ImportPath  string `json:"importPath"` // server-side path (removable media)
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if body.Name == "" {
		writeErr(w, http.StatusBadRequest, "name required")
		return
	}
	world := &models.World{
		ID:        newID(),
		Name:      body.Name,
		MCVersion: body.MCVersion,
		Source:    firstNonEmpty(body.Source, "generated"),
		Seed:      body.Seed,
		Notes:     body.Notes,
	}
	dir := a.Storage.WorldDir(world.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	switch {
	case body.DownloadURL != "":
		world.Source = "download"
		dest := filepath.Join(dir, "world.zip")
		if _, err := a.Storage.Download(r.Context(), body.DownloadURL, dest); err != nil {
			writeErr(w, http.StatusBadGateway, "download failed: "+err.Error())
			return
		}
		if err := unzip(dest, dir); err == nil {
			os.Remove(dest)
		}
	case body.ImportPath != "":
		world.Source = "import"
		if info, err := os.Stat(body.ImportPath); err == nil && info.IsDir() {
			_ = copyDir(body.ImportPath, dir)
		} else {
			writeErr(w, http.StatusBadRequest, "importPath not a directory")
			return
		}
	}

	world.SizeBytes = storage.DirSize(dir)
	if err := a.Store.CreateWorld(r.Context(), world); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "world.create", world.ID, map[string]any{"name": world.Name})
	a.Bus.Publish("notification", map[string]any{"level": "success", "title": "World added: " + world.Name})
	writeJSON(w, http.StatusCreated, world)
}

func (a *App) handleDeleteWorld(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := a.Store.DeleteWorld(r.Context(), id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.RemoveAll(a.Storage.WorldDir(id))
	a.Audit.Log(r.Context(), a.actor(r.Context()), "world.delete", id, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// applyWorld clones a registry world into a server's active level directory.
func (a *App) applyWorld(ctx context.Context, sv *models.Server, worldID string) error {
	world, err := a.Store.GetWorld(ctx, worldID)
	if err != nil {
		return err
	}
	dir, err := a.Storage.EnsureServerDir(sv.ID)
	if err != nil {
		return err
	}
	levelName := sv.Properties["level-name"]
	if levelName == "" {
		levelName = "world"
	}
	target := filepath.Join(dir, levelName)
	_ = removeContents(target)
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	if err := copyDir(a.Storage.WorldDir(world.ID), target); err != nil {
		return err
	}
	// A registry world may carry a generation seed; apply it so an empty world
	// is generated deterministically on first run.
	if world.Seed != "" {
		if sv.Properties == nil {
			sv.Properties = map[string]string{}
		}
		sv.Properties["level-seed"] = world.Seed
		_ = a.Store.UpdateServer(ctx, sv)
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
