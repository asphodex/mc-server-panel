package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// DownloadResult describes a resolved core artifact.
type DownloadResult struct {
	URL           string // direct download URL of the server jar/installer
	Filename      string
	LoaderVersion string // build/loader version selected
	NeedsInstall  bool   // true for Forge-style installers
}

// Provider resolves Minecraft versions and core download URLs from an upstream
// distribution source.
type Provider interface {
	// ID is the loader key (vanilla, paper, fabric, forge, neoforge, purpur).
	ID() string
	// Versions returns the list of available Minecraft game versions, newest first.
	Versions(ctx context.Context) ([]string, error)
	// Resolve produces a download URL for the given game version. loaderVersion
	// is optional; empty means "latest/recommended".
	Resolve(ctx context.Context, mcVersion, loaderVersion string) (*DownloadResult, error)
}

// Registry holds all providers and a shared cache.
type Registry struct {
	providers map[string]Provider
	client    *http.Client
	cache     *cache
}

func NewRegistry() *Registry {
	client := &http.Client{Timeout: 30 * time.Second}
	c := newCache()
	r := &Registry{
		providers: map[string]Provider{},
		client:    client,
		cache:     c,
	}
	r.register(&vanilla{client: client, cache: c})
	r.register(&paper{client: client, cache: c, project: "paper"})
	r.register(&purpur{client: client, cache: c})
	r.register(&fabric{client: client, cache: c})
	r.register(&forge{client: client, cache: c})
	r.register(&neoforge{client: client, cache: c})
	return r
}

func (r *Registry) register(p Provider) { r.providers[p.ID()] = p }

// Loaders returns the available loader keys.
func (r *Registry) Loaders() []string {
	return []string{"vanilla", "paper", "purpur", "fabric", "forge", "neoforge"}
}

func (r *Registry) Get(id string) (Provider, bool) {
	p, ok := r.providers[id]
	return p, ok
}

// --- shared helpers ---

func getJSON(ctx context.Context, client *http.Client, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "mc-server-panel/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("GET %s: status %d: %s", url, resp.StatusCode, string(body))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// cache is a tiny TTL cache so repeated UI calls don't hammer upstreams while
// still picking up newly published versions automatically.
type cache struct {
	mu  sync.Mutex
	m   map[string]cacheItem
	ttl time.Duration
}

type cacheItem struct {
	val any
	exp time.Time
}

func newCache() *cache { return &cache{m: map[string]cacheItem{}, ttl: 15 * time.Minute} }

func (c *cache) get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.m[key]
	if !ok || time.Now().After(it.exp) {
		return nil, false
	}
	return it.val, true
}

func (c *cache) set(key string, val any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[key] = cacheItem{val: val, exp: time.Now().Add(c.ttl)}
}
