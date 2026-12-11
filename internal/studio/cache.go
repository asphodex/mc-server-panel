package studio

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Toolchain caches
//
// The first build of a Minecraft version decompiles the game: it needs several
// gigabytes and minutes of CPU, while every later build of that version reuses
// the result in seconds. Small servers cannot afford that one-time step, so the
// panel treats the warmed cache as a portable artifact: build once anywhere,
// export a bundle into the cache directory, ship the directory to the server
// (it lives inside the project by default), and builds there pick it up
// automatically.

// bundleName matches "<platform>-<mcVersion>.tar.gz".
var bundleName = regexp.MustCompile(`^([a-z]+)-([0-9][0-9A-Za-z._-]*)\.tar\.gz$`)

// CacheBundle is one exported toolchain cache.
type CacheBundle struct {
	Name      string    `json:"name"`
	Platform  string    `json:"platform"`
	MCVersion string    `json:"mcVersion"`
	SizeBytes int64     `json:"sizeBytes"`
	CreatedAt time.Time `json:"createdAt"`
	Installed bool      `json:"installed"` // already applied to the live cache
}

// CacheStatus is what the UI shows for the caches tab.
type CacheStatus struct {
	Dir       string        `json:"dir"`
	LiveBytes int64         `json:"liveBytes"`
	Busy      bool          `json:"busy"`
	Activity  string        `json:"activity"`
	Bundles   []CacheBundle `json:"bundles"`
}

// CacheStore manages the bundle directory and the live gradle cache.
type CacheStore struct {
	Dir string // where bundles live (STUDIO_CACHE_DIR)
	WS  *Workspace

	mu       sync.Mutex
	busy     bool
	activity string
	// notify reports progress to the UI; may be nil.
	notify func(kind, message string)
}

func NewCacheStore(dir string, ws *Workspace, notify func(kind, message string)) (*CacheStore, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	return &CacheStore{Dir: abs, WS: ws, notify: notify}, nil
}

func (c *CacheStore) say(kind, msg string) {
	if c.notify != nil {
		c.notify(kind, msg)
	}
}

// BundleFor returns the conventional bundle name for a platform+version.
func BundleFor(platform, mcVersion string) string {
	return platform + "-" + mcVersion + ".tar.gz"
}

func (c *CacheStore) path(name string) string { return filepath.Join(c.Dir, filepath.Base(name)) }

// markerFor is the file recording that a bundle was applied to the live cache.
func (c *CacheStore) markerFor(name string) string {
	return filepath.Join(c.WS.CacheDir(), ".mcsp-imported-"+strings.TrimSuffix(name, ".tar.gz"))
}

// Status lists the bundle directory plus the state of the live cache.
func (c *CacheStore) Status() CacheStatus {
	c.mu.Lock()
	st := CacheStatus{Dir: c.Dir, Busy: c.busy, Activity: c.activity}
	c.mu.Unlock()

	st.LiveBytes = dirSize(c.WS.CacheDir())
	entries, err := os.ReadDir(c.Dir)
	if err != nil {
		return st
	}
	for _, e := range entries {
		m := bundleName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		b := CacheBundle{
			Name: e.Name(), Platform: m[1], MCVersion: m[2],
			SizeBytes: info.Size(), CreatedAt: info.ModTime(),
		}
		if _, err := os.Stat(c.markerFor(e.Name())); err == nil {
			b.Installed = true
		}
		st.Bundles = append(st.Bundles, b)
	}
	sort.Slice(st.Bundles, func(i, j int) bool { return st.Bundles[i].Name < st.Bundles[j].Name })
	return st
}

// begin claims the single worker slot; cache operations move hundreds of
// megabytes and must not overlap.
func (c *CacheStore) begin(activity string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy {
		return fmt.Errorf("another cache operation is running: %s", c.activity)
	}
	c.busy, c.activity = true, activity
	return nil
}

func (c *CacheStore) end() {
	c.mu.Lock()
	c.busy, c.activity = false, ""
	c.mu.Unlock()
}

// Export packs the live gradle cache into a bundle for platform+mcVersion.
func (c *CacheStore) Export(platform, mcVersion string) error {
	name := BundleFor(platform, mcVersion)
	if err := c.begin("exporting " + name); err != nil {
		return err
	}
	defer c.end()

	src := c.WS.CacheDir()
	if dirSize(src) < 1<<20 {
		return fmt.Errorf("the build cache is empty — run a successful build for %s %s first", platform, mcVersion)
	}
	c.say("info", "Packing the toolchain cache for "+platform+" "+mcVersion+"…")

	tmp := c.path(name) + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	// BestSpeed: the cache is mostly jars, which barely compress — spending
	// minutes of CPU on them buys almost nothing.
	gz, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	tw := tar.NewWriter(gz)

	manifest, _ := json.Marshal(map[string]any{
		"platform": platform, "mcVersion": mcVersion, "createdAt": time.Now().UTC(),
	})
	if err := writeTarBytes(tw, "mcsp-cache.json", manifest); err != nil {
		closeAll(tw, gz, f)
		os.Remove(tmp)
		return err
	}
	if err := addTree(tw, src, "cache"); err != nil {
		closeAll(tw, gz, f)
		os.Remove(tmp)
		return err
	}
	if err := closeAll(tw, gz, f); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, c.path(name)); err != nil {
		return err
	}
	// The live cache already contains this bundle's content.
	_ = os.WriteFile(c.markerFor(name), []byte(time.Now().UTC().Format(time.RFC3339)), 0o644)
	c.say("success", "Toolchain cache exported: "+name)
	return nil
}

