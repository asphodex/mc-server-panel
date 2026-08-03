// Package studio implements the Mod Studio: agent-built mod/plugin projects
// with an on-disk Gradle workspace per mod, a sandboxed docker build, and an
// LLM agent loop with documentation/file/build tools.
package studio

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// skipDirs are workspace directories hidden from the agent and the editor.
var skipDirs = map[string]bool{
	".gradle": true, "build": true, ".git": true, "gradle": true, "run": true, "runs": true,
}

// Workspace manages per-mod project directories under root (DATA_DIR/studio).
type Workspace struct {
	Root string
}

func NewWorkspace(dataDir string) (*Workspace, error) {
	// Docker volume mounts require absolute paths.
	abs, err := filepath.Abs(filepath.Join(dataDir, "studio"))
	if err != nil {
		return nil, err
	}
	w := &Workspace{Root: abs}
	if err := os.MkdirAll(w.Root, 0o755); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Workspace) ModDir(id string) string { return filepath.Join(w.Root, id) }
func (w *Workspace) Dir(id string) string    { return filepath.Join(w.Root, id, "workspace") }
func (w *Workspace) CacheDir() string        { return filepath.Join(w.Root, "gradle-cache") }

// Remove deletes a mod's entire directory (workspace, artifacts).
func (w *Workspace) Remove(id string) error { return os.RemoveAll(w.ModDir(id)) }

// safePath resolves rel inside the mod workspace, rejecting escapes.
func (w *Workspace) safePath(id, rel string) (string, error) {
	rel = filepath.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))[1:]
	if rel == "" {
		return "", fmt.Errorf("empty path")
	}
	return filepath.Join(w.Dir(id), rel), nil
}

// ListFiles returns workspace file paths (relative, sorted), skipping build
// output and VCS/tool directories.
func (w *Workspace) ListFiles(id string) ([]string, error) {
	root := w.Dir(id)
	var out []string
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if info.IsDir() {
			if rel != "." && (skipDirs[info.Name()] || strings.HasPrefix(info.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if info.Size() > 2*1024*1024 {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(out)
	return out, err
}

// ReadFile returns the content of one workspace file.
func (w *Workspace) ReadFile(id, rel string) (string, error) {
	p, err := w.safePath(id, rel)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	if len(b) > 2*1024*1024 {
		return "", fmt.Errorf("file too large")
	}
	return string(b), nil
}

// WriteFile creates or replaces one workspace file.
func (w *Workspace) WriteFile(id, rel, content string) error {
	p, err := w.safePath(id, rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(content), 0o644)
}

// DeleteFile removes one workspace file.
func (w *Workspace) DeleteFile(id, rel string) error {
	p, err := w.safePath(id, rel)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// Tree renders the file list as an indented tree for the system prompt.
func (w *Workspace) Tree(id string) string {
	files, err := w.ListFiles(id)
	if err != nil || len(files) == 0 {
		return "(empty)"
	}
	return strings.Join(files, "\n")
}
