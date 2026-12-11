// Package websearch gives the Mod Studio agent read-only access to the public
// web: a search backend and a page reader that returns plain text.
//
// Everything here is reachable by a model, so the fetcher is deliberately
// paranoid: public HTTP(S) only, private and loopback addresses refused on
// every redirect hop, hard size and time limits.
package websearch

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Config selects the search backend. Provider "" or "duckduckgo" needs no key.
type Config struct {
	Provider string `json:"provider"` // duckduckgo | brave | searxng | off
	APIKey   string `json:"apiKey"`
	BaseURL  string `json:"baseUrl"` // SearXNG instance
}

// Enabled reports whether searching is allowed.
func (c Config) Enabled() bool { return c.Provider != "off" }

// Result is one search hit.
type Result struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

var client = &http.Client{
	Timeout: 30 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		return checkPublic(req.URL)
	},
}

const userAgent = "mc-server-panel/1.0 (Mod Studio agent)"

// Search queries the configured backend.
func Search(ctx context.Context, cfg Config, query string, limit int) ([]Result, error) {
	if !cfg.Enabled() {
		return nil, fmt.Errorf("web search is disabled in the panel settings")
	}
	if limit <= 0 || limit > 10 {
		limit = 6
	}
	switch cfg.Provider {
	case "brave":
		return searchBrave(ctx, cfg, query, limit)
	case "searxng":
		return searchSearxng(ctx, cfg, query, limit)
	default:
		return searchDuckDuckGo(ctx, query, limit)
	}
}

func searchBrave(ctx context.Context, cfg Config, query string, limit int) ([]Result, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("the Brave search provider needs an API key")
	}
	u := "https://api.search.brave.com/res/v1/web/search?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", cfg.APIKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("brave search: status %d", resp.StatusCode)
	}
	var out struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	var res []Result
	for _, r := range out.Web.Results {
		res = append(res, Result{Title: stripHTML(r.Title), URL: r.URL, Snippet: stripHTML(r.Description)})
		if len(res) >= limit {
			break
		}
	}
	return res, nil
}

func searchSearxng(ctx context.Context, cfg Config, query string, limit int) ([]Result, error) {
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("the SearXNG provider needs the instance URL")
	}
	u := strings.TrimRight(cfg.BaseURL, "/") + "/search?format=json&q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("searxng: status %d", resp.StatusCode)
	}
	var out struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	var res []Result
	for _, r := range out.Results {
		res = append(res, Result{Title: r.Title, URL: r.URL, Snippet: r.Content})
		if len(res) >= limit {
			break
		}
	}
	return res, nil
}

var (
	ddgResult  = regexp.MustCompile(`(?s)<a[^>]+class="result__a"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	ddgSnippet = regexp.MustCompile(`(?s)<a[^>]+class="result__snippet"[^>]*>(.*?)</a>`)
)

// searchDuckDuckGo scrapes the keyless HTML endpoint. It needs no account,
// which makes it the default, but it is the most fragile backend.
func searchDuckDuckGo(ctx context.Context, query string, limit int) ([]Result, error) {
	u := "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("duckduckgo: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	page := string(body)

	links := ddgResult.FindAllStringSubmatch(page, limit)
	snips := ddgSnippet.FindAllStringSubmatch(page, limit)
	var res []Result
	for i, m := range links {
		r := Result{URL: ddgURL(m[1]), Title: stripHTML(m[2])}
		if i < len(snips) {
			r.Snippet = stripHTML(snips[i][1])
		}
		res = append(res, r)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("no results (the search backend may be blocking automated queries; " +
			"configure Brave or SearXNG in the panel settings)")
	}
	return res, nil
}

// ddgURL unwraps DuckDuckGo's /l/?uddg=<encoded> redirector.
func ddgURL(raw string) string {
	raw = html.UnescapeString(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if target := u.Query().Get("uddg"); target != "" {
		return target
	}
	return raw
}

// Fetch downloads a page and returns it as plain text.
func Fetch(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("only http and https URLs can be fetched")
	}
	if err := checkPublic(u); err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,text/plain,application/json;q=0.9,*/*;q=0.5")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	ct := resp.Header.Get("Content-Type")
	if strings.Contains(ct, "html") {
		return stripHTML(string(body)), nil
	}
	if strings.HasPrefix(ct, "text/") || strings.Contains(ct, "json") || strings.Contains(ct, "xml") {
		return string(body), nil
	}
	return "", fmt.Errorf("unsupported content type %q — only text pages can be read", ct)
}

// checkPublic refuses anything that is not a public internet address, so the
// agent cannot reach the panel's own API, the database, or cloud metadata.
func checkPublic(u *url.URL) error {
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("URL has no host")
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return fmt.Errorf("cannot resolve %s", host)
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
			ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
			return fmt.Errorf("refusing to fetch %s: it resolves to a non-public address", host)
		}
	}
	return nil
}

// Go's regexp has no backreferences, so each dropped element gets its own
// pattern.
var reDrop = []*regexp.Regexp{
	regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`),
	regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`),
	regexp.MustCompile(`(?is)<noscript[^>]*>.*?</noscript>`),
	regexp.MustCompile(`(?is)<svg[^>]*>.*?</svg>`),
	regexp.MustCompile(`(?is)<head[^>]*>.*?</head>`),
	regexp.MustCompile(`(?is)<!--.*?-->`),
}

var (
	reBreak = regexp.MustCompile(`(?i)<(br|/p|/div|/li|/h[1-6]|/tr)[^>]*>`)
	reTag   = regexp.MustCompile(`(?s)<[^>]+>`)
	reSpace = regexp.MustCompile(`[ \t]+`)
	reBlank = regexp.MustCompile(`\n{3,}`)
)

// stripHTML turns markup into readable plain text.
func stripHTML(s string) string {
	for _, re := range reDrop {
		s = re.ReplaceAllString(s, " ")
	}
	s = reBreak.ReplaceAllString(s, "\n")
	s = reTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = reSpace.ReplaceAllString(s, " ")
	var lines []string
	for _, ln := range strings.Split(s, "\n") {
		lines = append(lines, strings.TrimSpace(ln))
	}
	s = strings.Join(lines, "\n")
	s = reBlank.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