// Import unpacks a bundle into the live gradle cache (merging, never wiping).
func (c *CacheStore) Import(name string) error {
	name = filepath.Base(name)
	if !bundleName.MatchString(name) {
		return fmt.Errorf("not a toolchain cache bundle: %s", name)
	}
	if err := c.begin("importing " + name); err != nil {
		return err
	}
	defer c.end()
	return c.importLocked(name)
}

func (c *CacheStore) importLocked(name string) error {
	f, err := os.Open(c.path(name))
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	c.say("info", "Unpacking toolchain cache "+name+"…")
	dst := c.WS.CacheDir()
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return err
	}

	tr := tar.NewReader(gz)
	var files int
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		rel, ok := strings.CutPrefix(hdr.Name, "cache/")
		if !ok {
			continue // manifest and anything unexpected
		}
		target, err := safeJoin(dst, rel)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode)&0o777)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
			files++
		}
	}
	if err := os.WriteFile(c.markerFor(name), []byte(time.Now().UTC().Format(time.RFC3339)), 0o644); err != nil {
		return err
	}
	c.say("success", fmt.Sprintf("Toolchain cache %s applied (%d files) — builds for this version will be fast", name, files))
	return nil
}

// EnsureFor applies a matching bundle before a build if one is present and has
// not been applied yet. This is what makes a shipped cache directory "just
// work" on a fresh server.
func (c *CacheStore) EnsureFor(platform, mcVersion string, onLine func(string)) {
	name := BundleFor(platform, mcVersion)
	if _, err := os.Stat(c.path(name)); err != nil {
		return
	}
	if _, err := os.Stat(c.markerFor(name)); err == nil {
		return // already applied
	}
	if err := c.begin("importing " + name); err != nil {
		return // another operation is running; the build proceeds cold
	}
	defer c.end()
	if onLine != nil {
		onLine("[cache] applying prewarmed toolchain cache " + name + " …")
	}
	if err := c.importLocked(name); err != nil {
		c.say("error", "Failed to apply "+name+": "+err.Error())
		if onLine != nil {
			onLine("[cache] failed to apply " + name + ": " + err.Error())
		}
		return
	}
	if onLine != nil {
		onLine("[cache] toolchain cache applied — the Minecraft decompile step will be skipped")
	}
}

// Delete removes a bundle from the directory.
func (c *CacheStore) Delete(name string) error {
	name = filepath.Base(name)
	if !bundleName.MatchString(name) {
		return fmt.Errorf("not a toolchain cache bundle: %s", name)
	}
	return os.Remove(c.path(name))
}

// Save stores an uploaded bundle under its conventional name.
func (c *CacheStore) Save(name string, r io.Reader) error {
	name = filepath.Base(name)
	if !bundleName.MatchString(name) {
		return fmt.Errorf("expected a bundle named <platform>-<mcVersion>.tar.gz, got %q", name)
	}
	if err := c.begin("receiving " + name); err != nil {
		return err
	}
	defer c.end()

	tmp := c.path(name) + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	f.Close()
	if err := os.Rename(tmp, c.path(name)); err != nil {
		return err
	}
	// A replaced bundle must be re-applied.
	_ = os.Remove(c.markerFor(name))
	c.say("success", "Toolchain cache uploaded: "+name)
	return nil
}

// BundlePath returns the on-disk path of a bundle for download.
func (c *CacheStore) BundlePath(name string) (string, error) {
	name = filepath.Base(name)
	if !bundleName.MatchString(name) {
		return "", fmt.Errorf("not a toolchain cache bundle: %s", name)
	}
	p := c.path(name)
	if _, err := os.Stat(p); err != nil {
		return "", err
	}
	return p, nil
}

// --- helpers ---

func safeJoin(root, rel string) (string, error) {
	clean := filepath.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))[1:]
	if clean == "" {
		return "", fmt.Errorf("empty path in archive")
	}
	target := filepath.Join(root, clean)
	if !strings.HasPrefix(target, filepath.Clean(root)+string(os.PathSeparator)) {
		return "", fmt.Errorf("archive entry escapes the cache directory: %s", rel)
	}
	return target, nil
}

func writeTarBytes(tw *tar.Writer, name string, data []byte) error {
	if err := tw.WriteHeader(&tar.Header{
		Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg, ModTime: time.Now(),
	}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

// addTree writes a directory tree into the archive under prefix, skipping
// symlinks and sockets that cannot be restored meaningfully.
func addTree(tw *tar.Writer, root, prefix string) error {
	return filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // unreadable entries are not worth failing an export
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil || rel == "." {
			return nil
		}
		name := prefix + "/" + filepath.ToSlash(rel)
		switch {
		case info.IsDir():
			return tw.WriteHeader(&tar.Header{
				Name: name + "/", Mode: 0o755, Typeflag: tar.TypeDir, ModTime: info.ModTime(),
			})
		case info.Mode().IsRegular():
			if err := tw.WriteHeader(&tar.Header{
				Name: name, Mode: int64(info.Mode().Perm()), Size: info.Size(),
				Typeflag: tar.TypeReg, ModTime: info.ModTime(),
			}); err != nil {
				return err
			}
			f, err := os.Open(p)
			if err != nil {
				return nil
			}
			defer f.Close()
			_, err = io.Copy(tw, f)
			return err
		}
		return nil
	})
}

func closeAll(tw *tar.Writer, gz *gzip.Writer, f *os.File) error {
	if err := tw.Close(); err != nil {
		gz.Close()
		f.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func dirSize(path string) int64 {
	var total int64
	filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}
