package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"mc-server-panel/internal/llm"
	"mc-server-panel/internal/models"
	"mc-server-panel/internal/websearch"
)

func toolDefs() []llm.Tool {
	return []llm.Tool{
		{
			Name:        "search_docs",
			Description: "Full-text search over the official platform documentation for this Minecraft version. Returns matching page paths with snippets. Use short keyword queries (e.g. \"block entity renderer\", \"register item\").",
			Schema:      json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"Search keywords"}},"required":["query"]}`),
		},
		{
			Name:        "read_doc",
			Description: "Read one documentation page returned by search_docs, by its path.",
			Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"Page path from search_docs results"}},"required":["path"]}`),
		},
		{
			Name:        "list_files",
			Description: "List every file in the project workspace.",
			Schema:      json.RawMessage(`{"type":"object","properties":{}}`),
		},
		{
			Name:        "read_file",
			Description: "Read a workspace file by its relative path.",
			Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
		},
		{
			Name:        "write_file",
			Description: "Create or completely replace a workspace file. Always provide the FULL file content.",
			Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}`),
		},
		{
			Name:        "edit_file",
			Description: "Replace one exact text fragment in a workspace file. The old fragment must occur exactly once.",
			Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"old":{"type":"string","description":"Exact existing text"},"new":{"type":"string","description":"Replacement text"}},"required":["path","old","new"]}`),
		},
		{
			Name:        "delete_file",
			Description: "Delete a workspace file.",
			Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
		},
		{
			Name:        "web_search",
			Description: "Search the public web. Use it only for things the platform documentation does not cover — third-party library APIs, unfamiliar error messages, examples from other mods. Returns titles, URLs and snippets; follow up with read_url for the promising ones.",
			Schema:      json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"Search query"}},"required":["query"]}`),
		},
		{
			Name:        "read_url",
			Description: "Fetch a public web page and return it as plain text. Use it on URLs from web_search, or on a documentation/source URL you already know.",
			Schema:      json.RawMessage(`{"type":"object","properties":{"url":{"type":"string","description":"http(s) URL"}},"required":["url"]}`),
		},
		{
			Name:        "build",
			Description: "Compile the project with Gradle in an isolated sandbox. Returns the build outcome and the tail of the log. The first build may take several minutes (dependency download).",
			Schema:      json.RawMessage(`{"type":"object","properties":{}}`),
		},
	}
}

// execTool dispatches one tool call and returns the result text shown to the
// model (and, truncated, to the user).
func (a *Agent) execTool(ctx context.Context, mod *models.StudioMod, call llm.ToolCall) string {
	var args struct {
		Query   string `json:"query"`
		Path    string `json:"path"`
		Content string `json:"content"`
		Old     string `json:"old"`
		New     string `json:"new"`
		URL     string `json:"url"`
	}
	if err := json.Unmarshal([]byte(call.Args), &args); err != nil {
		return "error: invalid tool arguments: " + err.Error()
	}

	switch call.Name {
	case "search_docs":
		if strings.TrimSpace(args.Query) == "" {
			return "error: empty query"
		}
		hits, err := a.Store.SearchDocs(ctx, mod.Platform, mod.MCVersion, args.Query, 8)
		if err != nil {
			return "error: " + err.Error()
		}
		if len(hits) == 0 {
			return "No matches. Try different keywords, or list_docs is not available — the doc set may be small; try a broader term."
		}
		var b strings.Builder
		for _, h := range hits {
			fmt.Fprintf(&b, "== %s (%s)\n%s\n\n", h.Title, h.Path, stripTags(h.Snippet))
		}
		return b.String()

	case "read_doc":
		content, err := a.Store.ReadDoc(ctx, mod.Platform, mod.MCVersion, args.Path)
		if err != nil {
			return "error: page not found: " + args.Path
		}
		return llm.Truncate(content, 16*1024)

	case "list_files":
		files, err := a.WS.ListFiles(mod.ID)
		if err != nil {
			return "error: " + err.Error()
		}
		return strings.Join(files, "\n")

	case "read_file":
		content, err := a.WS.ReadFile(mod.ID, args.Path)
		if err != nil {
			return "error: " + err.Error()
		}
		return llm.Truncate(content, 32*1024)

	case "write_file":
		if err := a.WS.WriteFile(mod.ID, args.Path, args.Content); err != nil {
			return "error: " + err.Error()
		}
		a.publish(mod.ID, map[string]any{"kind": "files"})
		return fmt.Sprintf("wrote %s (%d bytes)", args.Path, len(args.Content))

	case "edit_file":
		content, err := a.WS.ReadFile(mod.ID, args.Path)
		if err != nil {
			return "error: " + err.Error()
		}
		n := strings.Count(content, args.Old)
		if n == 0 {
			return "error: the old fragment was not found in " + args.Path + "; read_file and retry with the exact text"
		}
		if n > 1 {
			return fmt.Sprintf("error: the old fragment occurs %d times in %s; provide a longer unique fragment", n, args.Path)
		}
		if err := a.WS.WriteFile(mod.ID, args.Path, strings.Replace(content, args.Old, args.New, 1)); err != nil {
			return "error: " + err.Error()
		}
		a.publish(mod.ID, map[string]any{"kind": "files"})
		return "edited " + args.Path

	case "delete_file":
		if err := a.WS.DeleteFile(mod.ID, args.Path); err != nil {
			return "error: " + err.Error()
		}
		a.publish(mod.ID, map[string]any{"kind": "files"})
		return "deleted " + args.Path

	case "web_search":
		if strings.TrimSpace(args.Query) == "" {
			return "error: empty query"
		}
		cfg, err := a.SearchConfig(ctx)
		if err != nil {
			return "error: " + err.Error()
		}
		hits, err := websearch.Search(ctx, cfg, args.Query, 6)
		if err != nil {
			return "error: " + err.Error()
		}
		var b strings.Builder
		for _, h := range hits {
			fmt.Fprintf(&b, "== %s\n%s\n%s\n\n", h.Title, h.URL, h.Snippet)
		}
		return b.String()

	case "read_url":
		cfg, err := a.SearchConfig(ctx)
		if err != nil {
			return "error: " + err.Error()
		}
		if !cfg.Enabled() {
			return "error: web access is disabled in the panel settings"
		}
		text, err := websearch.Fetch(ctx, args.URL)
		if err != nil {
			return "error: " + err.Error()
		}
		return llm.Truncate(text, 24*1024)

	case "build":
		return a.RunBuild(ctx, mod)

	default:
		return "error: unknown tool " + call.Name
	}
}

// RunBuild executes the sandboxed build, records it and distributes the jar.
func (a *Agent) RunBuild(ctx context.Context, mod *models.StudioMod) string {
	a.setBuilding(mod.ID, true)
	defer a.setBuilding(mod.ID, false)
	a.publish(mod.ID, map[string]any{"kind": "buildStart"})

	// Stream the log to the UI in small batches: the first build of an MC
	// version runs for many minutes, and a per-line event storm would swamp
	// the bus (slow SSE consumers drop events).
	logs := newLogBatcher(func(lines []string) {
		a.publish(mod.ID, map[string]any{"kind": "buildLog", "lines": lines})
	})
	// A prewarmed toolchain cache for this platform+version, if one was shipped
	// with the project, is applied before the first build that needs it.
	if a.Caches != nil {
		a.Caches.EnsureFor(mod.Platform, mod.MCVersion, logs.add)
	}
	res, err := a.Builder.Build(ctx, a.WS, mod.ID, logs.add)
	logs.stop()
	if err != nil {
		a.publish(mod.ID, map[string]any{"kind": "buildEnd", "ok": false})
		return "error: " + err.Error()
	}

	build := &models.StudioBuild{ModID: mod.ID, OK: res.OK, Log: res.Log, JarPath: res.JarPath}
	_ = a.Store.AddStudioBuild(ctx, build)

	if res.OK {
		mod.JarPath = res.JarPath
		mod.Status = "released"
		_ = a.Store.UpdateStudioMod(ctx, mod)
		if a.OnBuild != nil {
			a.OnBuild(ctx, mod, res.JarPath)
		}
	}
	a.publish(mod.ID, map[string]any{"kind": "buildEnd", "ok": res.OK})

	if res.OK {
		return "BUILD SUCCESSFUL — jar produced and stored\n\n" + llm.TruncateHead(res.Log, 2*1024)
	}
	// Lead with the diagnosis: the raw tail of a Gradle failure is stack frames,
	// and the line that explains the failure sits far above it.
	return "BUILD FAILED\n\n" + summarizeBuildLog(res.Log) +
		"--- end of raw log ---\n" + llm.TruncateHead(res.Log, 6*1024)
}

// stripTags removes ts_headline's <b> markers from snippets.
func stripTags(s string) string {
	return strings.NewReplacer("<b>", "", "</b>", "").Replace(s)
}
