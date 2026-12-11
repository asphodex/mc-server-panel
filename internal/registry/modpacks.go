package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// PackVersion is one published version of a Modrinth modpack, resolved down to
// the .mrpack archive it ships.
type PackVersion struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	VersionNumber string   `json:"versionNumber"`
	DatePublished string   `json:"datePublished"`
	Downloads     int64    `json:"downloads"`
	GameVersions  []string `json:"gameVersions"`
	Loaders       []string `json:"loaders"`
	Filename      string   `json:"filename"`
	URL           string   `json:"url"`
	Sha1          string   `json:"sha1"`
	SizeBytes     int64    `json:"sizeBytes"`
}

// modrinthVersion mirrors the fields of /version we care about.
type modrinthVersion struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	VersionNumber string         `json:"version_number"`
	DatePublished string         `json:"date_published"`
	Downloads     int64          `json:"downloads"`
	GameVersions  []string       `json:"game_versions"`
	Loaders       []string       `json:"loaders"`
	Files         []modrinthFile `json:"files"`
}

// PackVersions lists a modpack's versions newest-first, optionally narrowed to
// one game version and loader. Versions that ship no .mrpack are skipped.
func (r *Registry) PackVersions(ctx context.Context, projectID, mcVersion, loader string) ([]PackVersion, error) {
	u := modrinthBase + "/project/" + url.PathEscape(projectID) + "/version"
	var params []string
	if loader != "" {
		l, _ := json.Marshal([]string{loader})
		params = append(params, "loaders="+url.QueryEscape(string(l)))
	}
	if mcVersion != "" {
		v, _ := json.Marshal([]string{mcVersion})
		params = append(params, "game_versions="+url.QueryEscape(string(v)))
	}
	if len(params) > 0 {
		u += "?" + strings.Join(params, "&")
	}

	var vers []modrinthVersion
	if err := r.getJSON(ctx, u, nil, &vers); err != nil {
		return nil, err
	}
	out := make([]PackVersion, 0, len(vers))
	for _, v := range vers {
		if pv := packVersion(v); pv != nil {
			out = append(out, *pv)
		}
	}
	return out, nil
}

// PackVersionByID resolves a single modpack version by its Modrinth id.
func (r *Registry) PackVersionByID(ctx context.Context, versionID string) (*PackVersion, error) {
	var v modrinthVersion
	if err := r.getJSON(ctx, modrinthBase+"/version/"+url.PathEscape(versionID), nil, &v); err != nil {
		return nil, err
	}
	pv := packVersion(v)
	if pv == nil {
		return nil, fmt.Errorf("version %s ships no .mrpack archive", versionID)
	}
	return pv, nil
}

func packVersion(v modrinthVersion) *PackVersion {
	file := pickMrpack(v.Files)
	if file == nil {
		return nil
	}
	return &PackVersion{
		ID: v.ID, Name: v.Name, VersionNumber: v.VersionNumber,
		DatePublished: v.DatePublished, Downloads: v.Downloads,
		GameVersions: v.GameVersions, Loaders: v.Loaders,
		Filename: file.Filename, URL: file.URL, Sha1: file.Hashes.Sha1, SizeBytes: file.Size,
	}
}

func pickMrpack(files []modrinthFile) *modrinthFile {
	for i := range files {
		if files[i].Primary && strings.HasSuffix(files[i].Filename, ".mrpack") {
			return &files[i]
		}
	}
	for i := range files {
		if strings.HasSuffix(files[i].Filename, ".mrpack") {
			return &files[i]
		}
	}
	return nil
}
