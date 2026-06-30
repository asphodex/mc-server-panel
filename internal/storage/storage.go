package storage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Storage manages the on-disk data layout for the panel. Everything lives under
// a single data directory so it is trivially backed up or mounted as a volume.
type Storage struct {
	Root   string
	client *http.Client
}

func New(root string) (*Storage, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	s := &Storage{Root: abs, client: &http.Client{Timeout: 30 * time.Minute}}
	for _, d := range []string{s.ServersDir(), s.WorldsDir(), s.CoresDir(), s.TmpDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Storage) ServersDir() string         { return filepath.Join(s.Root, "servers") }
func (s *Storage) WorldsDir() string          { return filepath.Join(s.Root, "worlds") }
func (s *Storage) CoresDir() string           { return filepath.Join(s.Root, "cores") }
func (s *Storage) TmpDir() string             { return filepath.Join(s.Root, "tmp") }
func (s *Storage) ServerDir(id string) string { return filepath.Join(s.ServersDir(), id) }
func (s *Storage) WorldDir(id string) string  { return filepath.Join(s.WorldsDir(), id) }

// EnsureServerDir creates the working directory for a server.
func (s *Storage) EnsureServerDir(id string) (string, error) {
	dir := s.ServerDir(id)
	for _, sub := range []string{"", "mods", "plugins", "world"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// Download fetches a URL to dest, streaming to disk. It returns the byte count.
func (s *Storage) Download(ctx context.Context, url, dest string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "mc-server-panel/1.0")
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("download %s: status %d", url, resp.StatusCode)
	}
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, resp.Body)
	f.Close()
	if err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return 0, err
	}
	return n, nil
}

// DirSize returns the total size of a directory tree in bytes.
func DirSize(path string) int64 {
	var total int64
	filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}
