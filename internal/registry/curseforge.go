package registry

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

const curseforgeBase = "https://api.curseforge.com/v1"
const minecraftGameID = 432

func (r *Registry) cfHeaders() map[string]string {
	return map[string]string{"x-api-key": r.cfKey, "Accept": "application/json"}
}

func (r *Registry) searchCurseforge(ctx context.Context, query string, f Filter, offset int) (*SearchPage, error) {
	q := url.Values{}
	q.Set("gameId", strconv.Itoa(minecraftGameID))
	q.Set("classId", strconv.Itoa(f.CFClassID))
	q.Set("searchFilter", query)
	q.Set("gameVersion", f.MCVersion)
	q.Set("sortField", "2") // popularity
	q.Set("sortOrder", "desc")
	q.Set("pageSize", strconv.Itoa(PageSize))
	q.Set("index", strconv.Itoa(offset))
	if f.CFLoader > 0 {
		q.Set("modLoaderType", strconv.Itoa(f.CFLoader))
	}

	var resp struct {
		Pagination struct {
			TotalCount int `json:"totalCount"`
		} `json:"pagination"`
		Data []struct {
			ID            int    `json:"id"`
			Name          string `json:"name"`
			Slug          string `json:"slug"`
			Summary       string `json:"summary"`
			DownloadCount int64  `json:"downloadCount"`
			Authors       []struct {
				Name string `json:"name"`
			} `json:"authors"`
			Logo struct {
				ThumbnailURL string `json:"thumbnailUrl"`
			} `json:"logo"`
		} `json:"data"`
	}
	if err := r.getJSON(ctx, curseforgeBase+"/mods/search?"+q.Encode(), r.cfHeaders(), &resp); err != nil {
		return nil, err
	}
	out := make([]ModResult, 0, len(resp.Data))
	for _, m := range resp.Data {
		author := ""
		if len(m.Authors) > 0 {
			author = m.Authors[0].Name
		}
		out = append(out, ModResult{
			Source: "curseforge", ProjectID: strconv.Itoa(m.ID), Slug: m.Slug, Name: m.Name,
			Description: m.Summary, Author: author, Downloads: m.DownloadCount,
			IconURL: m.Logo.ThumbnailURL, Kind: f.Kind, Environment: "server",
		})
	}
	// CurseForge caps search pagination at index+pageSize <= 10000.
	total := resp.Pagination.TotalCount
	if total > 10000 {
		total = 10000
	}
	return &SearchPage{Results: out, Total: total, Offset: offset}, nil
}

func (r *Registry) resolveCurseforge(ctx context.Context, projectID, fileID string, f Filter) (*ResolvedFile, error) {
	q := url.Values{}
	q.Set("gameVersion", f.MCVersion)
	if f.CFLoader > 0 {
		q.Set("modLoaderType", strconv.Itoa(f.CFLoader))
	}
	q.Set("pageSize", "20")

	var resp struct {
		Data []struct {
			ID          int    `json:"id"`
			FileName    string `json:"fileName"`
			DownloadURL string `json:"downloadUrl"`
		} `json:"data"`
	}
	u := fmt.Sprintf("%s/mods/%s/files?%s", curseforgeBase, url.PathEscape(projectID), q.Encode())
	if err := r.getJSON(ctx, u, r.cfHeaders(), &resp); err != nil {
		return nil, err
	}
	if len(resp.Data) == 0 {
		return nil, fmt.Errorf("no CurseForge file for %s on %s/%s", projectID, f.Loader, f.MCVersion)
	}
	for _, file := range resp.Data {
		if fileID != "" && strconv.Itoa(file.ID) != fileID {
			continue
		}
		return cfFile(file.ID, file.FileName, file.DownloadURL)
	}
	d := resp.Data[0]
	return cfFile(d.ID, d.FileName, d.DownloadURL)
}

// cfFile builds a ResolvedFile, reconstructing the CDN URL when CurseForge omits
// downloadUrl (some projects disable third-party API distribution but the file
// is still reachable on the edge CDN).
func cfFile(id int, name, downloadURL string) (*ResolvedFile, error) {
	if downloadURL != "" {
		return &ResolvedFile{URL: downloadURL, Filename: name}, nil
	}
	s := strconv.Itoa(id)
	if len(s) < 4 {
		return nil, fmt.Errorf("file %d has no download url", id)
	}
	a := s[:4]
	b := strconv.Itoa(mustAtoi(s[4:]))
	return &ResolvedFile{
		URL:      fmt.Sprintf("https://edge.forgecdn.net/files/%s/%s/%s", a, b, url.PathEscape(name)),
		Filename: name,
	}, nil
}

func mustAtoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
