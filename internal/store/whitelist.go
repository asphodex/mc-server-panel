package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"mc-server-panel/internal/models"
)

// ListWhitelist returns entries for a server, or the global list when serverID
// is empty.
func (s *Store) ListWhitelist(ctx context.Context, serverID string) ([]models.WhitelistEntry, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, server_id, name, uuid, created_at FROM whitelist_entries
		 WHERE server_id=$1 ORDER BY created_at`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.WhitelistEntry{}
	for rows.Next() {
		var e models.WhitelistEntry
		if err := rows.Scan(&e.ID, &e.ServerID, &e.Name, &e.UUID, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddWhitelistEntry inserts a player; re-adding an existing name refreshes its
// UUID instead of erroring.
func (s *Store) AddWhitelistEntry(ctx context.Context, e *models.WhitelistEntry) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO whitelist_entries(id, server_id, name, uuid) VALUES($1,$2,$3,$4)
		 ON CONFLICT (server_id, lower(name)) DO UPDATE SET uuid=EXCLUDED.uuid`,
		e.ID, e.ServerID, e.Name, e.UUID)
	return err
}

// DeleteWhitelistEntry removes an entry and returns it (for sync targeting).
func (s *Store) DeleteWhitelistEntry(ctx context.Context, id string) (*models.WhitelistEntry, error) {
	var e models.WhitelistEntry
	err := s.pool.QueryRow(ctx,
		`DELETE FROM whitelist_entries WHERE id=$1 RETURNING id, server_id, name, uuid, created_at`, id).
		Scan(&e.ID, &e.ServerID, &e.Name, &e.UUID, &e.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &e, err
}
