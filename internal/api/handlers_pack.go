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
}

type packAddon struct {
	Name      string `json:"name"`
	Filename  string `json:"filename"`
	Kind      string `json:"kind"`
	SourceURL string `json:"sourceUrl"`
}

// handleExportServer streams a .mcsp bundle (zip) of the server config + addons.
func (a *App) handleExportServer(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	addons, _ := a.Store.ListAddons(r.Context(), sv.ID)

	man := packManifest{
		FormatVersion: 1, Name: sv.Name, Loader: sv.Loader, MCVersion: sv.MCVersion,
		LoaderVersion: sv.LoaderVersion, Port: sv.Port, MemoryMB: sv.MemoryMB,
		JVMArgs: sv.JVMArgs, Properties: sv.Properties,
	}
	for _, ad := range addons {
		man.Addons = append(man.Addons, packAddon{Name: ad.Name, Filename: ad.Filename, Kind: ad.Kind, SourceURL: ad.SourceURL})
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.mcsp"`, safeName(sv.Name)))

	zw := zip.NewWriter(w)
	defer zw.Close()

	mw, _ := zw.Create("manifest.json")
	enc := json.NewEncoder(mw)
	enc.SetIndent("", "  ")
	_ = enc.Encode(man)

	dir := a.Storage.ServerDir(sv.ID)
	for _, ad := range addons {
		src := filepath.Join(dir, addonSubdir(sv.Loader, ad.Kind), ad.Filename)
		if _, err := os.Stat(src); err == nil {
			_ = addFileToZip(zw, src, filepath.ToSlash(filepath.Join("addons", ad.Kind, ad.Filename)))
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
	if sv.Loader != "fabric" && sv.Loader != "forge" {
		writeErr(w, http.StatusBadRequest, "client mod packs are only available for Fabric/Forge servers")
		return
	}
	addons, _ := a.Store.ListAddons(r.Context(), sv.ID)
	dir := a.Storage.ServerDir(sv.ID)

	var included []models.Addon
	for _, ad := range addons {
		if ad.Kind != "mod" || ad.Environment == "server" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, addonSubdir(sv.Loader, ad.Kind), ad.Filename)); err == nil {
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
		src := filepath.Join(dir, addonSubdir(sv.Loader, ad.Kind), ad.Filename)
		_ = addFileToZip(zw, src, "mods/"+ad.Filename)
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

	// Unpack bundled addons.
	for _, f := range zr.File {
		if !hasPrefix(f.Name, "addons/") || f.FileInfo().IsDir() {
			continue
		}
		var meta *packAddon
		base := filepath.Base(f.Name)
		for i := range man.Addons {
			if man.Addons[i].Filename == base {
				meta = &man.Addons[i]
				break
			}
		}
		kind := "plugin"
		if meta != nil {
			kind = meta.Kind
		}
		target := filepath.Join(dir, addonSubdir(sv.Loader, kind), base)
		os.MkdirAll(filepath.Dir(target), 0o755)
		rc, _ := f.Open()
		dst, _ := os.Create(target)
		size, _ := io.Copy(dst, rc)
		dst.Close()
		rc.Close()
		addon := &models.Addon{
			ID: newID(), ServerID: sv.ID, Name: base, Filename: base, Kind: kind, Enabled: true, SizeBytes: size,
		}
		if meta != nil {
			addon.SourceURL = meta.SourceURL
			addon.Name = meta.Name
		}
		_ = a.Store.CreateAddon(r.Context(), addon)
	}

	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.import", sv.ID, map[string]any{"name": sv.Name})
	a.Bus.Publish("notification", map[string]any{"level": "success", "title": "Imported " + sv.Name})
	writeJSON(w, http.StatusCreated, map[string]any{"server": sv, "warning": warning})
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
