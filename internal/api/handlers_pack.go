package api

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"mc-server-panel/internal/models"
)

// packManifest is the descriptor embedded in a .mcsp export. The core jar is
// NOT bundled (it is re-downloaded on import from the provider), but plugins/
// mods ARE packed so the server is fully reproducible.
type packManifest struct {
	FormatVersion int               `json:"formatVersion"`
	Name          string            `json:"name"`
	Loader        string            `json:"loader"`
	MCVersion     string            `json:"mcVersion"`
	LoaderVersion string            `json:"loaderVersion"`
	Port          int               `json:"port"`
	MemoryMB      int               `json:"memoryMb"`
	JVMArgs       string            `json:"jvmArgs"`
	Properties    map[string]string `json:"properties"`
	Addons        []packAddon       `json:"addons"`
	Modpacks      []packCollection  `json:"modpacks,omitempty"`
}

type packAddon struct {
	Name      string `json:"name"`
	Filename  string `json:"filename"`
	Kind      string `json:"kind"`
	SourceURL string `json:"sourceUrl"`
	// ModpackID is the exporting panel's collection id; import maps it to a
	// freshly created collection so the grouping survives the round trip.
	ModpackID string `json:"modpackId,omitempty"`
	// Enabled is a pointer so bundles written before add-ons could be switched
	// off still import as enabled rather than as a zero value.
	Enabled *bool `json:"enabled,omitempty"`
}

// packCollection carries an installed modpack through an export so the imported
// server keeps its add-ons grouped instead of flattening them.
type packCollection struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	ProjectID   string `json:"projectId"`
	VersionID   string `json:"versionId"`
	VersionName string `json:"versionName"`
	Summary     string `json:"summary"`
	IconURL     string `json:"iconUrl"`
	MCVersion   string `json:"mcVersion"`
	Loader      string `json:"loader"`
}

