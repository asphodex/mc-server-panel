package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mc-server-panel/internal/models"
	"mc-server-panel/internal/modpack"
	"mc-server-panel/internal/registry"
)

// packDownloadWorkers bounds how many files of a modpack are fetched at once.
const packDownloadWorkers = 6

// handleSearchModpacks browses Modrinth modpacks. By default the results are
// narrowed to the server's loader and Minecraft version; pass loader=any or
// mcVersion=any to look further afield (a pack can bring its own core).
func (a *App) handleSearchModpacks(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	filter := registry.FilterForModpack(
		pickConstraint(q.Get("mcVersion"), sv.MCVersion),
		pickConstraint(q.Get("loader"), packLoader(sv.Loader)),
	)
	page, err := a.Mods.Search(r.Context(), "modrinth", q.Get("q"), filter, offset)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if page.Results == nil {
		page.Results = []registry.ModResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": page.Results, "total": page.Total, "offset": page.Offset,
	})
}

// handleModpackVersions lists the versions of one modpack project, so the user
// can pin an older release instead of always taking the newest.
func (a *App) handleModpackVersions(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	q := r.URL.Query()
	projectID := q.Get("projectId")
	if projectID == "" {
		writeErr(w, http.StatusBadRequest, "projectId is required")
		return
	}
	vers, err := a.Mods.PackVersions(r.Context(), projectID,
		pickConstraint(q.Get("mcVersion"), sv.MCVersion),
		pickConstraint(q.Get("loader"), packLoader(sv.Loader)))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if vers == nil {
		vers = []registry.PackVersion{}
	}
	writeJSON(w, http.StatusOK, vers)
}

