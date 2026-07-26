package providers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
)

// paper resolves PaperMC server jars via the Fill v3 API (the old
// api.papermc.io v2 API is deprecated and rejects requests).
type paper struct {
	client  *http.Client
	cache   *cache
	project string // "paper"
}

func (p *paper) ID() string { return p.project }

func (p *paper) Versions(ctx context.Context) ([]string, error) {
	key := "paper:" + p.project + ":versions"
	if c, ok := p.cache.get(key); ok {
		return c.([]string), nil
	}
	var resp struct {
		// Versions are grouped by family ("1.21" -> ["1.21.8", ...]); each
		// group's list is newest-first.
		Versions map[string][]string `json:"versions"`
	}
	url := fmt.Sprintf("https://fill.papermc.io/v3/projects/%s", p.project)
	if err := getJSON(ctx, p.client, url, &resp); err != nil {
		return nil, err
	}
	groups := make([]string, 0, len(resp.Versions))
	for g := range resp.Versions {
		groups = append(groups, g)
	}
	sort.Sort(sort.Reverse(versionSlice(groups)))
	var out []string
	for _, g := range groups {
		out = append(out, resp.Versions[g]...)
	}
	p.cache.set(key, out)
	return out, nil
}

func (p *paper) Resolve(ctx context.Context, mcVersion, loaderVersion string) (*DownloadResult, error) {
	var builds []struct {
		ID        int    `json:"id"`
		Channel   string `json:"channel"`
		Downloads map[string]struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"downloads"`
	}
	url := fmt.Sprintf("https://fill.papermc.io/v3/projects/%s/versions/%s/builds", p.project, mcVersion)
	if err := getJSON(ctx, p.client, url, &builds); err != nil {
		return nil, err
	}
	if len(builds) == 0 {
		return nil, fmt.Errorf("no %s builds for %s", p.project, mcVersion)
	}
	// Builds are newest-first; pick the newest stable one if available.
	chosen := builds[0]
	for _, b := range builds {
		if b.Channel == "STABLE" {
			chosen = b
			break
		}
	}
	dl, ok := chosen.Downloads["server:default"]
	if !ok {
		for _, d := range chosen.Downloads {
			dl = d
			break
		}
	}
	if dl.URL == "" {
		return nil, fmt.Errorf("%s build %d for %s has no server download", p.project, chosen.ID, mcVersion)
	}
	return &DownloadResult{
		URL:           dl.URL,
		Filename:      dl.Name,
		LoaderVersion: fmt.Sprintf("%d", chosen.ID),
	}, nil
}

// purpur uses the Purpur API which mirrors Paper's shape but on a different host.
type purpur struct {
	client *http.Client
	cache  *cache
}

func (p *purpur) ID() string { return "purpur" }

func (p *purpur) Versions(ctx context.Context) ([]string, error) {
	if c, ok := p.cache.get("purpur:versions"); ok {
		return c.([]string), nil
	}
	var resp struct {
		Versions []string `json:"versions"`
	}
	if err := getJSON(ctx, p.client, "https://api.purpurmc.org/v2/purpur", &resp); err != nil {
		return nil, err
	}
	out := make([]string, len(resp.Versions))
	for i, v := range resp.Versions {
		out[len(resp.Versions)-1-i] = v
	}
	p.cache.set("purpur:versions", out)
	return out, nil
}

func (p *purpur) Resolve(ctx context.Context, mcVersion, _ string) (*DownloadResult, error) {
	var resp struct {
		Builds struct {
			Latest string `json:"latest"`
		} `json:"builds"`
	}
	url := fmt.Sprintf("https://api.purpurmc.org/v2/purpur/%s", mcVersion)
	if err := getJSON(ctx, p.client, url, &resp); err != nil {
		return nil, err
	}
	if resp.Builds.Latest == "" {
		return nil, fmt.Errorf("no purpur build for %s", mcVersion)
	}
	dl := fmt.Sprintf("https://api.purpurmc.org/v2/purpur/%s/%s/download", mcVersion, resp.Builds.Latest)
	return &DownloadResult{
		URL:           dl,
		Filename:      fmt.Sprintf("purpur-%s-%s.jar", mcVersion, resp.Builds.Latest),
		LoaderVersion: resp.Builds.Latest,
	}, nil
}
