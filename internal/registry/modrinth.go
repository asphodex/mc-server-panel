package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

const modrinthBase = "https://api.modrinth.com/v2"

func (r *Registry) searchModrinth(ctx context.Context, query string, f Filter) ([]ModResult, error) {
	// Build facets: project_type, version, and an OR-group of loader categories.
	groups := [][]string{
		{"project_type:" + f.ProjType},
		{"versions:" + f.MCVersion},
	}
	if len(f.Cats) > 0 {
		var cat []string
		for _, c := range f.Cats {
			cat = append(cat, "categories:"+c)
		}
		groups = append(groups, cat)
	}
	facets, _ := json.Marshal(groups)

	u := fmt.Sprintf("%s/search?limit=30&index=relevance&query=%s&facets=%s",
		modrinthBase, url.QueryEscape(query), url.QueryEscape(string(facets)))

	var resp struct {
		Hits []struct {
			ProjectID   string `json:"project_id"`
			Slug        string `json:"slug"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Author      string `json:"author"`
			Downloads   int64  `json:"downloads"`
			IconURL     string `json:"icon_url"`
		} `json:"hits"`
	}
	if err := r.getJSON(ctx, u, nil, &resp); err != nil {
		return nil, err
	}
	out := make([]ModResult, 0, len(resp.Hits))
	for _, h := range resp.Hits {
		out = append(out, ModResult{
			Source: "modrinth", ProjectID: h.ProjectID, Slug: h.Slug, Name: h.Title,
			Description: h.Description, Author: h.Author, Downloads: h.Downloads,
			IconURL: h.IconURL, Kind: f.Kind,
		})
	}
	return out, nil
}

type modrinthFile struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Primary  bool   `json:"primary"`
}

func (r *Registry) resolveModrinth(ctx context.Context, projectID, fileID string, f Filter) (*ResolvedFile, error) {
	loaders, _ := json.Marshal(f.Cats)
	versions, _ := json.Marshal([]string{f.MCVersion})
	u := fmt.Sprintf("%s/project/%s/version?loaders=%s&game_versions=%s",
		modrinthBase, url.PathEscape(projectID), url.QueryEscape(string(loaders)), url.QueryEscape(string(versions)))

	var vers []struct {
		ID    string         `json:"id"`
		Files []modrinthFile `json:"files"`
	}
	if err := r.getJSON(ctx, u, nil, &vers); err != nil {
		return nil, err
	}
	if len(vers) == 0 {
		return nil, fmt.Errorf("no compatible file for %s on %s/%s", projectID, f.Loader, f.MCVersion)
	}
	// Versions come newest-first; honor an explicit file id if provided.
	for _, v := range vers {
		if fileID != "" && v.ID != fileID {
			continue
		}
		if chosen := pickModrinthFile(v.Files); chosen != nil {
			return &ResolvedFile{URL: chosen.URL, Filename: chosen.Filename}, nil
		}
	}
	if file := pickModrinthFile(vers[0].Files); file != nil {
		return &ResolvedFile{URL: file.URL, Filename: file.Filename}, nil
	}
	return nil, fmt.Errorf("no downloadable file found")
}

func pickModrinthFile(files []modrinthFile) *modrinthFile {
	if len(files) == 0 {
		return nil
	}
	for i := range files {
		if files[i].Primary && strings.HasSuffix(files[i].Filename, ".jar") {
			return &files[i]
		}
	}
	for i := range files {
		if strings.HasSuffix(files[i].Filename, ".jar") || strings.HasSuffix(files[i].Filename, ".zip") {
			return &files[i]
		}
	}
	return &files[0]
}
