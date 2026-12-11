package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"mc-server-panel/internal/docs"
	"mc-server-panel/internal/llm"
	"mc-server-panel/internal/models"
	"mc-server-panel/internal/store"
	"mc-server-panel/internal/studio"
	"mc-server-panel/internal/websearch"
)

// studioPlatforms that can be scaffolded today. Docs can be fetched for more,
// but project templates exist only for these.
var studioPlatforms = map[string]bool{"neoforge": true}

// neoFallback pins a known-good NeoForge build per MC version for when the
// NeoForged maven is unreachable during project creation.
var neoFallback = map[string]string{
	"1.21.1": "21.1.77",
	"1.21":   "21.0.167",
	"1.20.6": "20.6.119",
	"1.20.4": "20.4.237",
}

func (a *App) studioMod(w http.ResponseWriter, r *http.Request) (*models.StudioMod, bool) {
	mod, err := a.Store.GetStudioMod(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "mod not found")
		return nil, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	return mod, true
}

// --- LLM configuration ---

func (a *App) handleStudioLLMGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.Agent.Config(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Never return API keys; report only their presence.
	type provOut struct {
		Name    string   `json:"name"`
		Kind    string   `json:"kind"`
		BaseURL string   `json:"baseUrl"`
		HasKey  bool     `json:"hasKey"`
		Models  []string `json:"models"`
	}
	out := make([]provOut, 0, len(cfg.Providers))
	for _, p := range cfg.Providers {
		out = append(out, provOut{Name: p.Name, Kind: p.Kind, BaseURL: p.BaseURL, HasKey: p.APIKey != "", Models: p.Models})
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": out, "autoCompactTokens": cfg.AutoCompactTokens})
}

func (a *App) handleStudioLLMPut(w http.ResponseWriter, r *http.Request) {
	var body llm.Config
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	old, _ := a.Agent.Config(r.Context())
	for i := range body.Providers {
		p := &body.Providers[i]
		p.Name = strings.TrimSpace(p.Name)
		p.BaseURL = strings.TrimSpace(p.BaseURL)
		if p.Kind == "" {
			p.Kind = "openai"
		}
		if p.Name == "" || p.BaseURL == "" {
			writeErr(w, http.StatusBadRequest, "provider name and baseUrl are required")
			return
		}
		// An empty key means "keep the stored one" so the UI never has to
		// round-trip secrets.
		if p.APIKey == "" {
			for _, op := range old.Providers {
				if op.Name == p.Name {
					p.APIKey = op.APIKey
				}
			}
		}
	}
	raw, _ := json.Marshal(body)
	if err := a.Store.SetSetting(r.Context(), studio.LLMSettingsKey, string(raw)); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "studio.llm.update", "", nil)
	a.handleStudioLLMGet(w, r)
}

// --- Web search configuration ---

func (a *App) handleStudioSearchGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.Agent.SearchConfig(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"provider": cfg.Provider, "baseUrl": cfg.BaseURL, "hasKey": cfg.APIKey != "",
	})
}

func (a *App) handleStudioSearchPut(w http.ResponseWriter, r *http.Request) {
	var body websearch.Config
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	switch body.Provider {
	case "", "duckduckgo", "brave", "searxng", "off":
	default:
		writeErr(w, http.StatusBadRequest, "unknown search provider")
		return
	}
	// An empty key means "keep the stored one".
	if body.APIKey == "" {
		if old, err := a.Agent.SearchConfig(r.Context()); err == nil {
			body.APIKey = old.APIKey
		}
	}
	raw, _ := json.Marshal(body)
	if err := a.Store.SetSetting(r.Context(), studio.SearchSettingsKey, string(raw)); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "studio.search.update", body.Provider, nil)
	a.handleStudioSearchGet(w, r)
}

// --- Mods CRUD ---