// handleListModpacks returns the collections installed on a server.
func (a *App) handleListModpacks(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	packs, err := a.Store.ListModpacks(r.Context(), sv.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if packs == nil {
		packs = []models.Modpack{}
	}
	writeJSON(w, http.StatusOK, packs)
}

// handleInstallModpack starts a modpack install. The work runs in the
// background — a pack can be hundreds of files — and progress is reported on
// the event bus and on the pack row itself.
func (a *App) handleInstallModpack(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	if a.Runner.IsRunning(sv.ID) {
		writeErr(w, http.StatusConflict, "stop the server before installing a modpack")
		return
	}
	var in struct {
		ProjectID string `json:"projectId"`
		VersionID string `json:"versionId"`
		Name      string `json:"name"`
		Summary   string `json:"summary"`
		IconURL   string `json:"iconUrl"`
		AlignCore bool   `json:"alignCore"`
	}
	if err := readJSON(r, &in); err != nil || in.ProjectID == "" {
		writeErr(w, http.StatusBadRequest, "projectId is required")
		return
	}

	ver, err := a.resolvePackVersion(r.Context(), in.ProjectID, in.VersionID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	pack := &models.Modpack{
		ID: newID(), ServerID: sv.ID, Source: "modrinth",
		Name:        firstNonEmpty(in.Name, ver.Name, ver.Filename),
		ProjectID:   in.ProjectID,
		VersionID:   ver.ID,
		VersionName: firstNonEmpty(ver.VersionNumber, ver.Name),
		Summary:     in.Summary, IconURL: in.IconURL,
		Status: models.PackInstalling,
	}
	if err := a.Store.CreateModpack(r.Context(), pack); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	a.Audit.Log(r.Context(), a.actor(r.Context()), "modpack.install", sv.ID,
		map[string]any{"name": pack.Name, "version": pack.VersionName})
	// The response is written first: from here on the pack row belongs to the
	// install goroutine.
	writeJSON(w, http.StatusAccepted, pack)
	go a.runPackInstall(sv, pack, ver.URL, in.AlignCore)
}

// handleRetryModpack re-runs an install that failed part way. Files already on
// disk are kept, so only the missing ones are fetched.
func (a *App) handleRetryModpack(w http.ResponseWriter, r *http.Request) {
	sv, pack := a.loadModpack(w, r)
	if pack == nil {
		return
	}
	if pack.Status == models.PackInstalling {
		writeErr(w, http.StatusConflict, "this modpack is already being installed")
		return
	}
	if a.Runner.IsRunning(sv.ID) {
		writeErr(w, http.StatusConflict, "stop the server before installing a modpack")
		return
	}
	ver, err := a.resolvePackVersion(r.Context(), pack.ProjectID, pack.VersionID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	// Re-recorded from scratch: the add-on rows are rebuilt from the index.
	if err := a.Store.DeleteModpackAddons(r.Context(), pack.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	pack.Status, pack.Error, pack.Progress = models.PackInstalling, "", 0
	if err := a.Store.UpdateModpack(r.Context(), pack); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, pack)
	go a.runPackInstall(sv, pack, ver.URL, false)
}

// handleDeleteModpack removes a collection: its add-on files (unless another
// collection still uses them), the config and override files it wrote, and the
// rows themselves.
func (a *App) handleDeleteModpack(w http.ResponseWriter, r *http.Request) {
	sv, pack := a.loadModpack(w, r)
	if pack == nil {
		return
	}
	ctx := r.Context()
	all, err := a.Store.ListAddons(ctx, sv.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var owned []models.Addon
	for _, ad := range all {
		if ad.ModpackID == pack.ID {
			owned = append(owned, ad)
		}
	}

	// Drop the rows first so the shared-file checks below see the final state.
	if err := a.Store.DeleteModpackAddons(ctx, pack.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := a.Store.DeleteModpack(ctx, pack.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	dir := a.Storage.ServerDir(sv.ID)
	for _, ad := range owned {
		if n, err := a.Store.CountAddonsByFile(ctx, sv.ID, ad.Kind, ad.Filename); err == nil && n == 0 {
			base := filepath.Join(dir, addonSubdir(sv.Loader, ad.Kind), ad.Filename)
			_ = os.Remove(base)
			_ = os.Remove(base + disabledSuffix)
		}
	}

	// Config and override files are only removed when no remaining collection
	// lists the same path.
	keep := map[string]bool{}
	if others, err := a.Store.ListModpacks(ctx, sv.ID); err == nil {
		for _, o := range others {
			for _, f := range o.Files {
				keep[f] = true
			}
		}
	}
	for _, rel := range pack.Files {
		if keep[rel] {
			continue
		}
		_ = os.Remove(filepath.Join(dir, filepath.FromSlash(rel)))
	}

	a.Audit.Log(ctx, a.actor(ctx), "modpack.delete", sv.ID,
		map[string]any{"name": pack.Name, "addons": len(owned)})
	a.Bus.Publish("notification", map[string]any{"level": "info", "title": "Removed " + pack.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// --- install machinery ---

// runPackInstall drives one install to completion off the request goroutine.
func (a *App) runPackInstall(sv *models.Server, pack *models.Modpack, mrpackURL string, alignCore bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()

	if err := a.installPack(ctx, sv, pack, mrpackURL, alignCore); err != nil {
		pack.Status, pack.Error = models.PackFailed, err.Error()
		a.Bus.Publish("notification", map[string]any{
			"level": "error", "title": "Modpack install failed: " + pack.Name, "msg": err.Error()})
	} else {
		pack.Status, pack.Error = models.PackReady, ""
		a.Bus.Publish("notification", map[string]any{
			"level": "success", "title": "Installed " + pack.Name,
			"msg": fmt.Sprintf("%d files · %s %s", pack.Total, pack.Loader, pack.MCVersion)})
	}
	if err := a.Store.UpdateModpack(ctx, pack); err != nil {
		// A pack removed mid-install has nothing left to report.
		return
	}
	a.publishPack(pack)
}

// installPack downloads a .mrpack, lays its server-side files down in the
// server directory, and records every mod it brought as an add-on of the
// collection so the set stays editable afterwards.
func (a *App) installPack(ctx context.Context, sv *models.Server, pack *models.Modpack, mrpackURL string, alignCore bool) error {
	dir, err := a.Storage.EnsureServerDir(sv.ID)
	if err != nil {
		return err
	}

	archive := filepath.Join(a.Storage.TmpDir(), "modpack-"+pack.ID+".mrpack")
	if _, err := a.Storage.Download(ctx, mrpackURL, archive); err != nil {
		return fmt.Errorf("download modpack: %w", err)
	}
	defer os.Remove(archive)

	index, err := modpack.ReadIndex(archive)
	if err != nil {
		return err
	}
	loader, loaderVer := index.Loader()
	pack.MCVersion, pack.Loader, pack.LoaderVersion = index.MCVersion(), loader, loaderVer
	if pack.Name == "" {
		pack.Name = index.Name
	}
	if pack.Summary == "" {
		pack.Summary = index.Summary
	}

	// Client-only files are skipped: this is a dedicated server.
	var wanted []modpack.File
	for _, f := range index.Files {
		if f.WantedOnServer() {
			wanted = append(wanted, f)
		}
	}
	pack.Total, pack.Progress = len(wanted), 0
	if err := a.Store.UpdateModpack(ctx, pack); err != nil {
		return err
	}
	a.publishPack(pack)

	// The pack's mods only load on the loader and Minecraft version it targets,
	// so realign the core before laying the files down if asked to.
	if alignCore && loader != "" && (sv.Loader != loader || sv.MCVersion != pack.MCVersion) {
		sv.Loader, sv.MCVersion, sv.LoaderVersion = loader, pack.MCVersion, loaderVer
		if err := a.installCore(ctx, sv); err != nil {
			return fmt.Errorf("core install: %w", err)
		}
		if err := a.Store.UpdateServer(ctx, sv); err != nil {
			return err
		}
		a.Bus.Publish("notification", map[string]any{
			"level": "info", "title": "Core switched to " + sv.Loader + " " + sv.MCVersion})
	}

	written, envs, downloadErr := a.downloadPackFiles(ctx, dir, pack, wanted)

	// Overrides carry configs and occasionally extra jars; they land on top.
	overrides, err := modpack.ExtractOverrides(archive, dir)
	if err != nil {
		return err
	}
	for _, o := range overrides {
		if _, seen := envs[o.Path]; !seen {
			envs[o.Path] = ""
		}
		written = append(written, o)
	}

	if err := a.recordPackFiles(ctx, sv, pack, written, envs); err != nil {
		return err
	}
	pack.Progress = pack.Total
	return downloadErr
}

// downloadPackFiles fetches the pack's file list in parallel, returning what
// landed on disk, each file's client/server split, and the first failure (all
// successful files are still reported so a failed pack can be cleaned up or
// retried).
func (a *App) downloadPackFiles(ctx context.Context, dir string, pack *models.Modpack, files []modpack.File) ([]modpack.Written, map[string]string, error) {
	type outcome struct {
		w   modpack.Written
		env string
		err error
	}
	results := make([]outcome, len(files))

	// Snapshot what the workers need: the pack row itself must not be touched
	// from several goroutines at once.
	packID, serverID, packName, total := pack.ID, pack.ServerID, pack.Name, len(files)

	sem := make(chan struct{}, packDownloadWorkers)
	var wg sync.WaitGroup
	var completed int64

	for i := range files {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			f := files[i]
			rel, err := modpack.CleanPath(f.Path)
			if err != nil {
				results[i] = outcome{err: err}
				return
			}
			dest := filepath.Join(dir, filepath.FromSlash(rel))
			size, err := a.fetchPackFile(ctx, f, dest)
			if err != nil {
				results[i] = outcome{err: fmt.Errorf("%s: %w", rel, err)}
				return
			}
			results[i] = outcome{w: modpack.Written{Path: rel, Size: size}, env: f.Environment()}

			// Progress is reported in batches; a per-file write would hammer the
			// database on a 300-mod pack.
			if n := atomic.AddInt64(&completed, 1); n%5 == 0 || int(n) == total {
				a.reportPackProgress(ctx, packID, serverID, packName, int(n), total)
			}
		}(i)
	}
	wg.Wait()

	written := make([]modpack.Written, 0, len(results))
	envs := make(map[string]string, len(results))
	var failed []string
	for _, res := range results {
		if res.err != nil {
			failed = append(failed, res.err.Error())
			continue
		}
		written = append(written, res.w)
		envs[res.w.Path] = res.env
	}
	if len(failed) > 0 {
		shown := failed
		if len(shown) > 3 {
			shown = shown[:3]
		}
		return written, envs, fmt.Errorf("%d of %d files failed: %s",
			len(failed), total, strings.Join(shown, "; "))
	}
	return written, envs, nil
}

// fetchPackFile downloads one entry unless an identical file is already there —
// which is what makes a second pack sharing a mod, or a retry, cheap.
func (a *App) fetchPackFile(ctx context.Context, f modpack.File, dest string) (int64, error) {
	if st, err := os.Stat(dest); err == nil && f.FileSize > 0 && st.Size() == f.FileSize {
		return st.Size(), nil
	}
	url, err := f.PickDownload()
	if err != nil {
		return 0, err
	}
	return a.Storage.Download(ctx, url, dest)
}

// recordPackFiles turns the laid-down files into add-on rows (for jars the user
// should be able to toggle or remove) and a plain file list on the pack (for
// configs and everything else, which only matters for cleanup).
func (a *App) recordPackFiles(ctx context.Context, sv *models.Server, pack *models.Modpack, written []modpack.Written, envs map[string]string) error {
	// The collection may have been removed while its files were still coming
	// down; stop rather than leave add-on rows pointing at nothing.
	if _, err := a.Store.GetModpack(ctx, pack.ID); err != nil {
		return fmt.Errorf("modpack was removed during install")
	}
	seen := map[string]bool{}
	pack.Files = nil
	for _, wf := range written {
		if seen[wf.Path] {
			continue
		}
		seen[wf.Path] = true

		kind := packAddonKind(wf.Path)
		if kind == "" {
			pack.Files = append(pack.Files, wf.Path)
			continue
		}
		addon := &models.Addon{
			ID: newID(), ServerID: sv.ID, ModpackID: pack.ID,
			Name: strings.TrimSuffix(filepath.Base(wf.Path), ".jar"),
			Filename: filepath.Base(wf.Path), Kind: kind,
			Environment: envs[wf.Path], Enabled: true, SizeBytes: wf.Size,
		}
		if err := a.Store.CreateAddon(ctx, addon); err != nil {
			return err
		}
	}
	return nil
}

// packAddonKind classifies a pack file: jars dropped straight into mods/ or
// plugins/ become editable add-ons, everything else (configs, scripts, kubejs
// trees) is tracked on the pack itself.
func packAddonKind(rel string) string {
	if !strings.HasSuffix(rel, ".jar") || strings.Count(rel, "/") != 1 {
		return ""
	}
	switch {
	case strings.HasPrefix(rel, "mods/"):
		return "mod"
	case strings.HasPrefix(rel, "plugins/"):
		return "plugin"
	}
	return ""
}

// reportPackProgress pushes an in-flight install's file count to the database
// and every connected UI. It takes plain values because the download workers
// call it concurrently.
func (a *App) reportPackProgress(ctx context.Context, packID, serverID, name string, done, total int) {
	_ = a.Store.SetModpackProgress(ctx, packID, done, total)
	a.Bus.Publish("modpack", map[string]any{
		"serverId": serverID, "modpackId": packID, "name": name,
		"status": models.PackInstalling, "progress": done, "total": total,
	})
}

// publishPack pushes the pack's install state to every connected UI.
func (a *App) publishPack(p *models.Modpack) {
	a.Bus.Publish("modpack", map[string]any{
		"serverId": p.ServerID, "modpackId": p.ID, "name": p.Name,
		"status": p.Status, "progress": p.Progress, "total": p.Total, "error": p.Error,
	})
}

// --- helpers ---

// resolvePackVersion picks the requested version of a modpack, or its newest
// one when no version was named.
func (a *App) resolvePackVersion(ctx context.Context, projectID, versionID string) (*registry.PackVersion, error) {
	if versionID != "" {
		return a.Mods.PackVersionByID(ctx, versionID)
	}
	vers, err := a.Mods.PackVersions(ctx, projectID, "", "")
	if err != nil {
		return nil, err
	}
	if len(vers) == 0 {
		return nil, fmt.Errorf("this modpack has no downloadable .mrpack version")
	}
	return &vers[0], nil
}

// loadModpack resolves both the server and one of its collections, writing the
// error response itself when either is missing.
func (a *App) loadModpack(w http.ResponseWriter, r *http.Request) (*models.Server, *models.Modpack) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return nil, nil
	}
	pack, err := a.Store.GetModpack(r.Context(), r.PathValue("packId"))
	if err != nil || pack.ServerID != sv.ID {
		writeErr(w, http.StatusNotFound, "modpack not found")
		return sv, nil
	}
	return sv, pack
}

// resolveModpackID validates that a collection id, if given, belongs to the
// server. An empty id means the add-on stands on its own. It writes the error
// response and reports false when the id is bogus.
func (a *App) resolveModpackID(w http.ResponseWriter, r *http.Request, serverID, modpackID string) (string, bool) {
	if modpackID == "" {
		return "", true
	}
	pack, err := a.Store.GetModpack(r.Context(), modpackID)
	if err != nil || pack.ServerID != serverID {
		writeErr(w, http.StatusBadRequest, "unknown modpack")
		return "", false
	}
	return modpackID, true
}

// pickConstraint reads a search filter from the query string: empty falls back
// to the server's own value, "any" drops the constraint entirely.
func pickConstraint(requested, fallback string) string {
	switch requested {
	case "":
		return fallback
	case "any":
		return ""
	}
	return requested
}

// packLoader maps a server loader to the Modrinth category modpacks are tagged
// with. Plugin and vanilla servers have no modpacks, so they browse unfiltered.
func packLoader(loader string) string {
	if modLoader(loader) {
		return loader
	}
	return ""
}
