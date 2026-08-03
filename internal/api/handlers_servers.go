package api

import (
	"fmt"
	"net/http"
	"os"

	"mc-server-panel/internal/mcprops"
	"mc-server-panel/internal/models"
	"mc-server-panel/internal/runner"
	"mc-server-panel/internal/store"
)

func (a *App) handleListServers(w http.ResponseWriter, r *http.Request) {
	servers, err := a.Store.ListServers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]models.Server, 0, len(servers))
	for i := range servers {
		s := servers[i]
		s.Status = a.Runner.Status(s.ID)
		s.Metric = a.Runner.Metric(s.ID)
		out = append(out, s)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) handleGetServer(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	sv.Status = a.Runner.Status(sv.ID)
	sv.Metric = a.Runner.Metric(sv.ID)
	// Surface the effective on-disk properties so the UI's first render matches
	// what the server actually uses (defaults included), not just DB overrides.
	sv.Properties = mcprops.Effective(a.Storage.ServerDir(sv.ID), sv.Properties)
	writeJSON(w, http.StatusOK, sv)
}

type serverInput struct {
	Name          string            `json:"name"`
	Loader        string            `json:"loader"`
	MCVersion     string            `json:"mcVersion"`
	LoaderVersion string            `json:"loaderVersion"`
	Port          int               `json:"port"`
	MemoryMB      int               `json:"memoryMb"`
	JVMArgs       string            `json:"jvmArgs"`
	WorldID       *string           `json:"worldId"`
	Properties    map[string]string `json:"properties"`
	AutoRestart   bool              `json:"autoRestart"`
	InstallCore   bool              `json:"installCore"`
}