func (a *App) handleStudioList(w http.ResponseWriter, r *http.Request) {
	mods, err := a.Store.ListStudioMods(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if mods == nil {
		mods = []models.StudioMod{}
	}
	for i := range mods {
		mods[i].Running = a.Agent.Running(mods[i].ID)
		mods[i].Building = a.Agent.Building(mods[i].ID)
		mods[i].Links, _ = a.Store.StudioModLinks(r.Context(), mods[i].ID)
	}
	writeJSON(w, http.StatusOK, mods)
}

func (a *App) handleStudioCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Platform    string `json:"platform"`
		MCVersion   string `json:"mcVersion"`
	}
	if err := readJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	if !studioPlatforms[body.Platform] {
		writeErr(w, http.StatusBadRequest, "unsupported platform (available: neoforge)")
		return
	}
	if body.MCVersion == "" {
		writeErr(w, http.StatusBadRequest, "mcVersion is required")
		return
	}

	// Resolve the NeoForge build for the template before touching disk.
	prov, _ := a.Providers.Get("neoforge")
	neoVersion := ""
	if res, err := prov.Resolve(r.Context(), body.MCVersion, ""); err == nil {
		neoVersion = res.LoaderVersion
	} else if fb, ok := neoFallback[body.MCVersion]; ok {
		// The NeoForged maven is occasionally unreachable; fall back to a
		// pinned known-good build so project creation still works.
		neoVersion = fb
	} else {
		writeErr(w, http.StatusBadGateway, "resolve neoforge version: "+err.Error())
		return
	}

	mod := &models.StudioMod{
		ID:          newID(),
		Name:        strings.TrimSpace(body.Name),
		Description: strings.TrimSpace(body.Description),
		Platform:    body.Platform,
		MCVersion:   body.MCVersion,
		Status:      "draft",
	}
	if err := a.Store.CreateStudioMod(r.Context(), mod); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := a.StudioWS.ScaffoldNeoForge(mod.ID, studio.TemplateParams{
		ModID:      studio.ModID(mod.Name),
		Name:       mod.Name,
		MCVersion:  mod.MCVersion,
		NeoVersion: neoVersion,
	}); err != nil {
		_ = a.Store.DeleteStudioMod(r.Context(), mod.ID)
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Index docs in the background if this platform+version set is missing.
	a.ensureDocs(mod.Platform, mod.MCVersion)

	a.Audit.Log(r.Context(), a.actor(r.Context()), "studio.create", mod.ID,
		map[string]any{"name": mod.Name, "platform": mod.Platform, "mc": mod.MCVersion})
	writeJSON(w, http.StatusCreated, mod)
}

func (a *App) handleStudioGet(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	mod.Running = a.Agent.Running(mod.ID)
	mod.Building = a.Agent.Building(mod.ID)
	mod.Links, _ = a.Store.StudioModLinks(r.Context(), mod.ID)
	ds, _ := a.Store.DocSet(r.Context(), mod.Platform, mod.MCVersion)
	writeJSON(w, http.StatusOK, map[string]any{"mod": mod, "docs": ds})
}

func (a *App) handleStudioUpdate(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	var body struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		mod.Name = strings.TrimSpace(*body.Name)
	}
	if body.Description != nil {
		mod.Description = strings.TrimSpace(*body.Description)
	}
	if err := a.Store.UpdateStudioMod(r.Context(), mod); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, mod)
}

