package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"mc-server-panel/internal/models"
)

// The login_attempts table only holds failed attempts; a successful login
// clears the IP's rows, so the row count per IP is the live failure streak.

// RecordFailedLogin stores a failed login attempt for an IP.
func (s *Store) RecordFailedLogin(ctx context.Context, ip, username string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO login_attempts(ip, username) VALUES($1,$2)`, ip, username)
	return err
}

// FailedLoginCount returns the number of failed attempts recorded for an IP.
func (s *Store) FailedLoginCount(ctx context.Context, ip string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM login_attempts WHERE ip=$1`, ip).Scan(&n)
	return n, err
}

// ClearFailedLogins removes attempts for one IP, or every IP when ip is empty.
func (s *Store) ClearFailedLogins(ctx context.Context, ip string) error {
	if ip == "" {
		_, err := s.pool.Exec(ctx, `DELETE FROM login_attempts`)
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM login_attempts WHERE ip=$1`, ip)
	return err
}

// BanIP bans an address until the given time (upserting any existing ban).
func (s *Store) BanIP(ctx context.Context, ip string, until time.Time, reason string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO ip_bans(ip, expires_at, reason) VALUES($1,$2,$3)
		 ON CONFLICT(ip) DO UPDATE SET banned_at=now(), expires_at=EXCLUDED.expires_at, reason=EXCLUDED.reason`,
		ip, until, reason)
	return err
}

// IPBanUntil returns the expiry of an active ban for the IP, if any.
func (s *Store) IPBanUntil(ctx context.Context, ip string) (time.Time, bool) {
	var until time.Time
	err := s.pool.QueryRow(ctx,
		`SELECT expires_at FROM ip_bans WHERE ip=$1 AND expires_at > now()`, ip).Scan(&until)
	if errors.Is(err, pgx.ErrNoRows) || err != nil {
		return time.Time{}, false
	}
	return until, true
}

// Unban lifts a ban and resets the failure counter for the IP.
func (s *Store) Unban(ctx context.Context, ip string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM ip_bans WHERE ip=$1`, ip); err != nil {
		return err
	}
	return s.ClearFailedLogins(ctx, ip)
}

// LoginAttemptSummaries groups failed attempts per IP, newest activity first.
func (s *Store) LoginAttemptSummaries(ctx context.Context) ([]models.LoginAttemptSummary, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT ip, count(*)::int, max(ts), array_agg(DISTINCT username)
		 FROM login_attempts GROUP BY ip ORDER BY max(ts) DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.LoginAttemptSummary{}
	for rows.Next() {
		var m models.LoginAttemptSummary
		if err := rows.Scan(&m.IP, &m.Count, &m.LastTS, &m.Usernames); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// RecentFailedLogins returns the latest individual failed attempts.
func (s *Store) RecentFailedLogins(ctx context.Context, limit int) ([]models.LoginAttempt, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, ip, username, ts FROM login_attempts ORDER BY ts DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.LoginAttempt{}
	for rows.Next() {
		var m models.LoginAttempt
		if err := rows.Scan(&m.ID, &m.IP, &m.Username, &m.TS); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ListBans returns active bans, pruning expired ones on the way.
func (s *Store) ListBans(ctx context.Context) ([]models.IPBan, error) {
	_, _ = s.pool.Exec(ctx, `DELETE FROM ip_bans WHERE expires_at <= now()`)
	rows, err := s.pool.Query(ctx,
		`SELECT ip, banned_at, expires_at, reason FROM ip_bans ORDER BY banned_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.IPBan{}
	for rows.Next() {
		var b models.IPBan
		if err := rows.Scan(&b.IP, &b.BannedAt, &b.ExpiresAt, &b.Reason); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