func (a *App) handleCreateServer(w http.ResponseWriter, r *http.Request) {
	var in serverInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if in.Name == "" || in.Loader == "" || in.MCVersion == "" {
		writeErr(w, http.StatusBadRequest, "name, loader and mcVersion are required")
		return
	}
	if in.Port == 0 {
		in.Port = 25565
	}
	if in.MemoryMB == 0 {
		in.MemoryMB = 2048
	}
	if in.Properties == nil {
		in.Properties = map[string]string{}
	}

	sv := &models.Server{
		ID: newID(), Name: in.Name, Loader: in.Loader, MCVersion: in.MCVersion,
		LoaderVersion: in.LoaderVersion, Port: in.Port, MemoryMB: in.MemoryMB,
		JVMArgs: in.JVMArgs, WorldID: in.WorldID, Properties: in.Properties,
		AutoRestart: in.AutoRestart,
	}

	warning := a.portWarning(r, in.Port, sv.ID)

	if _, err := a.Storage.EnsureServerDir(sv.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Download the core so the server is immediately runnable.
	if err := a.installCore(r.Context(), sv); err != nil {
		writeErr(w, http.StatusBadGateway, "core install failed: "+err.Error())
		return
	}
	if err := a.Store.CreateServer(r.Context(), sv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sv.WorldID != nil && *sv.WorldID != "" {
		_ = a.applyWorld(r.Context(), sv, *sv.WorldID)
	}
	_ = mcprops.Write(a.Storage.ServerDir(sv.ID), sv.Properties, sv.Port, sv.Properties["level-name"])
	_ = a.syncServerWhitelist(r.Context(), sv)

	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.create", sv.ID,
		map[string]any{"name": sv.Name, "loader": sv.Loader, "version": sv.MCVersion})
	a.Bus.Publish("notification", map[string]any{"level": "success", "title": "Server created: " + sv.Name})
	writeJSON(w, http.StatusCreated, map[string]any{"server": sv, "warning": warning})
}

func (a *App) handleUpdateServer(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	if a.Runner.IsRunning(sv.ID) {
		writeErr(w, http.StatusConflict, "stop the server before editing it")
		return
	}
	var in serverInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}

	prevWorld := ""
	if sv.WorldID != nil {
		prevWorld = *sv.WorldID
	}
	coreChange := in.Loader != "" && (in.Loader != sv.Loader || in.MCVersion != sv.MCVersion || in.LoaderVersion != sv.LoaderVersion)

	if in.Name != "" {
		sv.Name = in.Name
	}
	if in.Loader != "" {
		sv.Loader = in.Loader
	}
	if in.MCVersion != "" {
		sv.MCVersion = in.MCVersion
	}
	sv.LoaderVersion = in.LoaderVersion
	if in.Port != 0 {
		sv.Port = in.Port
	}
	if in.MemoryMB != 0 {
		sv.MemoryMB = in.MemoryMB
	}
	sv.JVMArgs = in.JVMArgs
	sv.AutoRestart = in.AutoRestart
	sv.WorldID = in.WorldID
	if in.Properties != nil {
		sv.Properties = in.Properties
	}

	warning := a.portWarning(r, sv.Port, sv.ID)

	if coreChange {
		if err := a.installCore(r.Context(), sv); err != nil {
			writeErr(w, http.StatusBadGateway, "core install failed: "+err.Error())
			return
		}
	}
	if err := a.Store.UpdateServer(r.Context(), sv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Re-apply world if it changed.
	newWorld := ""
	if sv.WorldID != nil {
		newWorld = *sv.WorldID
	}
	if newWorld != "" && newWorld != prevWorld {
		_ = a.applyWorld(r.Context(), sv, newWorld)
	}
	_ = mcprops.Write(a.Storage.ServerDir(sv.ID), sv.Properties, sv.Port, sv.Properties["level-name"])
	_ = a.syncServerWhitelist(r.Context(), sv)

	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.update", sv.ID, map[string]any{"name": sv.Name})
	a.Bus.Publish("notification", map[string]any{"level": "info", "title": "Server updated: " + sv.Name})
	writeJSON(w, http.StatusOK, map[string]any{"server": sv, "warning": warning})
}

func (a *App) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	if a.Runner.IsRunning(sv.ID) {
		_ = a.Runner.Stop(sv.ID)
	}
	if err := a.Store.DeleteServer(r.Context(), sv.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.RemoveAll(a.Storage.ServerDir(sv.ID))
	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.delete", sv.ID, map[string]any{"name": sv.Name})
	a.Bus.Publish("notification", map[string]any{"level": "info", "title": "Server deleted: " + sv.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *App) handleInstallCore(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	if a.Runner.IsRunning(sv.ID) {
		writeErr(w, http.StatusConflict, "stop the server first")
		return
	}
	var in struct {
		Loader        string `json:"loader"`
		MCVersion     string `json:"mcVersion"`
		LoaderVersion string `json:"loaderVersion"`
	}
	_ = readJSON(r, &in)
	if in.Loader != "" {
		sv.Loader = in.Loader
	}
	if in.MCVersion != "" {
		sv.MCVersion = in.MCVersion
	}
	sv.LoaderVersion = in.LoaderVersion
	if err := a.installCore(r.Context(), sv); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := a.Store.UpdateServer(r.Context(), sv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.core.install", sv.ID,
		map[string]any{"loader": sv.Loader, "version": sv.MCVersion, "loaderVersion": sv.LoaderVersion})
	a.Bus.Publish("notification", map[string]any{"level": "success", "title": "Core installed for " + sv.Name})
	writeJSON(w, http.StatusOK, sv)
}

func (a *App) handleStartServer(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	if sv.CoreJar == "" {
		writeErr(w, http.StatusBadRequest, "no core installed for this server")
		return
	}
	// Live port collision check across running servers.
	if other := a.runningPortOwner(r, sv.Port, sv.ID); other != "" {
		writeErr(w, http.StatusConflict, fmt.Sprintf("port %d already in use by running server %s", sv.Port, other))
		return
	}
	dir := a.Storage.ServerDir(sv.ID)
	_ = mcprops.Write(dir, sv.Properties, sv.Port, sv.Properties["level-name"])
	_ = a.syncServerWhitelist(r.Context(), sv)

	err := a.Runner.Start(runner.StartSpec{
		ID: sv.ID, WorkDir: dir, CoreJar: sv.CoreJar, MemoryMB: sv.MemoryMB, JVMArgs: sv.JVMArgs,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.start", sv.ID, map[string]any{"name": sv.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "starting"})
}

func (a *App) handleStopServer(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	if err := a.Runner.Stop(sv.ID); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.stop", sv.ID, map[string]any{"name": sv.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopping"})
}

func (a *App) handleCommand(w http.ResponseWriter, r *http.Request) {
	sv := a.loadServer(w, r)
	if sv == nil {
		return
	}
	var in struct {
		Command string `json:"command"`
	}
	if err := readJSON(r, &in); err != nil || in.Command == "" {
		writeErr(w, http.StatusBadRequest, "command required")
		return
	}
	if err := a.Runner.SendCommand(sv.ID, in.Command); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "server.command", sv.ID, map[string]any{"command": in.Command})
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

// handleConsole streams a server's console output over SSE.
func (a *App) handleConsole(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, backlog := a.Runner.Subscribe(r.Context(), id)

	// Tell the client this is a fresh snapshot so it replaces its buffer; this
	// keeps the view consistent across (re)connects without losing crash logs.
	fmt.Fprint(w, "data: {\"reset\":true}\n\n")
	for _, line := range backlog {
		fmt.Fprintf(w, "data: %s\n\n", jsonLine(line))
	}
	flusher.Flush()

	if ch == nil {
		// Not running: show the retained logs (a crash trace stays visible). Hold
		// the connection open until the client disconnects so EventSource doesn't
		// reconnect-loop and re-print a "not running" line.
		if len(backlog) == 0 {
			fmt.Fprintf(w, "data: %s\n\n", jsonLine("[server not running]"))
			flusher.Flush()
		}
		<-r.Context().Done()
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case line, ok := <-ch:
			if !ok {
				// Process exited while streaming. Keep the connection open so the
				// final lines stay on screen; the client re-subscribes on the
				// status change to render the retained snapshot.
				<-r.Context().Done()
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", jsonLine(line))
			flusher.Flush()
		}
	}
}

// --- helpers ---

func (a *App) loadServer(w http.ResponseWriter, r *http.Request) *models.Server {
	id := r.PathValue("id")
	sv, err := a.Store.GetServer(r.Context(), id)
	if err == store.ErrNotFound {
		writeErr(w, http.StatusNotFound, "server not found")
		return nil
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return nil
	}
	return sv
}

// persistServerProps saves a server and re-writes its server.properties file so
// configuration changes (e.g. resource pack) land on disk for the next start.
func (a *App) persistServerProps(r *http.Request, sv *models.Server) error {
	if err := a.Store.UpdateServer(r.Context(), sv); err != nil {
		return err
	}
	return mcprops.Write(a.Storage.ServerDir(sv.ID), sv.Properties, sv.Port, sv.Properties["level-name"])
}

func (a *App) portWarning(r *http.Request, port int, exceptID string) string {
	if id, used, _ := a.Store.PortInUse(r.Context(), port, exceptID); used {
		return fmt.Sprintf("port %d is also configured on another server (%s)", port, id)
	}
	return ""
}

func (a *App) runningPortOwner(r *http.Request, port int, exceptID string) string {
	servers, err := a.Store.ListServers(r.Context())
	if err != nil {
		return ""
	}
	for _, s := range servers {
		if s.ID != exceptID && s.Port == port && a.Runner.IsRunning(s.ID) {
			return s.Name
		}
	}
	return ""
}
