package providers

import (
	"context"
	"fmt"
	"net/http"
)

// fabric resolves Fabric server launcher jars via the Fabric meta API. The
// launcher jar bootstraps the server without a separate install step.
type fabric struct {
	client *http.Client
	cache  *cache
}

func (f *fabric) ID() string { return "fabric" }

type fabricEntry struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

func (f *fabric) list(ctx context.Context, kind string) ([]fabricEntry, error) {
	key := "fabric:" + kind
	if c, ok := f.cache.get(key); ok {
		return c.([]fabricEntry), nil
	}
	var out []fabricEntry
	if err := getJSON(ctx, f.client, "https://meta.fabricmc.net/v2/versions/"+kind, &out); err != nil {
		return nil, err
	}
	f.cache.set(key, out)
	return out, nil
}

func (f *fabric) Versions(ctx context.Context) ([]string, error) {
	games, err := f.list(ctx, "game")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(games))
	for _, g := range games {
		if g.Stable {
			out = append(out, g.Version)
		}
	}
	return out, nil
}

func (f *fabric) Resolve(ctx context.Context, mcVersion, loaderVersion string) (*DownloadResult, error) {
	if loaderVersion == "" {
		loaders, err := f.list(ctx, "loader")
		if err != nil {
			return nil, err
		}
		for _, l := range loaders {
			if l.Stable {
				loaderVersion = l.Version
				break
			}
		}
		if loaderVersion == "" && len(loaders) > 0 {
			loaderVersion = loaders[0].Version
		}
	}
	installers, err := f.list(ctx, "installer")
	if err != nil {
		return nil, err
	}
	installer := ""
	for _, i := range installers {
		if i.Stable {
			installer = i.Version
			break
		}
	}
	if installer == "" && len(installers) > 0 {
		installer = installers[0].Version
	}
	if installer == "" {
		return nil, fmt.Errorf("no fabric installer available")
	}
	dl := fmt.Sprintf("https://meta.fabricmc.net/v2/versions/loader/%s/%s/%s/server/jar",
		mcVersion, loaderVersion, installer)
	return &DownloadResult{
		URL:           dl,
		Filename:      fmt.Sprintf("fabric-%s-%s.jar", mcVersion, loaderVersion),
		LoaderVersion: loaderVersion,
	}, nil
}