func (a *App) handleStudioDelete(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	a.Agent.Stop(mod.ID)
	// Remove distributed jars from linked servers first.
	links, _ := a.Store.StudioModLinks(r.Context(), mod.ID)
	for _, serverID := range links {
		a.removeStudioJar(r.Context(), mod, serverID)
	}
	if err := a.Store.DeleteStudioMod(r.Context(), mod.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = a.StudioWS.Remove(mod.ID)
	a.Audit.Log(r.Context(), a.actor(r.Context()), "studio.delete", mod.ID, map[string]any{"name": mod.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// --- Chat ---

func (a *App) handleStudioMessages(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	msgs, err := a.Store.ListStudioMessages(r.Context(), mod.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if msgs == nil {
		msgs = []models.StudioMessage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"messages":      msgs,
		"running":       a.Agent.Running(mod.ID),
		"contextTokens": a.Agent.ContextTokens(mod, msgs),
	})
}

func (a *App) handleStudioChat(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	var body struct {
		Text  string `json:"text"`
		Model string `json:"model"`
	}
	if err := readJSON(r, &body); err != nil || strings.TrimSpace(body.Text) == "" {
		writeErr(w, http.StatusBadRequest, "text is required")
		return
	}
	if err := a.Agent.Send(r.Context(), mod, body.Text, body.Model); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "started"})
}

func (a *App) handleStudioStop(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	a.Agent.Stop(mod.ID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *App) handleStudioClear(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	if err := a.Agent.Clear(r.Context(), mod.ID); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *App) handleStudioCompact(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	var body struct {
		Model string `json:"model"`
	}
	_ = readJSON(r, &body)
	if err := a.Agent.Compact(r.Context(), mod, body.Model); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleStudioStream is the per-mod SSE stream of agent events.
func (a *App) handleStudioStream(w http.ResponseWriter, r *http.Request) {
	modID := r.PathValue("id")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, cancel := a.Bus.Subscribe()
	defer cancel()

	fmt.Fprintf(w, ": connected\n\n")
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			if ev.Type != "studio" {
				continue
			}
			data, ok := ev.Data.(map[string]any)
			if !ok || data["modId"] != modID {
				continue
			}
			b, _ := json.Marshal(data)
			fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}
}

// --- Files ---

func (a *App) handleStudioFiles(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	files, err := a.StudioWS.ListFiles(mod.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if files == nil {
		files = []string{}
	}
	writeJSON(w, http.StatusOK, files)
}

func (a *App) handleStudioFileGet(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	path := r.URL.Query().Get("path")
	content, err := a.StudioWS.ReadFile(mod.ID, path)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path, "content": content})
}

func (a *App) handleStudioFilePut(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := readJSON(r, &body); err != nil || body.Path == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	if err := a.StudioWS.WriteFile(mod.ID, body.Path, body.Content); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// --- Builds / artifact ---

func (a *App) handleStudioBuild(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	if a.Agent.Running(mod.ID) {
		writeErr(w, http.StatusConflict, "agent is running; it builds on its own")
		return
	}
	// Manual builds run in the background; results arrive over the SSE stream.
	go func() {
		ctx := context.Background()
		_ = a.Agent.RunBuild(ctx, mod)
	}()
	writeJSON(w, http.StatusOK, map[string]string{"status": "started"})
}

func (a *App) handleStudioBuilds(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	builds, err := a.Store.ListStudioBuilds(r.Context(), mod.ID, 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if builds == nil {
		builds = []models.StudioBuild{}
	}
	writeJSON(w, http.StatusOK, builds)
}

func (a *App) handleStudioDownload(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	if mod.JarPath == "" {
		writeErr(w, http.StatusNotFound, "no successful build yet")
		return
	}
	if _, err := os.Stat(mod.JarPath); err != nil {
		writeErr(w, http.StatusNotFound, "jar file is missing; rebuild the mod")
		return
	}
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=%q", studio.ModID(mod.Name)+"-"+mod.MCVersion+".jar"))
	http.ServeFile(w, r, mod.JarPath)
}

// --- Docs ---

func (a *App) handleStudioDocsFetch(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	a.ensureDocsForce(mod.Platform, mod.MCVersion)
	writeJSON(w, http.StatusOK, map[string]string{"status": "started"})
}

// ensureDocs indexes docs in the background when none are present yet.
func (a *App) ensureDocs(platform, version string) {
	go func() {
		ctx := context.Background()
		if ds, err := a.Store.DocSet(ctx, platform, version); err == nil && ds.Pages > 0 {
			return
		}
		a.fetchDocs(ctx, platform, version)
	}()
}

// ensureDocsForce re-downloads even if an index exists.
func (a *App) ensureDocsForce(platform, version string) {
	go a.fetchDocs(context.Background(), platform, version)
}

func (a *App) fetchDocs(ctx context.Context, platform, version string) {
	if !docs.Supported(platform) {
		return
	}
	a.Bus.Publish("notification", map[string]any{
		"level": "info", "title": fmt.Sprintf("Indexing %s %s documentation…", platform, version)})
	n, err := docs.Fetch(ctx, a.Store, platform, version)
	if err != nil {
		a.Bus.Publish("notification", map[string]any{
			"level": "error", "title": "Docs indexing failed", "msg": err.Error()})
		return
	}
	a.Bus.Publish("notification", map[string]any{
		"level": "success", "title": fmt.Sprintf("Indexed %d documentation pages for %s %s", n, platform, version)})
	a.Bus.Publish("studio", map[string]any{"modId": "", "kind": "docs", "platform": platform, "version": version, "pages": n})
}

// --- Server links ---

// studioJarFilename is the stable per-mod filename used on linked servers, so
// a rebuild replaces the previous copy.
func studioJarFilename(mod *models.StudioMod) string {
	return "studio-" + studio.ModID(mod.Name) + "-" + mod.ID + ".jar"
}

func studioTargetDir(mod *models.StudioMod, serverDir string) string {
	sub := "mods"
	if mod.Platform == "paper" || mod.Platform == "purpur" {
		sub = "plugins"
	}
	return filepath.Join(serverDir, sub)
}

func (a *App) handleStudioLink(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	var body struct {
		ServerID string `json:"serverId"`
	}
	if err := readJSON(r, &body); err != nil || body.ServerID == "" {
		writeErr(w, http.StatusBadRequest, "serverId is required")
		return
	}
	sv, err := a.Store.GetServer(r.Context(), body.ServerID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "server not found")
		return
	}
	if err := a.Store.LinkStudioMod(r.Context(), mod.ID, sv.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if mod.JarPath != "" {
		if err := a.deployStudioJar(r.Context(), mod, sv.ID); err != nil {
			writeErr(w, http.StatusInternalServerError, "linked, but jar copy failed: "+err.Error())
			return
		}
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "studio.link", mod.ID, map[string]any{"server": sv.ID})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *App) handleStudioUnlink(w http.ResponseWriter, r *http.Request) {
	mod, ok := a.studioMod(w, r)
	if !ok {
		return
	}
	serverID := r.PathValue("serverId")
	if err := a.Store.UnlinkStudioMod(r.Context(), mod.ID, serverID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.removeStudioJar(r.Context(), mod, serverID)
	a.Audit.Log(r.Context(), a.actor(r.Context()), "studio.unlink", mod.ID, map[string]any{"server": serverID})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// studioAddonKind maps a studio platform to the addon bucket used by the
// server's Addons tab.
func studioAddonKind(mod *models.StudioMod) string {
	if mod.Platform == "paper" || mod.Platform == "purpur" {
		return "plugin"
	}
	return "mod"
}

// studioSourceURL marks an addon as owned by a studio mod, so the Addons tab
// can label it and deleting it there can drop the link too.
func studioSourceURL(modID string) string { return "studio:" + modID }

// deployStudioJar copies the current jar into one linked server and records it
// as an addon — otherwise the jar would sit on disk invisible to the panel.
func (a *App) deployStudioJar(ctx context.Context, mod *models.StudioMod, serverID string) error {
	dir := studioTargetDir(mod, a.Storage.ServerDir(serverID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(mod.JarPath)
	if err != nil {
		return err
	}
	filename := studioJarFilename(mod)
	if err := os.WriteFile(filepath.Join(dir, filename), data, 0o644); err != nil {
		return err
	}
	return a.recordStudioAddon(ctx, mod, serverID, filename, int64(len(data)))
}

// recordStudioAddon creates or refreshes the addons row for a deployed jar.
func (a *App) recordStudioAddon(ctx context.Context, mod *models.StudioMod, serverID, filename string, size int64) error {
	existing, err := a.Store.ListAddons(ctx, serverID)
	if err != nil {
		return err
	}
	for _, ad := range existing {
		if ad.Filename == filename {
			ad.Name = mod.Name
			ad.SizeBytes = size
			return a.Store.UpdateAddon(ctx, &ad)
		}
	}
	return a.Store.CreateAddon(ctx, &models.Addon{
		ID:          newID(),
		ServerID:    serverID,
		Name:        mod.Name,
		Filename:    filename,
		Kind:        studioAddonKind(mod),
		SourceURL:   studioSourceURL(mod.ID),
		Environment: "server",
		Enabled:     true,
		SizeBytes:   size,
	})
}

// removeStudioJar deletes the deployed jar and its addon row (best-effort).
func (a *App) removeStudioJar(ctx context.Context, mod *models.StudioMod, serverID string) {
	filename := studioJarFilename(mod)
	_ = os.Remove(filepath.Join(studioTargetDir(mod, a.Storage.ServerDir(serverID)), filename))
	addons, err := a.Store.ListAddons(ctx, serverID)
	if err != nil {
		return
	}
	for _, ad := range addons {
		if ad.Filename == filename {
			_ = a.Store.DeleteAddon(ctx, ad.ID)
		}
	}
}

// DistributeStudioJar pushes a fresh build to every linked server. Wired as
// Agent.OnBuild.
func (a *App) DistributeStudioJar(ctx context.Context, mod *models.StudioMod, _ string) {
	links, err := a.Store.StudioModLinks(ctx, mod.ID)
	if err != nil {
		return
	}
	for _, serverID := range links {
		if err := a.deployStudioJar(ctx, mod, serverID); err != nil {
			a.Bus.Publish("notification", map[string]any{
				"level": "error", "title": "Failed to deploy " + mod.Name + " to server", "msg": err.Error()})
			continue
		}
		if a.Runner.IsRunning(serverID) {
			a.Bus.Publish("notification", map[string]any{
				"level": "info", "title": mod.Name + " updated on a running server — restart it to apply"})
		}
	}
}