// handleExportServer streams a .mcsp bundle (zip) of the server config + addons.
func (a *App) handleExportServer(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	addons, _ := a.Store.ListAddons(r.Context(), sv.ID)
	packs, _ := a.Store.ListModpacks(r.Context(), sv.ID)

	man := packManifest{
		FormatVersion: 1, Name: sv.Name, Loader: sv.Loader, MCVersion: sv.MCVersion,
		LoaderVersion: sv.LoaderVersion, Port: sv.Port, MemoryMB: sv.MemoryMB,
		JVMArgs: sv.JVMArgs, Properties: sv.Properties,
	}
	for _, ad := range addons {
		enabled := ad.Enabled
		man.Addons = append(man.Addons, packAddon{
			Name: ad.Name, Filename: ad.Filename, Kind: ad.Kind,
			SourceURL: ad.SourceURL, ModpackID: ad.ModpackID, Enabled: &enabled,
		})
	}
	for _, p := range packs {
		man.Modpacks = append(man.Modpacks, packCollection{
			ID: p.ID, Name: p.Name, Source: p.Source, ProjectID: p.ProjectID,
			VersionID: p.VersionID, VersionName: p.VersionName, Summary: p.Summary,
			IconURL: p.IconURL, MCVersion: p.MCVersion, Loader: p.Loader,
		})
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.mcsp"`, safeName(sv.Name)))

	zw := zip.NewWriter(w)
	defer zw.Close()

	mw, _ := zw.Create("manifest.json")
	enc := json.NewEncoder(mw)
	enc.SetIndent("", "  ")
	_ = enc.Encode(man)

	// Disabled add-ons are packed too — the manifest remembers their state, so
	// the imported server can switch them back on without a re-download.
	dir := a.Storage.ServerDir(sv.ID)
	packed := map[string]bool{}
	for _, ad := range addons {
		entry := filepath.ToSlash(filepath.Join("addons", ad.Kind, ad.Filename))
		if packed[entry] {
			continue
		}
		src := addonPath(dir, sv.Loader, ad)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if addFileToZip(zw, src, entry) == nil {
			packed[entry] = true
		}
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.export", sv.ID, map[string]any{"name": sv.Name})
}

// handleClientPack streams a zip of the mod jars a client needs to join this
// server: all "mod" add-ons except server-only ones (environment == "server").
// Uploaded mods with unknown environment are included to be safe.
func (a *App) handleClientPack(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	if !modLoader(sv.Loader) {
		writeErr(w, http.StatusBadRequest, "client mod packs are only available for Fabric/Forge/NeoForge servers")
		return
	}
	addons, _ := a.Store.ListAddons(r.Context(), sv.ID)
	dir := a.Storage.ServerDir(sv.ID)

	var included []models.Addon
	seen := map[string]bool{}
	for _, ad := range addons {
		if ad.Kind != "mod" || ad.Environment == "server" || !ad.Enabled || seen[ad.Filename] {
			continue
		}
		if _, err := os.Stat(addonPath(dir, sv.Loader, ad)); err == nil {
			seen[ad.Filename] = true
			included = append(included, ad)
		}
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-client-mods.zip"`, safeName(sv.Name)))

	zw := zip.NewWriter(w)
	defer zw.Close()

	// A short readme so the recipient knows what to do.
	readme := fmt.Sprintf(
		"%s — client mods\nLoader: %s %s\nMinecraft: %s\n\nPlace the contents of the mods/ folder into your\n.minecraft/mods directory (use the matching loader profile).\n",
		sv.Name, sv.Loader, sv.LoaderVersion, sv.MCVersion)
	if rw, err := zw.Create("README.txt"); err == nil {
		rw.Write([]byte(readme))
	}
	for _, ad := range included {
		_ = addFileToZip(zw, addonPath(dir, sv.Loader, ad), "mods/"+ad.Filename)
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.client-pack", sv.ID,
		map[string]any{"name": sv.Name, "mods": len(included)})
}

// handleImportServer reads an uploaded .mcsp file, recreates the server,
// re-downloads the core, and unpacks the bundled addons.
func (a *App) handleImportServer(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(512 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file field required")
		return
	}
	defer file.Close()

	tmp := filepath.Join(a.Storage.TmpDir(), "import-"+newID()+".mcsp")
	out, err := os.Create(tmp)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = io.Copy(out, file)
	out.Close()
	defer os.Remove(tmp)

	zr, err := zip.OpenReader(tmp)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "not a valid .mcsp archive")
		return
	}
	defer zr.Close()

	var man packManifest
	var found bool
	for _, f := range zr.File {
		if f.Name == "manifest.json" {
			rc, _ := f.Open()
			_ = json.NewDecoder(rc).Decode(&man)
			rc.Close()
			found = true
			break
		}
	}
	if !found {
		writeErr(w, http.StatusBadRequest, "manifest.json missing from archive")
		return
	}

	sv := &models.Server{
		ID: newID(), Name: man.Name + " (imported)", Loader: man.Loader, MCVersion: man.MCVersion,
		LoaderVersion: man.LoaderVersion, Port: man.Port, MemoryMB: man.MemoryMB, JVMArgs: man.JVMArgs,
		Properties: man.Properties,
	}
	if sv.Port == 0 {
		sv.Port = 25565
	}
	if sv.MemoryMB == 0 {
		sv.MemoryMB = 2048
	}
	warning := a.portWarning(r, sv.Port, sv.ID)

	dir, _ := a.Storage.EnsureServerDir(sv.ID)
	// Re-download core from provider.
	if err := a.installCore(r.Context(), sv); err != nil {
		writeErr(w, http.StatusBadGateway, "core install failed: "+err.Error())
		return
	}
	if err := a.Store.CreateServer(r.Context(), sv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Recreate the collections first, so the add-ons below can be filed back
	// into them under fresh ids.
	packIDs := map[string]string{}
	for _, c := range man.Modpacks {
		pack := &models.Modpack{
			ID: newID(), ServerID: sv.ID, Name: c.Name, Source: firstNonEmpty(c.Source, "modrinth"),
			ProjectID: c.ProjectID, VersionID: c.VersionID, VersionName: c.VersionName,
			Summary: c.Summary, IconURL: c.IconURL, MCVersion: c.MCVersion, Loader: c.Loader,
			Status: models.PackReady,
		}
		if err := a.Store.CreateModpack(r.Context(), pack); err == nil {
			packIDs[c.ID] = pack.ID
		}
	}

	// Unpack bundled addons. The manifest drives this rather than the archive
	// listing, because two collections may share one jar and so need a row each.
	entries := map[string]*zip.File{}
	for _, f := range zr.File {
		if hasPrefix(f.Name, "addons/") && !f.FileInfo().IsDir() {
			entries[f.Name] = f
		}
	}
	unpacked := map[string]int64{}
	for _, meta := range man.Addons {
		name := filepath.ToSlash(filepath.Join("addons", meta.Kind, meta.Filename))
		f, ok := entries[name]
		if !ok {
			continue
		}
		delete(entries, name)
		enabled := meta.Enabled == nil || *meta.Enabled
		size, ok := unpacked[name]
		if !ok {
			target := filepath.Join(dir, addonSubdir(sv.Loader, meta.Kind), meta.Filename)
			if !enabled {
				target += disabledSuffix
			}
			size = extractZipEntry(f, target)
			unpacked[name] = size
		}
		_ = a.Store.CreateAddon(r.Context(), &models.Addon{
			ID: newID(), ServerID: sv.ID, ModpackID: packIDs[meta.ModpackID],
			Name: firstNonEmpty(meta.Name, meta.Filename), Filename: meta.Filename,
			Kind: meta.Kind, SourceURL: meta.SourceURL, Enabled: enabled, SizeBytes: size,
		})
	}
	// Anything the manifest did not describe still gets unpacked, keyed by the
	// kind directory it was archived under.
	for name, f := range entries {
		base := filepath.Base(name)
		kind := firstNonEmpty(filepath.Base(filepath.Dir(name)), "plugin")
		size := extractZipEntry(f, filepath.Join(dir, addonSubdir(sv.Loader, kind), base))
		_ = a.Store.CreateAddon(r.Context(), &models.Addon{
			ID: newID(), ServerID: sv.ID, Name: base, Filename: base,
			Kind: kind, Enabled: true, SizeBytes: size,
		})
	}

	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.import", sv.ID, map[string]any{"name": sv.Name})
	a.Bus.Publish("notification", map[string]any{"level": "success", "title": "Imported " + sv.Name})
	writeJSON(w, http.StatusCreated, map[string]any{"server": sv, "warning": warning})
}

// extractZipEntry writes one archive entry to target, reporting its size.
func extractZipEntry(f *zip.File, target string) int64 {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return 0
	}
	rc, err := f.Open()
	if err != nil {
		return 0
	}
	defer rc.Close()
	dst, err := os.Create(target)
	if err != nil {
		return 0
	}
	defer dst.Close()
	size, _ := io.Copy(dst, rc)
	return size
}

func safeName(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == ' ' {
			out = append(out, '-')
			continue
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return "server"
	}
	return string(out)
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }
