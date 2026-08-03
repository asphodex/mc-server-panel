package api

import (
	"context"
	"net/http"
	"strings"

	"mc-server-panel/internal/mcprops"
	"mc-server-panel/internal/models"
	"mc-server-panel/internal/store"
	"mc-server-panel/internal/whitelist"
)

// --- Global whitelist ---

func (a *App) handleListGlobalWhitelist(w http.ResponseWriter, r *http.Request) {
	entries, err := a.Store.ListWhitelist(r.Context(), "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (a *App) handleAddGlobalWhitelist(w http.ResponseWriter, r *http.Request) {
	entry, ok := a.addWhitelistEntry(w, r, "")
	if !ok {
		return
	}
	a.syncAllWhitelists(r.Context())
	a.Audit.Log(r.Context(), a.actor(r.Context()), "whitelist.add", "global",
		map[string]any{"player": entry.Name})
	writeJSON(w, http.StatusCreated, entry)
}

func (a *App) handleDeleteGlobalWhitelist(w http.ResponseWriter, r *http.Request) {
	entry, err := a.Store.DeleteWhitelistEntry(r.Context(), r.PathValue("entryId"))
	if err == store.ErrNotFound {
		writeErr(w, http.StatusNotFound, "entry not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.syncAllWhitelists(r.Context())
	a.Audit.Log(r.Context(), a.actor(r.Context()), "whitelist.remove", "global",
		map[string]any{"player": entry.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// --- Per-server whitelist ---

func (a *App) handleServerWhitelist(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	global, err := a.Store.ListWhitelist(r.Context(), "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	own, err := a.Store.ListWhitelist(r.Context(), sv.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"global": global, "server": own})
}

func (a *App) handleAddServerWhitelist(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	entry, ok := a.addWhitelistEntry(w, r, sv.ID)
	if !ok {
		return
	}
	_ = a.syncServerWhitelist(r.Context(), sv)
	a.Audit.Log(r.Context(), a.actor(r.Context()), "whitelist.add", sv.ID,
		map[string]any{"player": entry.Name})
	writeJSON(w, http.StatusCreated, entry)
}

func (a *App) handleDeleteServerWhitelist(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	entry, err := a.Store.DeleteWhitelistEntry(r.Context(), r.PathValue("entryId"))
	if err == store.ErrNotFound {
		writeErr(w, http.StatusNotFound, "entry not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = a.syncServerWhitelist(r.Context(), sv)
	a.Audit.Log(r.Context(), a.actor(r.Context()), "whitelist.remove", sv.ID,
		map[string]any{"player": entry.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// --- helpers ---

// addWhitelistEntry validates the posted name, resolves its Mojang UUID
// (best-effort) and stores the entry. Reports success via ok.
func (a *App) addWhitelistEntry(w http.ResponseWriter, r *http.Request, serverID string) (*models.WhitelistEntry, bool) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return nil, false
	}
	name := strings.TrimSpace(in.Name)
	if !whitelist.ValidName(name) {
		writeErr(w, http.StatusBadRequest, "invalid player name (letters, digits and _ only, max 16 chars)")
		return nil, false
	}
	entry := &models.WhitelistEntry{
		ID: newID(), ServerID: serverID, Name: name,
		UUID: whitelist.ResolveUUID(r.Context(), name),
	}
	if err := a.Store.AddWhitelistEntry(r.Context(), entry); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	return entry, true
}

// syncServerWhitelist produces <serverDir>/whitelist.json from the global list
// plus the server's own entries, and tells a running server to reload it. The
// file is written even when white-list=false so enabling the flag later just
// picks it up.
func (a *App) syncServerWhitelist(ctx context.Context, sv *models.Server) error {
	global, err := a.Store.ListWhitelist(ctx, "")
	if err != nil {
		return err
	}
	own, err := a.Store.ListWhitelist(ctx, sv.ID)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	entries := make([]models.WhitelistEntry, 0, len(global)+len(own))
	for _, e := range append(own, global...) {
		key := strings.ToLower(e.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		entries = append(entries, e)
	}
	dir := a.Storage.ServerDir(sv.ID)
	online := mcprops.Effective(dir, sv.Properties)["online-mode"] != "false"
	if err := whitelist.WriteFile(dir, entries, online); err != nil {
		return err
	}
	if a.Runner.IsRunning(sv.ID) {
		_ = a.Runner.SendCommand(sv.ID, "whitelist reload")
	}
	return nil
}

// syncAllWhitelists re-renders whitelist.json for every server (best-effort).
func (a *App) syncAllWhitelists(ctx context.Context) {
	servers, err := a.Store.ListServers(ctx)
	if err != nil {
		return
	}
	for i := range servers {
		_ = a.syncServerWhitelist(ctx, &servers[i])
	}
}
