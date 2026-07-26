package providers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// neoforge resolves NeoForge installer jars from the NeoForged maven. Like
// Forge, NeoForge ships an installer that must be run with `--installServer`.
// NeoForge versions encode the MC version they target:
//   - X.Y.Z (MC 1.20.2 .. 1.21.x era) -> MC 1.X.Y, or 1.X when Y is 0
//     (21.1.77 -> 1.21.1, 21.0.167 -> 1.21)
//   - A.B.C.D (year-based MC 26.1+) -> MC A.B.C, or A.B when C is 0
//     (26.1.2.87 -> 26.1.2, 26.2.0.32 -> 26.2)
//
// Earlier NeoForge builds (1.20.1) used Forge-style coordinates and are not
// covered.
type neoforge struct {
	client *http.Client
	cache  *cache
}

func (n *neoforge) ID() string { return "neoforge" }

func (n *neoforge) all(ctx context.Context) ([]string, error) {
	if c, ok := n.cache.get("neoforge:all"); ok {
		return c.([]string), nil
	}
	var resp struct {
		Versions []string `json:"versions"`
	}
	err := getJSON(ctx, n.client,
		"https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/neoforge", &resp)
	if err != nil {
		return nil, err
	}
	n.cache.set("neoforge:all", resp.Versions)
	return resp.Versions, nil
}

// mcVersionOf maps a NeoForge version to the Minecraft release it targets, or
// "" for versions outside the numbered schemes (april-fools snapshots, alphas
// built against MC snapshots).
func mcVersionOf(neo string) string {
	if strings.Contains(neo, "+") || strings.Contains(neo, "-alpha") {
		return "" // targets an MC snapshot, not a release
	}
	base, _, _ := strings.Cut(neo, "-")
	parts := strings.Split(base, ".")
	for _, p := range parts {
		if p == "" {
			return ""
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return "" // e.g. "0.25w14craftmine.3"
			}
		}
	}
	switch len(parts) {
	case 3:
		if atoiSafe(parts[0]) < 20 {
			return ""
		}
		if parts[1] == "0" {
			return "1." + parts[0]
		}
		return "1." + parts[0] + "." + parts[1]
	case 4:
		if parts[2] == "0" {
			return parts[0] + "." + parts[1]
		}
		return parts[0] + "." + parts[1] + "." + parts[2]
	}
	return ""
}

func (n *neoforge) Versions(ctx context.Context) ([]string, error) {
	all, err := n.all(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []string{}
	for _, v := range all {
		mc := mcVersionOf(v)
		if mc != "" && !seen[mc] {
			seen[mc] = true
			out = append(out, mc)
		}
	}
	sort.Sort(sort.Reverse(versionSlice(out)))
	return out, nil
}

func (n *neoforge) Resolve(ctx context.Context, mcVersion, loaderVersion string) (*DownloadResult, error) {
	if loaderVersion == "" {
		all, err := n.all(ctx)
		if err != nil {
			return nil, err
		}
		// The maven list is oldest-first; keep the newest stable build for the
		// requested MC version, falling back to the newest beta.
		var stable, beta string
		for _, v := range all {
			if mcVersionOf(v) != mcVersion {
				continue
			}
			if strings.Contains(v, "-") {
				beta = v
			} else {
				stable = v
			}
		}
		loaderVersion = stable
		if loaderVersion == "" {
			loaderVersion = beta
		}
		if loaderVersion == "" {
			return nil, fmt.Errorf("no neoforge build for %s", mcVersion)
		}
	}
	dl := fmt.Sprintf(
		"https://maven.neoforged.net/releases/net/neoforged/neoforge/%s/neoforge-%s-installer.jar",
		loaderVersion, loaderVersion)
	return &DownloadResult{
		URL:           dl,
		Filename:      fmt.Sprintf("neoforge-%s-installer.jar", loaderVersion),
		LoaderVersion: loaderVersion,
		NeedsInstall:  true,
	}, nil
}
