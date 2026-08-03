package store

import (
	"context"

	"mc-server-panel/internal/models"
)

// DocHit is one full-text search result over indexed documentation.
type DocHit struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

// ReplaceDocs atomically swaps the indexed pages for a platform+version.
// pages maps path -> [title, content].
func (s *Store) ReplaceDocs(ctx context.Context, platform, version string, pages map[string][2]string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx,
		`DELETE FROM docs_pages WHERE platform=$1 AND version=$2`, platform, version); err != nil {
		return err
	}
	for path, tc := range pages {
		if _, err := tx.Exec(ctx,
			`INSERT INTO docs_pages(platform,version,path,title,content) VALUES($1,$2,$3,$4,$5)`,
			platform, version, path, tc[0], tc[1]); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// DocSet reports how many pages are indexed for a platform+version (0 = none).
func (s *Store) DocSet(ctx context.Context, platform, version string) (models.DocSet, error) {
	ds := models.DocSet{Platform: platform, Version: version}
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM docs_pages WHERE platform=$1 AND version=$2`,
		platform, version).Scan(&ds.Pages)
	return ds, err
}

// SearchDocs runs a websearch-style full-text query over the doc set.
func (s *Store) SearchDocs(ctx context.Context, platform, version, query string, limit int) ([]DocHit, error) {
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	rows, err := s.pool.Query(ctx,
		`SELECT path, title,
		        ts_headline('english', content, q, 'MaxFragments=2, MaxWords=40, MinWords=10')
		 FROM docs_pages, websearch_to_tsquery('english', $3) q
		 WHERE platform=$1 AND version=$2 AND tsv @@ q
		 ORDER BY ts_rank(tsv, q) DESC
		 LIMIT $4`,
		platform, version, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DocHit
	for rows.Next() {
		var h DocHit
		if err := rows.Scan(&h.Path, &h.Title, &h.Snippet); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ReadDoc returns the stored content of one documentation page.
func (s *Store) ReadDoc(ctx context.Context, platform, version, path string) (string, error) {
	var content string
	err := s.pool.QueryRow(ctx,
		`SELECT content FROM docs_pages WHERE platform=$1 AND version=$2 AND path=$3`,
		platform, version, path).Scan(&content)
	if err != nil {
		return "", ErrNotFound
	}
	return content, nil
}

// ListDocPaths returns every indexed page path for a doc set.
func (s *Store) ListDocPaths(ctx context.Context, platform, version string) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT path FROM docs_pages WHERE platform=$1 AND version=$2 ORDER BY path`, platform, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
