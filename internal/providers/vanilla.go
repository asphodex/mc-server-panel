package providers

import (
	"context"
	"fmt"
	"net/http"
)

// vanilla resolves official Mojang server jars via the version manifest.
type vanilla struct {
	client *http.Client
	cache  *cache
}

func (v *vanilla) ID() string { return "vanilla" }

type mojangManifest struct {
	Versions []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"versions"`
}

func (v *vanilla) manifest(ctx context.Context) (*mojangManifest, error) {
	if c, ok := v.cache.get("vanilla:manifest"); ok {
		return c.(*mojangManifest), nil
	}
	var m mojangManifest
	err := getJSON(ctx, v.client,
		"https://launchermeta.mojang.com/mc/game/version_manifest_v2.json", &m)
	if err != nil {
		return nil, err
	}
	v.cache.set("vanilla:manifest", &m)
	return &m, nil
}

func (v *vanilla) Versions(ctx context.Context) ([]string, error) {
	m, err := v.manifest(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(m.Versions))
	for _, ver := range m.Versions {
		if ver.Type == "release" {
			out = append(out, ver.ID)
		}
	}
	return out, nil
}

func (v *vanilla) Resolve(ctx context.Context, mcVersion, _ string) (*DownloadResult, error) {
	m, err := v.manifest(ctx)
	if err != nil {
		return nil, err
	}
	var verURL string
	for _, ver := range m.Versions {
		if ver.ID == mcVersion {
			verURL = ver.URL
			break
		}
	}
	if verURL == "" {
		return nil, fmt.Errorf("vanilla version %q not found", mcVersion)
	}
	var detail struct {
		Downloads struct {
			Server struct {
				URL string `json:"url"`
			} `json:"server"`
		} `json:"downloads"`
	}
	if err := getJSON(ctx, v.client, verURL, &detail); err != nil {
		return nil, err
	}
	if detail.Downloads.Server.URL == "" {
		return nil, fmt.Errorf("vanilla version %q has no server jar", mcVersion)
	}
	return &DownloadResult{
		URL:           detail.Downloads.Server.URL,
		Filename:      fmt.Sprintf("vanilla-%s.jar", mcVersion),
		LoaderVersion: mcVersion,
	}, nil
}
