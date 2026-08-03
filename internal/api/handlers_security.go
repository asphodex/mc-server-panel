package api

import (
	"net"
	"net/http"
	"strings"
)

// clientIP extracts the caller's address, preferring proxy headers (the panel
// commonly sits behind a reverse proxy) over the socket peer.
func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		if i := strings.IndexByte(v, ','); i > 0 {
			v = v[:i]
		}
		return strings.TrimSpace(v)
	}
	if v := r.Header.Get("X-Real-Ip"); v != "" {
		return v
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// handleSecurityLogins reports failed login attempts (grouped per IP and as a
// recent feed) plus active IP bans for the admin panel.
func (a *App) handleSecurityLogins(w http.ResponseWriter, r *http.Request) {
	summaries, err := a.Store.LoginAttemptSummaries(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	recent, err := a.Store.RecentFailedLogins(r.Context(), 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	bans, err := a.Store.ListBans(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range summaries {
		for _, b := range bans {
			if b.IP == summaries[i].IP {
				until := b.ExpiresAt
				summaries[i].BannedUntil = &until
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summaries": summaries,
		"recent":    recent,
		"bans":      bans,
	})
}

func (a *App) handleUnbanIP(w http.ResponseWriter, r *http.Request) {
	ip := r.PathValue("ip")
	if err := a.Store.Unban(r.Context(), ip); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "security.unban", ip, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleClearLoginAttempts resets failure counters (?ip= for one address).
func (a *App) handleClearLoginAttempts(w http.ResponseWriter, r *http.Request) {
	ip := r.URL.Query().Get("ip")
	if err := a.Store.ClearFailedLogins(r.Context(), ip); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.Audit.Log(r.Context(), a.actor(r.Context()), "security.attempts.clear", ip, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
