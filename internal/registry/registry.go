// Package registry searches external mod/plugin distribution platforms
// (Modrinth and CurseForge) for content compatible with a given Minecraft
// version and loader, and resolves direct download URLs for one-click install.
package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ModResult is a normalized search hit across sources.
type ModResult struct {
	Source      string `json:"source"`
	ProjectID   string `json:"projectId"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Author      string `json:"author"`
	Downloads   int64  `json:"downloads"`
	IconURL     string `json:"iconUrl"`
	Kind        string `json:"kind"` // mod | plugin | datapack
}

// ResolvedFile is a concrete downloadable artifact.
type ResolvedFile struct {
	URL      string
	Filename string
}

// Filter expresses the compatibility constraints derived from a server.
type Filter struct {
	Loader    string   // server loader: fabric, forge, paper, purpur, vanilla
	MCVersion string   // game version, e.g. 1.21.1
	Kind      string   // mod | plugin | datapack (what we store the result as)
	ProjType  string   // Modrinth project_type
	Cats      []string // Modrinth loader categories (OR-ed)
	CFClassID int      // CurseForge classId
	CFLoader  int      // CurseForge modLoaderType (0 = any)
}

// FilterFor builds a Filter for a server's loader + version.
func FilterFor(loader, mcVersion string) Filter {
	f := Filter{Loader: loader, MCVersion: mcVersion}
	switch loader {
	case "fabric":
		f.Kind, f.ProjType, f.Cats, f.CFClassID, f.CFLoader = "mod", "mod", []string{"fabric"}, 6, 4
	case "forge":
		f.Kind, f.ProjType, f.Cats, f.CFClassID, f.CFLoader = "mod", "mod", []string{"forge"}, 6, 1
	case "paper":
		f.Kind, f.ProjType, f.Cats, f.CFClassID = "plugin", "plugin", []string{"paper", "spigot", "bukkit", "folia"}, 5
	case "purpur":
		f.Kind, f.ProjType, f.Cats, f.CFClassID = "plugin", "plugin", []string{"purpur", "paper", "spigot", "bukkit"}, 5
	default: // vanilla and anything else -> datapacks only
		f.Kind, f.ProjType, f.Cats, f.CFClassID = "datapack", "datapack", []string{"datapack"}, 6945
	}
	return f
}

// Registry dispatches to the available sources.
type Registry struct {
	client *http.Client
	cfKey  string
}

func New(curseforgeKey string) *Registry {
	return &Registry{client: &http.Client{Timeout: 25 * time.Second}, cfKey: curseforgeKey}
}

// Sources lists the enabled source keys (CurseForge requires an API key).
func (r *Registry) Sources() []string {
	if r.cfKey != "" {
		return []string{"modrinth", "curseforge"}
	}
	return []string{"modrinth"}
}

// Search returns hits from the named source.
func (r *Registry) Search(ctx context.Context, source, query string, f Filter) ([]ModResult, error) {
	switch source {
	case "", "modrinth":
		return r.searchModrinth(ctx, query, f)
	case "curseforge":
		if r.cfKey == "" {
			return nil, fmt.Errorf("CurseForge is not configured (set CURSEFORGE_API_KEY)")
		}
		return r.searchCurseforge(ctx, query, f)
	default:
		return nil, fmt.Errorf("unknown source %q", source)
	}
}

// Resolve produces a direct download for a project (optionally a specific file).
func (r *Registry) Resolve(ctx context.Context, source, projectID, fileID string, f Filter) (*ResolvedFile, error) {
	switch source {
	case "", "modrinth":
		return r.resolveModrinth(ctx, projectID, fileID, f)
	case "curseforge":
		if r.cfKey == "" {
			return nil, fmt.Errorf("CurseForge is not configured")
		}
		return r.resolveCurseforge(ctx, projectID, fileID, f)
	default:
		return nil, fmt.Errorf("unknown source %q", source)
	}
}

func (r *Registry) getJSON(ctx context.Context, url string, headers map[string]string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "mc-server-panel/1.0 (self-hosted)")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s -> %d: %s", url, resp.StatusCode, string(body))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
