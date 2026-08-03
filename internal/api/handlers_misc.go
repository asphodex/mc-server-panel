package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"mc-server-panel/internal/models"
)

// maxLoginAttempts failed logins from one IP trigger a one-month ban.
const maxLoginAttempts = 3

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	ip := clientIP(r)
	if until, banned := a.Store.IPBanUntil(r.Context(), ip); banned {
		// Keep recording so the admin view shows ongoing attempts.
		_ = a.Store.RecordFailedLogin(r.Context(), ip, body.Username)
		writeErr(w, http.StatusTooManyRequests,
			"too many failed attempts; this IP is banned until "+until.UTC().Format("2006-01-02 15:04 UTC"))
		return
	}
	if !a.Auth.Authenticate(r.Context(), body.Username, body.Password) {
		_ = a.Store.RecordFailedLogin(r.Context(), ip, body.Username)
		n, _ := a.Store.FailedLoginCount(r.Context(), ip)
		if n >= maxLoginAttempts {
			until := time.Now().AddDate(0, 1, 0)
			_ = a.Store.BanIP(r.Context(), ip, until, fmt.Sprintf("%d failed login attempts", n))
			a.Audit.Log(r.Context(), body.Username, "login.ban", ip,
				map[string]any{"attempts": n, "until": until})
			a.Bus.Publish("notification", map[string]any{
				"level": "error", "title": "IP banned after failed logins: " + ip})
			writeErr(w, http.StatusTooManyRequests, "too many failed attempts; this IP is banned for 1 month")
			return
		}
		a.Audit.Log(r.Context(), body.Username, "login.failed", ip, map[string]any{"attempt": n})
		writeErr(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	// A successful login resets this IP's failure streak.
	_ = a.Store.ClearFailedLogins(r.Context(), ip)
	token, err := a.Auth.Issue(body.Username)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), body.Username, "login.success", ip, nil)
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "user": body.Username})
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"user": a.actor(r.Context())})
}

func (a *App) handleChangeCredentials(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if err := a.Auth.ChangeCredentials(r.Context(), body.Username, body.Password); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "account.update", "", nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *App) handleLoaders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Providers.Loaders())
}

func (a *App) handleVersions(w http.ResponseWriter, r *http.Request) {
	loader := r.PathValue("loader")
	p, ok := a.Providers.Get(loader)
	if !ok {
		writeErr(w, http.StatusNotFound, "unknown loader")
		return
	}
	versions, err := p.Versions(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "provider error: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, versions)
}

func (a *App) handleAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	entries, total, err := a.Audit.List(r.Context(), limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if entries == nil {
		entries = []models.AuditEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "total": total, "offset": offset})
}

// handleClearAudit prunes the audit log. ?days=N keeps recent entries; omitting
// it (or days<=0) clears everything.
func (a *App) handleClearAudit(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	n, err := a.Audit.Clear(r.Context(), days)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "audit.clear", "", map[string]any{"removed": n, "olderThanDays": days})
	writeJSON(w, http.StatusOK, map[string]any{"removed": n})
}

func (a *App) handleDashboard(w http.ResponseWriter, r *http.Request) {
	servers, err := a.Store.ListServers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	worlds, _ := a.Store.ListWorlds(r.Context())

	running, players := 0, 0
	var totalMem float64
	enriched := make([]models.Server, 0, len(servers))
	for i := range servers {
		s := servers[i]
		s.Status = a.Runner.Status(s.ID)
		if a.Runner.IsRunning(s.ID) {
			running++
			if m := a.Runner.Metric(s.ID); m != nil {
				s.Metric = m
				players += m.Players
				totalMem += m.MemoryMB
			}
		}
		enriched = append(enriched, s)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"servers":      enriched,
		"totalServers": len(servers),
		"running":      running,
		"worlds":       len(worlds),
		"players":      players,
		"memoryMb":     totalMem,
	})
}

// handleEvents is the global Server-Sent Events stream for live UI updates.
func (a *App) handleEvents(w http.ResponseWriter, r *http.Request) {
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
			data, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
			flusher.Flush()
		}
	}
}
