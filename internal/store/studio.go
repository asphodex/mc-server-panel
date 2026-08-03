package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"mc-server-panel/internal/models"
)

// --- Studio mods ---

const studioModCols = `SELECT id,name,description,platform,mc_version,status,jar_path,created_at,updated_at`

func scanStudioMod(row scanner) (*models.StudioMod, error) {
	var m models.StudioMod
	err := row.Scan(&m.ID, &m.Name, &m.Description, &m.Platform, &m.MCVersion,
		&m.Status, &m.JarPath, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &m, err
}

func (s *Store) ListStudioMods(ctx context.Context) ([]models.StudioMod, error) {
	rows, err := s.pool.Query(ctx, studioModCols+` FROM studio_mods ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.StudioMod
	for rows.Next() {
		m, err := scanStudioMod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (s *Store) GetStudioMod(ctx context.Context, id string) (*models.StudioMod, error) {
	return scanStudioMod(s.pool.QueryRow(ctx, studioModCols+` FROM studio_mods WHERE id=$1`, id))
}

func (s *Store) CreateStudioMod(ctx context.Context, m *models.StudioMod) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO studio_mods(id,name,description,platform,mc_version,status,jar_path)
		 VALUES($1,$2,$3,$4,$5,$6,$7)`,
		m.ID, m.Name, m.Description, m.Platform, m.MCVersion, m.Status, m.JarPath)
	return err
}

func (s *Store) UpdateStudioMod(ctx context.Context, m *models.StudioMod) error {
	ct, err := s.pool.Exec(ctx,
		`UPDATE studio_mods SET name=$2,description=$3,platform=$4,mc_version=$5,status=$6,jar_path=$7,updated_at=now()
		 WHERE id=$1`,
		m.ID, m.Name, m.Description, m.Platform, m.MCVersion, m.Status, m.JarPath)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) DeleteStudioMod(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM studio_mods WHERE id=$1`, id)
	return err
}

// --- Chat messages ---

func (s *Store) ListStudioMessages(ctx context.Context, modID string) ([]models.StudioMessage, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id,mod_id,role,content,ts FROM studio_messages WHERE mod_id=$1 ORDER BY id`, modID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.StudioMessage
	for rows.Next() {
		var m models.StudioMessage
		var content []byte
		if err := rows.Scan(&m.ID, &m.ModID, &m.Role, &content, &m.TS); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(content, &m.Blocks)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) AddStudioMessage(ctx context.Context, m *models.StudioMessage) error {
	content, _ := json.Marshal(m.Blocks)
	return s.pool.QueryRow(ctx,
		`INSERT INTO studio_messages(mod_id,role,content) VALUES($1,$2,$3) RETURNING id,ts`,
		m.ModID, m.Role, content).Scan(&m.ID, &m.TS)
}

func (s *Store) ClearStudioMessages(ctx context.Context, modID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM studio_messages WHERE mod_id=$1`, modID)
	return err
}

// --- Builds ---

func (s *Store) AddStudioBuild(ctx context.Context, b *models.StudioBuild) error {
	return s.pool.QueryRow(ctx,
		`INSERT INTO studio_builds(mod_id,ok,log,jar_path) VALUES($1,$2,$3,$4) RETURNING id,ts`,
		b.ModID, b.OK, b.Log, b.JarPath).Scan(&b.ID, &b.TS)
}

func (s *Store) ListStudioBuilds(ctx context.Context, modID string, limit int) ([]models.StudioBuild, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id,mod_id,ok,log,jar_path,ts FROM studio_builds WHERE mod_id=$1 ORDER BY id DESC LIMIT $2`,
		modID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.StudioBuild
	for rows.Next() {
		var b models.StudioBuild
		if err := rows.Scan(&b.ID, &b.ModID, &b.OK, &b.Log, &b.JarPath, &b.TS); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// --- Server links ---

func (s *Store) LinkStudioMod(ctx context.Context, modID, serverID string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO studio_links(mod_id,server_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, modID, serverID)
	return err
}

func (s *Store) UnlinkStudioMod(ctx context.Context, modID, serverID string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM studio_links WHERE mod_id=$1 AND server_id=$2`, modID, serverID)
	return err
}

func (s *Store) StudioModLinks(ctx context.Context, modID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT server_id FROM studio_links WHERE mod_id=$1`, modID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// --- Settings (generic key/value) ---

func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO settings(key,value) VALUES($1,$2)
		 ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, key, value)
	return err
}
