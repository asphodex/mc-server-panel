// Package docs downloads platform modding documentation (markdown from the
// official GitHub repos) and indexes it into Postgres for the Mod Studio
// agent's full-text search.
package docs

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"mc-server-panel/internal/store"
)

var client = &http.Client{Timeout: 10 * time.Minute}

// source describes where a platform's docs live.
type source struct {
	repo string // owner/name on GitHub
	// branch returns candidate branches, most specific first.
	branches func(mcVersion string) []string
	// prefix returns candidate directory prefixes inside the repo to index,
	// most specific first. Called with the set of top-level dirs found.
	prefixes func(mcVersion string, files map[string]string) []string
}

var sources = map[string]source{
	"neoforge": {
		repo:     "neoforged/Documentation",
		branches: func(string) []string { return []string{"main"} },
		prefixes: versionedDocsPrefixes,
	},
	"forge": {
		repo: "MinecraftForge/Documentation",
		branches: func(mc string) []string {
			// Docs branches follow "1.20.x" naming.
			parts := strings.Split(mc, ".")
			if len(parts) >= 2 {
				return []string{parts[0] + "." + parts[1] + ".x", "main", "master"}
			}
			return []string{"main", "master"}
		},
		prefixes: func(string, map[string]string) []string { return []string{"docs/", ""} },
	},
	"fabric": {
		repo:     "FabricMC/fabric-docs",
		branches: func(string) []string { return []string{"main"} },
		prefixes: func(string, map[string]string) []string { return []string{"develop/", ""} },
	},
	"paper": {
		repo:     "PaperMC/docs",
		branches: func(string) []string { return []string{"main"} },
		prefixes: func(_ string, files map[string]string) []string {
			// The Paper docs repo has moved its content dir around; try the
			// known layouts before falling back to the whole repo.
			return []string{"content/paper/", "content/", "docs/paper/", "docs/", "src/content/docs/paper/", ""}
		},
	},
	"purpur": {
		// Purpur servers run Paper plugins; reuse the Paper docs.
		repo:     "PaperMC/docs",
		branches: func(string) []string { return []string{"main"} },
		prefixes: func(_ string, files map[string]string) []string {
			return []string{"content/paper/", "content/", "docs/paper/", "docs/", "src/content/docs/paper/", ""}
		},
	},
}

// Supported reports whether docs can be fetched for a platform.
func Supported(platform string) bool {
	_, ok := sources[platform]
	return ok
}

// versionedDocsPrefixes picks the best Docusaurus versioned_docs folder for the
// MC version, falling back to the unversioned docs/ (latest).
func versionedDocsPrefixes(mcVersion string, files map[string]string) []string {
	versions := map[string]bool{}
	for p := range files {
		if rest, ok := strings.CutPrefix(p, "versioned_docs/version-"); ok {
			if i := strings.IndexByte(rest, '/'); i > 0 {
				versions[rest[:i]] = true
			}
		}
	}
	var out []string
	if versions[mcVersion] {
		out = append(out, "versioned_docs/version-"+mcVersion+"/")
	}
	// Prefix match: 1.21.1 also matches version-1.21.
	var partial []string
	for v := range versions {
		if v != mcVersion && (strings.HasPrefix(mcVersion, v) || strings.HasPrefix(v, mcVersion)) {
			partial = append(partial, v)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(partial)))
	for _, v := range partial {
		out = append(out, "versioned_docs/version-"+v+"/")
	}
	return append(out, "docs/")
}

// Fetch downloads and indexes docs for platform+mcVersion. It returns the
// number of indexed pages.
func Fetch(ctx context.Context, st *store.Store, platform, mcVersion string) (int, error) {
	src, ok := sources[platform]
	if !ok {
		return 0, fmt.Errorf("no documentation source for platform %q", platform)
	}

	var files map[string]string
	var err error
	for _, branch := range src.branches(mcVersion) {
		files, err = downloadRepo(ctx, src.repo, branch)
		if err == nil {
			break
		}
	}
	if err != nil {
		return 0, fmt.Errorf("download docs for %s: %w", platform, err)
	}

	var pages map[string][2]string
	for _, prefix := range src.prefixes(mcVersion, files) {
		pages = collectPages(files, prefix)
		if len(pages) > 0 {
			break
		}
	}
	if len(pages) == 0 {
		return 0, fmt.Errorf("no markdown pages found in %s", src.repo)
	}
	if err := st.ReplaceDocs(ctx, platform, mcVersion, pages); err != nil {
		return 0, err
	}
	return len(pages), nil
}

// downloadRepo fetches a GitHub repo tarball and returns markdown files as
// repo-relative path -> content.
func downloadRepo(ctx context.Context, repo, branch string) (map[string]string, error) {
	url := fmt.Sprintf("https://codeload.github.com/%s/tar.gz/refs/heads/%s", repo, branch)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mc-server-panel/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tarball %s@%s: status %d", repo, branch, resp.StatusCode)
	}

	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	files := map[string]string{}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := hdr.Name
		// Strip the "<repo>-<branch>/" top-level directory.
		if i := strings.IndexByte(name, '/'); i >= 0 {
			name = name[i+1:]
		}
		ext := strings.ToLower(path.Ext(name))
		if ext != ".md" && ext != ".mdx" {
			continue
		}
		if hdr.Size > 512*1024 {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, 512*1024))
		if err != nil {
			return nil, err
		}
		files[name] = string(b)
	}
	return files, nil
}

// collectPages filters files under prefix into path -> [title, content].
func collectPages(files map[string]string, prefix string) map[string][2]string {
	pages := map[string][2]string{}
	for p, content := range files {
		rel, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		title, body := parsePage(rel, content)
		if strings.TrimSpace(body) == "" {
			continue
		}
		pages[rel] = [2]string{title, body}
	}
	return pages
}

// parsePage strips YAML frontmatter and derives a title from it, the first H1,
// or the filename.
func parsePage(relPath, content string) (title, body string) {
	body = content
	if strings.HasPrefix(body, "---\n") {
		if end := strings.Index(body[4:], "\n---"); end >= 0 {
			front := body[4 : 4+end]
			body = body[4+end+4:]
			for _, line := range strings.Split(front, "\n") {
				if v, ok := strings.CutPrefix(strings.TrimSpace(line), "title:"); ok {
					title = strings.Trim(strings.TrimSpace(v), `"'`)
				}
			}
		}
	}
	if title == "" {
		for _, line := range strings.Split(body, "\n") {
			if h, ok := strings.CutPrefix(line, "# "); ok {
				title = strings.TrimSpace(h)
				break
			}
		}
	}
	if title == "" {
		title = strings.TrimSuffix(path.Base(relPath), path.Ext(relPath))
	}
	return title, strings.TrimSpace(body)
}
