package providers

import (
	"context"
	"fmt"
	"net/http"
)

// paper resolves PaperMC (and forks via the same v2 API shape) server jars.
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
		Versions []string `json:"versions"`
	}
	url := fmt.Sprintf("https://api.papermc.io/v2/projects/%s", p.project)
	if err := getJSON(ctx, p.client, url, &resp); err != nil {
		return nil, err
	}
	// API returns oldest-first; reverse for newest-first.
	out := make([]string, len(resp.Versions))
	for i, v := range resp.Versions {
		out[len(resp.Versions)-1-i] = v
	}
	p.cache.set(key, out)
	return out, nil
}

func (p *paper) Resolve(ctx context.Context, mcVersion, loaderVersion string) (*DownloadResult, error) {
	var builds struct {
		Builds []struct {
			Build     int    `json:"build"`
			Channel   string `json:"channel"`
			Downloads struct {
				Application struct {
					Name string `json:"name"`
				} `json:"application"`
			} `json:"downloads"`
		} `json:"builds"`
	}
	url := fmt.Sprintf("https://api.papermc.io/v2/projects/%s/versions/%s/builds", p.project, mcVersion)
	if err := getJSON(ctx, p.client, url, &builds); err != nil {
		return nil, err
	}
	if len(builds.Builds) == 0 {
		return nil, fmt.Errorf("no %s builds for %s", p.project, mcVersion)
	}
	// Pick latest build (prefer default/stable channel).
	chosen := builds.Builds[len(builds.Builds)-1]
	for i := len(builds.Builds) - 1; i >= 0; i-- {
		if builds.Builds[i].Channel == "default" {
			chosen = builds.Builds[i]
			break
		}
	}
	jar := chosen.Downloads.Application.Name
	dl := fmt.Sprintf("https://api.papermc.io/v2/projects/%s/versions/%s/builds/%d/downloads/%s",
		p.project, mcVersion, chosen.Build, jar)
	return &DownloadResult{
		URL:           dl,
		Filename:      jar,
		LoaderVersion: fmt.Sprintf("%d", chosen.Build),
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
