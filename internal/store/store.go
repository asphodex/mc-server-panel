package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"mc-server-panel/internal/models"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Store provides CRUD access to the panel's persistent entities.
type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// --- Servers ---

func (s *Store) ListServers(ctx context.Context) ([]models.Server, error) {
	rows, err := s.pool.Query(ctx, serverCols+` FROM servers ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Server
	for rows.Next() {
		sv, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sv)
	}
	return out, rows.Err()
}

func (s *Store) GetServer(ctx context.Context, id string) (*models.Server, error) {
	row := s.pool.QueryRow(ctx, serverCols+` FROM servers WHERE id=$1`, id)
	sv, err := scanServer(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return sv, err
}

func (s *Store) CreateServer(ctx context.Context, m *models.Server) error {
	props, _ := json.Marshal(m.Properties)
	_, err := s.pool.Exec(ctx,
		`INSERT INTO servers(id,name,loader,mc_version,loader_version,port,memory_mb,jvm_args,world_id,core_jar,properties,auto_restart)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		m.ID, m.Name, m.Loader, m.MCVersion, m.LoaderVersion, m.Port, m.MemoryMB,
		m.JVMArgs, m.WorldID, m.CoreJar, props, m.AutoRestart)
	return err
}

func (s *Store) UpdateServer(ctx context.Context, m *models.Server) error {
	props, _ := json.Marshal(m.Properties)
	ct, err := s.pool.Exec(ctx,
		`UPDATE servers SET name=$2,loader=$3,mc_version=$4,loader_version=$5,port=$6,
		 memory_mb=$7,jvm_args=$8,world_id=$9,core_jar=$10,properties=$11,auto_restart=$12,updated_at=now()
		 WHERE id=$1`,
		m.ID, m.Name, m.Loader, m.MCVersion, m.LoaderVersion, m.Port, m.MemoryMB,
		m.JVMArgs, m.WorldID, m.CoreJar, props, m.AutoRestart)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteServer(ctx context.Context, id string) error {
	// whitelist_entries has no FK on servers (server_id='' means global), so
	// cascade by hand.
	if _, err := s.pool.Exec(ctx, `DELETE FROM whitelist_entries WHERE server_id=$1`, id); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM servers WHERE id=$1`, id)
	return err
}

// PortInUse reports the id of another server already bound to the port, if any.
func (s *Store) PortInUse(ctx context.Context, port int, exceptID string) (string, bool, error) {
	var id string
	err := s.pool.QueryRow(ctx,
		`SELECT id FROM servers WHERE port=$1 AND id<>$2 LIMIT 1`, port, exceptID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

const serverCols = `SELECT id,name,loader,mc_version,loader_version,port,memory_mb,jvm_args,world_id,core_jar,properties,auto_restart,created_at,updated_at`

type scanner interface {
	Scan(dest ...any) error
}

func scanServer(row scanner) (*models.Server, error) {
	var m models.Server
	var props []byte
	err := row.Scan(&m.ID, &m.Name, &m.Loader, &m.MCVersion, &m.LoaderVersion, &m.Port,
		&m.MemoryMB, &m.JVMArgs, &m.WorldID, &m.CoreJar, &props, &m.AutoRestart,
		&m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return nil, err
	}
	m.Properties = map[string]string{}
	_ = json.Unmarshal(props, &m.Properties)
	return &m, nil
}

// --- Worlds ---

func (s *Store) ListWorlds(ctx context.Context) ([]models.World, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id,name,mc_version,source,seed,size_bytes,notes,created_at FROM worlds ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.World
	for rows.Next() {
		var w models.World
		if err := rows.Scan(&w.ID, &w.Name, &w.MCVersion, &w.Source, &w.Seed, &w.SizeBytes, &w.Notes, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) GetWorld(ctx context.Context, id string) (*models.World, error) {
	var w models.World
	err := s.pool.QueryRow(ctx,
		`SELECT id,name,mc_version,source,seed,size_bytes,notes,created_at FROM worlds WHERE id=$1`, id).
		Scan(&w.ID, &w.Name, &w.MCVersion, &w.Source, &w.Seed, &w.SizeBytes, &w.Notes, &w.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &w, err
}

func (s *Store) CreateWorld(ctx context.Context, w *models.World) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO worlds(id,name,mc_version,source,seed,size_bytes,notes) VALUES($1,$2,$3,$4,$5,$6,$7)`,
		w.ID, w.Name, w.MCVersion, w.Source, w.Seed, w.SizeBytes, w.Notes)
	return err
}

func (s *Store) UpdateWorldSize(ctx context.Context, id string, size int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE worlds SET size_bytes=$2 WHERE id=$1`, id, size)
	return err
}

func (s *Store) DeleteWorld(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM worlds WHERE id=$1`, id)
	return err
}

// --- Addons ---

const addonCols = `SELECT id,server_id,modpack_id,name,filename,kind,source_url,environment,enabled,size_bytes,created_at`

func scanAddon(row scanner) (*models.Addon, error) {
	var a models.Addon
	err := row.Scan(&a.ID, &a.ServerID, &a.ModpackID, &a.Name, &a.Filename, &a.Kind,
		&a.SourceURL, &a.Environment, &a.Enabled, &a.SizeBytes, &a.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) ListAddons(ctx context.Context, serverID string) ([]models.Addon, error) {
	rows, err := s.pool.Query(ctx, addonCols+` FROM addons WHERE server_id=$1 ORDER BY created_at`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Addon
	for rows.Next() {
		a, err := scanAddon(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *Store) CreateAddon(ctx context.Context, a *models.Addon) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO addons(id,server_id,modpack_id,name,filename,kind,source_url,environment,enabled,size_bytes)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		a.ID, a.ServerID, a.ModpackID, a.Name, a.Filename, a.Kind, a.SourceURL, a.Environment, a.Enabled, a.SizeBytes)
	return err
}

func (s *Store) GetAddon(ctx context.Context, id string) (*models.Addon, error) {
	a, err := scanAddon(s.pool.QueryRow(ctx, addonCols+` FROM addons WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

func (s *Store) UpdateAddon(ctx context.Context, a *models.Addon) error {
	ct, err := s.pool.Exec(ctx,
		`UPDATE addons SET modpack_id=$2,name=$3,kind=$4,source_url=$5,environment=$6,enabled=$7,size_bytes=$8 WHERE id=$1`,
		a.ID, a.ModpackID, a.Name, a.Kind, a.SourceURL, a.Environment, a.Enabled, a.SizeBytes)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteAddon(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM addons WHERE id=$1`, id)
	return err
}
