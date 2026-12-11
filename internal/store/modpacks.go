package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"mc-server-panel/internal/models"
)

const modpackCols = `SELECT id,server_id,name,source,project_id,version_id,version_name,summary,
	icon_url,mc_version,loader,loader_version,status,error,progress,total,files,created_at`

func scanModpack(row scanner) (*models.Modpack, error) {
	var m models.Modpack
	var files []byte
	err := row.Scan(&m.ID, &m.ServerID, &m.Name, &m.Source, &m.ProjectID, &m.VersionID,
		&m.VersionName, &m.Summary, &m.IconURL, &m.MCVersion, &m.Loader, &m.LoaderVersion,
		&m.Status, &m.Error, &m.Progress, &m.Total, &files, &m.CreatedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(files, &m.Files)
	return &m, nil
}

func (s *Store) ListModpacks(ctx context.Context, serverID string) ([]models.Modpack, error) {
	rows, err := s.pool.Query(ctx, modpackCols+` FROM modpacks WHERE server_id=$1 ORDER BY created_at`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Modpack
	for rows.Next() {
		m, err := scanModpack(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (s *Store) GetModpack(ctx context.Context, id string) (*models.Modpack, error) {
	m, err := scanModpack(s.pool.QueryRow(ctx, modpackCols+` FROM modpacks WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

func (s *Store) CreateModpack(ctx context.Context, m *models.Modpack) error {
	files, _ := json.Marshal(m.Files)
	_, err := s.pool.Exec(ctx,
		`INSERT INTO modpacks(id,server_id,name,source,project_id,version_id,version_name,summary,
		 icon_url,mc_version,loader,loader_version,status,error,progress,total,files)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		m.ID, m.ServerID, m.Name, m.Source, m.ProjectID, m.VersionID, m.VersionName, m.Summary,
		m.IconURL, m.MCVersion, m.Loader, m.LoaderVersion, m.Status, m.Error, m.Progress, m.Total, files)
	return err
}

// UpdateModpack persists the mutable install state of a pack.
func (s *Store) UpdateModpack(ctx context.Context, m *models.Modpack) error {
	files, _ := json.Marshal(m.Files)
	ct, err := s.pool.Exec(ctx,
		`UPDATE modpacks SET name=$2,version_id=$3,version_name=$4,mc_version=$5,loader=$6,
		 loader_version=$7,status=$8,error=$9,progress=$10,total=$11,files=$12 WHERE id=$1`,
		m.ID, m.Name, m.VersionID, m.VersionName, m.MCVersion, m.Loader, m.LoaderVersion,
		m.Status, m.Error, m.Progress, m.Total, files)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetModpackProgress records how far an in-flight install has come without
// rewriting the rest of the row.
func (s *Store) SetModpackProgress(ctx context.Context, id string, progress, total int) error {
	_, err := s.pool.Exec(ctx, `UPDATE modpacks SET progress=$2,total=$3 WHERE id=$1`, id, progress, total)
	return err
}

// DeleteModpack drops the pack row and detaches nothing else; the caller is
// responsible for the add-on rows and the files on disk.
func (s *Store) DeleteModpack(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM modpacks WHERE id=$1`, id)
	return err
}

// DeleteModpackAddons removes every add-on row belonging to a pack.
func (s *Store) DeleteModpackAddons(ctx context.Context, modpackID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM addons WHERE modpack_id=$1`, modpackID)
	return err
}

// AnyAddonEnabled reports whether at least one add-on pointing at a file is
// switched on, which decides whether the file itself stays enabled on disk.
func (s *Store) AnyAddonEnabled(ctx context.Context, serverID, kind, filename string) (bool, error) {
	var any bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM addons WHERE server_id=$1 AND kind=$2 AND filename=$3 AND enabled)`,
		serverID, kind, filename).Scan(&any)
	return any, err
}

// CountAddonsByFile reports how many add-ons on a server still point at the
// same file, so a shared jar is not deleted while another collection needs it.
func (s *Store) CountAddonsByFile(ctx context.Context, serverID, kind, filename string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM addons WHERE server_id=$1 AND kind=$2 AND filename=$3`,
		serverID, kind, filename).Scan(&n)
	return n, err
}
