// Package modpack reads Modrinth modpack archives (.mrpack): a zip holding a
// modrinth.index.json file list plus optional override trees. It only parses
// and unpacks — downloading the listed files is the caller's job.
package modpack

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// IndexName is the descriptor every .mrpack must contain at its root.
const IndexName = "modrinth.index.json"

// Index is the decoded modrinth.index.json.
type Index struct {
	FormatVersion int               `json:"formatVersion"`
	Game          string            `json:"game"`
	VersionID     string            `json:"versionId"`
	Name          string            `json:"name"`
	Summary       string            `json:"summary"`
	Files         []File            `json:"files"`
	Dependencies  map[string]string `json:"dependencies"`
}

// File is one downloadable entry of a pack, placed at Path inside the instance.
type File struct {
	Path      string            `json:"path"`
	Hashes    map[string]string `json:"hashes"`
	Env       *Env              `json:"env"`
	Downloads []string          `json:"downloads"`
	FileSize  int64             `json:"fileSize"`
}

// Env marks which side a file is needed on: required, optional or unsupported.
type Env struct {
	Client string `json:"client"`
	Server string `json:"server"`
}

// WantedOnServer reports whether the file belongs on a dedicated server. A
// missing env block means the pack did not classify the file, so we keep it.
func (f File) WantedOnServer() bool {
	return f.Env == nil || f.Env.Server != "unsupported"
}

// Environment summarizes the file's sides the way add-ons record it, so the
// client-pack export can tell which jars a player also needs locally.
func (f File) Environment() string {
	if f.Env == nil || f.Env.Client != "unsupported" {
		return "client+server"
	}
	return "server"
}

// loaderKeys maps a dependency key used by modrinth.index.json to the loader
// name the panel uses everywhere else.
var loaderKeys = map[string]string{
	"fabric-loader": "fabric",
	"neoforge":      "neoforge",
	"forge":         "forge",
	"quilt-loader":  "quilt",
}

// Loader returns the pack's loader and its exact version. Both are empty for a
// vanilla pack (one that only depends on Minecraft itself).
func (ix *Index) Loader() (name, version string) {
	// Ordered lookup: NeoForge packs also list "forge" on occasion, and the
	// more specific loader has to win.
	for _, key := range []string{"fabric-loader", "neoforge", "forge", "quilt-loader"} {
		if v, ok := ix.Dependencies[key]; ok && v != "" {
			return loaderKeys[key], v
		}
	}
	return "", ""
}

// MCVersion is the Minecraft version the pack targets.
func (ix *Index) MCVersion() string { return ix.Dependencies["minecraft"] }

// ReadIndex opens a .mrpack and decodes its index.
func ReadIndex(mrpackPath string) (*Index, error) {
	zr, err := zip.OpenReader(mrpackPath)
	if err != nil {
		return nil, fmt.Errorf("open modpack: %w", err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != IndexName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		var ix Index
		if err := json.NewDecoder(rc).Decode(&ix); err != nil {
			return nil, fmt.Errorf("decode %s: %w", IndexName, err)
		}
		return &ix, nil
	}
	return nil, fmt.Errorf("%s is missing — this is not a Modrinth modpack", IndexName)
}

// CleanPath validates a pack-supplied relative path and returns it in slash
// form. Absolute paths and traversal escapes are rejected so a hand-crafted
// archive cannot write outside the server directory.
func CleanPath(p string) (string, error) {
	p = strings.ReplaceAll(p, `\`, "/")
	if p == "" || strings.HasPrefix(p, "/") || path.IsAbs(p) {
		return "", fmt.Errorf("illegal path %q in modpack", p)
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("illegal path %q in modpack", p)
	}
	return clean, nil
}

// allowedHosts are the CDNs a modpack may pull files from. Modrinth enforces
// the same list when a pack is published; re-checking here keeps a
// hand-crafted .mrpack from making the panel fetch arbitrary URLs.
var allowedHosts = []string{
	"cdn.modrinth.com",
	"github.com",
	"raw.githubusercontent.com",
	"gitlab.com",
}

// PickDownload returns the first download URL served over https by an allowed
// host.
func (f File) PickDownload() (string, error) {
	for _, raw := range f.Downloads {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" {
			continue
		}
		for _, h := range allowedHosts {
			if u.Host == h || strings.HasSuffix(u.Host, "."+h) {
				return raw, nil
			}
		}
	}
	return "", fmt.Errorf("no allowed download URL for %s", f.Path)
}

// overrideDirs are the trees a .mrpack may ship alongside the index. They are
// applied in order, so server-specific files win over the shared ones;
// client-overrides/ is deliberately skipped.
var overrideDirs = []string{"overrides/", "server-overrides/"}

// panelOwned files are written and kept in sync by the panel itself, so a
// pack's overrides must not clobber them.
var panelOwned = map[string]bool{
	"server.properties":   true,
	"eula.txt":            true,
	"ops.json":            true,
	"whitelist.json":      true,
	"banned-players.json": true,
	"banned-ips.json":     true,
}

// Written is one file laid down on disk, relative to the server directory.
type Written struct {
	Path string // slash-separated, relative to the server directory
	Size int64
}

// ExtractOverrides unpacks the pack's override trees into destDir and reports
// what it wrote. A later tree overwriting an earlier one is reported once.
func ExtractOverrides(mrpackPath, destDir string) ([]Written, error) {
	zr, err := zip.OpenReader(mrpackPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	seen := map[string]int{} // path -> index into out
	var out []Written
	for _, prefix := range overrideDirs {
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || !strings.HasPrefix(f.Name, prefix) {
				continue
			}
			rel, err := CleanPath(strings.TrimPrefix(f.Name, prefix))
			if err != nil || panelOwned[rel] {
				continue
			}
			size, err := extractOne(f, filepath.Join(destDir, filepath.FromSlash(rel)))
			if err != nil {
				return nil, fmt.Errorf("unpack %s: %w", rel, err)
			}
			if i, ok := seen[rel]; ok {
				out[i].Size = size
				continue
			}
			seen[rel] = len(out)
			out = append(out, Written{Path: rel, Size: size})
		}
	}
	return out, nil
}

func extractOne(f *zip.File, target string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return 0, err
	}
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	out, err := os.Create(target)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	return io.Copy(out, rc)
}
