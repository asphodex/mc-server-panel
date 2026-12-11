package modpack

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

// writeMrpack builds a .mrpack on disk from a name -> contents map.
func writeMrpack(t *testing.T, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pack.mrpack")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

const sampleIndex = `{
  "formatVersion": 1,
  "game": "minecraft",
  "versionId": "1.2.3",
  "name": "Test Pack",
  "summary": "a pack",
  "files": [
    {"path": "mods/lib.jar", "downloads": ["https://cdn.modrinth.com/data/a/lib.jar"], "fileSize": 10},
    {"path": "mods/client-only.jar", "env": {"client": "required", "server": "unsupported"},
     "downloads": ["https://cdn.modrinth.com/data/b/c.jar"], "fileSize": 20},
    {"path": "mods/server-only.jar", "env": {"client": "unsupported", "server": "required"},
     "downloads": ["https://evil.example.com/x.jar"], "fileSize": 30}
  ],
  "dependencies": {"minecraft": "1.20.1", "fabric-loader": "0.15.7"}
}`

func TestReadIndex(t *testing.T) {
	path := writeMrpack(t, map[string]string{IndexName: sampleIndex})
	ix, err := ReadIndex(path)
	if err != nil {
		t.Fatalf("ReadIndex: %v", err)
	}
	if ix.Name != "Test Pack" || len(ix.Files) != 3 {
		t.Fatalf("unexpected index: %+v", ix)
	}
	if got := ix.MCVersion(); got != "1.20.1" {
		t.Errorf("MCVersion = %q, want 1.20.1", got)
	}
	name, ver := ix.Loader()
	if name != "fabric" || ver != "0.15.7" {
		t.Errorf("Loader = %q %q, want fabric 0.15.7", name, ver)
	}
}

func TestReadIndexRejectsPlainZip(t *testing.T) {
	path := writeMrpack(t, map[string]string{"readme.txt": "hi"})
	if _, err := ReadIndex(path); err == nil {
		t.Fatal("expected an error for an archive without an index")
	}
}

// NeoForge packs sometimes list both loaders; the specific one has to win.
func TestLoaderPrefersNeoForge(t *testing.T) {
	ix := &Index{Dependencies: map[string]string{"minecraft": "1.21", "forge": "50.0.0", "neoforge": "21.0.1"}}
	if name, ver := ix.Loader(); name != "neoforge" || ver != "21.0.1" {
		t.Errorf("Loader = %q %q, want neoforge 21.0.1", name, ver)
	}
}

func TestFileServerSideAndEnvironment(t *testing.T) {
	path := writeMrpack(t, map[string]string{IndexName: sampleIndex})
	ix, err := ReadIndex(path)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		wantedOnServer bool
		environment    string
	}{
		{true, "client+server"},  // no env block
		{false, "client+server"}, // client-only
		{true, "server"},         // server-only
	}
	for i, want := range cases {
		f := ix.Files[i]
		if got := f.WantedOnServer(); got != want.wantedOnServer {
			t.Errorf("%s: WantedOnServer = %v, want %v", f.Path, got, want.wantedOnServer)
		}
		if got := f.Environment(); got != want.environment {
			t.Errorf("%s: Environment = %q, want %q", f.Path, got, want.environment)
		}
	}
}

func TestPickDownloadRejectsUnknownHost(t *testing.T) {
	f := File{Path: "mods/x.jar", Downloads: []string{"https://evil.example.com/x.jar"}}
	if url, err := f.PickDownload(); err == nil {
		t.Fatalf("expected a rejection, got %q", url)
	}
	f.Downloads = append(f.Downloads, "https://cdn.modrinth.com/data/x.jar")
	url, err := f.PickDownload()
	if err != nil {
		t.Fatalf("PickDownload: %v", err)
	}
	if url != "https://cdn.modrinth.com/data/x.jar" {
		t.Errorf("picked %q, want the modrinth URL", url)
	}
}

func TestCleanPathRejectsEscapes(t *testing.T) {
	for _, bad := range []string{"", "/etc/passwd", "../outside.jar", "mods/../../x.jar", `..\win.jar`} {
		if got, err := CleanPath(bad); err == nil {
			t.Errorf("CleanPath(%q) = %q, want an error", bad, got)
		}
	}
	for in, want := range map[string]string{
		"mods/a.jar":        "mods/a.jar",
		`config\sub\b.toml`: "config/sub/b.toml",
		"./config/./c.toml": "config/c.toml",
		"mods/sub/../d.jar": "mods/d.jar",
	} {
		got, err := CleanPath(in)
		if err != nil {
			t.Errorf("CleanPath(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("CleanPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtractOverrides(t *testing.T) {
	path := writeMrpack(t, map[string]string{
		IndexName:                          sampleIndex,
		"overrides/config/a.toml":          "shared",
		"overrides/server.properties":      "motd=hacked",
		"server-overrides/config/a.toml":   "server wins",
		"server-overrides/mods/extra.jar":  "jar bytes",
		"client-overrides/config/gui.toml": "client only",
	})
	dest := t.TempDir()
	written, err := ExtractOverrides(path, dest)
	if err != nil {
		t.Fatalf("ExtractOverrides: %v", err)
	}

	got := map[string]bool{}
	for _, w := range written {
		if got[w.Path] {
			t.Errorf("%s reported twice", w.Path)
		}
		got[w.Path] = true
	}
	for _, want := range []string{"config/a.toml", "mods/extra.jar"} {
		if !got[want] {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	if got["config/gui.toml"] {
		t.Error("client-only overrides must not be extracted onto a server")
	}
	if got["server.properties"] {
		t.Error("panel-managed server.properties must not be overwritten by a pack")
	}
	if _, err := os.Stat(filepath.Join(dest, "server.properties")); !os.IsNotExist(err) {
		t.Error("server.properties was written to disk")
	}

	// server-overrides/ is applied last, so it wins over the shared tree.
	body, err := os.ReadFile(filepath.Join(dest, "config", "a.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "server wins" {
		t.Errorf("config/a.toml = %q, want the server override", body)
	}
}
