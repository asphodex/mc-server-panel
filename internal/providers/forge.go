package providers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// forge resolves Forge installer jars. Forge ships an installer that must be
// run with `--installServer`; the runner handles that step. Versions are read
// from the Forge promotions feed.
type forge struct {
	client *http.Client
	cache  *cache
}

func (f *forge) ID() string { return "forge" }

func (f *forge) promos(ctx context.Context) (map[string]string, error) {
	if c, ok := f.cache.get("forge:promos"); ok {
		return c.(map[string]string), nil
	}
	var resp struct {
		Promos map[string]string `json:"promos"`
	}
	err := getJSON(ctx, f.client,
		"https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json", &resp)
	if err != nil {
		return nil, err
	}
	f.cache.set("forge:promos", resp.Promos)
	return resp.Promos, nil
}

func (f *forge) Versions(ctx context.Context) ([]string, error) {
	promos, err := f.promos(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for k := range promos {
		// keys look like "1.20.1-latest" / "1.20.1-recommended"
		if i := strings.LastIndex(k, "-"); i > 0 {
			seen[k[:i]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sort.Sort(sort.Reverse(versionSlice(out)))
	return out, nil
}

func (f *forge) Resolve(ctx context.Context, mcVersion, loaderVersion string) (*DownloadResult, error) {
	if loaderVersion == "" {
		promos, err := f.promos(ctx)
		if err != nil {
			return nil, err
		}
		if v, ok := promos[mcVersion+"-recommended"]; ok {
			loaderVersion = v
		} else if v, ok := promos[mcVersion+"-latest"]; ok {
			loaderVersion = v
		} else {
			return nil, fmt.Errorf("no forge build promoted for %s", mcVersion)
		}
	}
	full := mcVersion + "-" + loaderVersion
	dl := fmt.Sprintf(
		"https://maven.minecraftforge.net/net/minecraftforge/forge/%s/forge-%s-installer.jar",
		full, full)
	return &DownloadResult{
		URL:           dl,
		Filename:      fmt.Sprintf("forge-%s-installer.jar", full),
		LoaderVersion: loaderVersion,
		NeedsInstall:  true,
	}, nil
}

// versionSlice sorts dotted version strings numerically.
type versionSlice []string

func (s versionSlice) Len() int      { return len(s) }
func (s versionSlice) Swap(i, j int) { s[i], s[j] = s[j], s[i] }
func (s versionSlice) Less(i, j int) bool {
	ai := strings.Split(s[i], ".")
	aj := strings.Split(s[j], ".")
	for k := 0; k < len(ai) && k < len(aj); k++ {
		ni, nj := atoiSafe(ai[k]), atoiSafe(aj[k])
		if ni != nj {
			return ni < nj
		}
	}
	return len(ai) < len(aj)
}

func atoiSafe(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}
