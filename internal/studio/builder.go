package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Builder compiles a workspace inside a throwaway sibling docker container so
// the (agent-written) build scripts never execute in the panel's environment.
type Builder struct {
	Image   string // gradle+JDK image, e.g. gradle:8.14-jdk21
	Timeout time.Duration

	// DataDir is the panel's data directory as the panel itself sees it.
	DataDir string
	// Mount is what gets mounted into build containers at /data. When the panel
	// runs in a container its own paths do not exist on the host, so this must
	// name the docker volume (or host path) backing DataDir; empty means the
	// panel runs directly on the host and DataDir is used as-is.
	Mount string

	// Resource limits for the sandbox. Swap is the combined memory+swap
	// ceiling docker expects; empty means "no swap".
	Memory string
	Swap   string
	CPUs   string

	// slots serializes builds. Concurrent builds would multiply the memory
	// ceiling above, which is what actually endangers a small host running
	// Minecraft servers alongside the panel.
	slots chan struct{}
}

// Limits holds the sandbox resource configuration.
type Limits struct {
	Memory string
	Swap   string
	CPUs   string
}

func NewBuilder(image, dataDir, mount string, lim Limits) *Builder {
	if image == "" {
		image = "gradle:8.14-jdk21"
	}
	if lim.Memory == "" {
		lim.Memory = "3g"
	}
	if lim.CPUs == "" {
		lim.CPUs = "2"
	}
	abs, err := filepath.Abs(dataDir)
	if err == nil {
		dataDir = abs
	}
	return &Builder{
		Image: image, Timeout: 25 * time.Minute, DataDir: dataDir, Mount: mount,
		Memory: lim.Memory, Swap: lim.Swap, CPUs: lim.CPUs,
		slots: make(chan struct{}, 1),
	}
}

// mountSource is what docker mounts at /data inside the build container.
func (b *Builder) mountSource() string {
	if b.Mount != "" {
		return b.Mount
	}
	return b.DataDir
}

// BuildResult is the outcome of one sandboxed gradle build.
type BuildResult struct {
	OK      bool
	Log     string
	JarPath string // absolute path of the built jar, if any
}

// Build runs `gradle build` in the sandbox. The gradle cache directory is
// shared between builds so dependency downloads happen once. onLine, if set,
// receives each output line as it is produced — the first build of an MC
// version takes many minutes, so callers stream it to the UI.
func (b *Builder) Build(ctx context.Context, ws *Workspace, modID string, onLine func(string)) (*BuildResult, error) {
	// Wait for the single build slot.
	select {
	case b.slots <- struct{}{}:
	default:
		if onLine != nil {
			onLine("[sandbox] another build is running — queued")
		}
		select {
		case b.slots <- struct{}{}:
		case <-ctx.Done():
			return &BuildResult{OK: false, Log: "[build cancelled while queued]"}, nil
		}
	}
	defer func() { <-b.slots }()

	res, err := b.build(ctx, ws, modID, true, onLine)
	// Some hosts (kernel/LSM quirks) fail every exec under no-new-privileges;
	// retry once without it, keeping --user and --cap-drop ALL.
	if err == nil && !res.OK && strings.Contains(res.Log, "operation not permitted") &&
		strings.Contains(res.Log, "exec ") {
		if onLine != nil {
			onLine("[sandbox] this host rejects exec under no-new-privileges — retrying with the remaining hardening")
		}
		return b.build(ctx, ws, modID, false, onLine)
	}
	return res, err
}

func (b *Builder) build(ctx context.Context, ws *Workspace, modID string, nnp bool, onLine func(string)) (*BuildResult, error) {
	workDir := ws.Dir(modID)
	cacheDir := ws.CacheDir()
	if err := os.MkdirAll(cacheDir, 0o777); err != nil {
		return nil, err
	}

	// Mount the whole data root and address the workspace by its path inside
	// it: the panel's own absolute paths are meaningless to the docker daemon
	// when the panel itself runs in a container.
	workRel, err := filepath.Rel(b.DataDir, workDir)
	if err != nil || strings.HasPrefix(workRel, "..") {
		return nil, fmt.Errorf("workspace %s is outside the data directory %s", workDir, b.DataDir)
	}
	cacheRel, err := filepath.Rel(b.DataDir, cacheDir)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, b.Timeout)
	defer cancel()

	name := fmt.Sprintf("mcsp-studio-%s-%d", modID, time.Now().UnixNano()%1e6)
	args := []string{
		"run", "--rm", "--name", name,
		"-v", b.mountSource() + ":/data",
		"-w", "/data/" + filepath.ToSlash(workRel),
		"-e", "GRADLE_USER_HOME=/data/" + filepath.ToSlash(cacheRel),
		"-e", "HOME=/data/" + filepath.ToSlash(cacheRel),
		// NeoForge's decompile step forks its own JVM, which org.gradle.jvmargs
		// does not reach; by default it would take only 25% of the container
		// and die decompiling Minecraft. JAVA_TOOL_OPTIONS is honoured by every
		// JVM started inside the container.
		"-e", "JAVA_TOOL_OPTIONS=-XX:MaxRAMPercentage=70",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--memory", b.Memory,
		"--memory-swap", swapOr(b.Memory, b.Swap),
		"--pids-limit", "768",
		"--cpus", b.CPUs,
		"--cap-drop", "ALL",
	}
	if nnp {
		args = append(args, "--security-opt", "no-new-privileges")
	}
	args = append(args, b.Image,
		// No --stacktrace: it buries the actual diagnosis under hundreds of
		// internal Gradle frames, in the log and in the agent's tool result.
		"gradle", "build", "--no-daemon", "--console=plain",
		// Keep the heap in step with the container ceiling; on the command line
		// this wins over whatever gradle.properties says. Headroom is left for
		// metaspace and for the separate JVM the decompile step forks.
		"-Dorg.gradle.jvmargs=-Xmx"+heapFor(b.Memory))

	cmd := exec.CommandContext(ctx, "docker", args...)
	var out bytes.Buffer
	var sink io.Writer = &out
	if onLine != nil {
		lw := &lineWriter{emit: onLine}
		defer lw.flush()
		sink = io.MultiWriter(&out, lw)
	}
	cmd.Stdout = sink
	cmd.Stderr = sink
	err = cmd.Run()

	// Killing the docker client does not stop the container; clean up on
	// timeout/cancel explicitly.
	if ctx.Err() != nil {
		rmCtx, rmCancel := context.WithTimeout(context.Background(), 30*time.Second)
		_ = exec.CommandContext(rmCtx, "docker", "rm", "-f", name).Run()
		rmCancel()
		return &BuildResult{OK: false, Log: tail(out.String()) + "\n[build timed out and was killed]"}, nil
	}

	res := &BuildResult{OK: err == nil, Log: tail(out.String())}
	if err != nil {
		// 137 = SIGKILL, which for a memory-capped container almost always
		// means the kernel OOM-killed it. Without this note the log just stops
		// mid-line and the failure looks inexplicable.
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 137 {
			res.Log += fmt.Sprintf("\n[sandbox] the build was killed — it hit the %s memory limit. "+
				"Raise STUDIO_BUILD_MEMORY, or allow swap via STUDIO_BUILD_SWAP (memory+swap combined).", b.Memory)
			return res, nil
		}
		var execErr *exec.Error
		if errors.As(err, &execErr) {
			return nil, fmt.Errorf("the build sandbox needs the docker CLI and a reachable docker socket, " +
				"but `docker` was not found. In a container deployment, install docker-cli in the panel image, " +
				"mount /var/run/docker.sock and set STUDIO_DATA_MOUNT to the volume backing DATA_DIR")
		}
		return res, nil
	}

	// Paths in the result are panel-side: the panel reads the jar itself.
	res.JarPath = findJar(filepath.Join(workDir, "build", "libs"))
	if res.JarPath == "" {
		res.OK = false
		res.Log += "\n[build reported success but no jar was found in build/libs]"
	}
	return res, nil
}

// findJar picks the main artifact from build/libs, ignoring sources/javadoc.
func findJar(libsDir string) string {
	entries, err := os.ReadDir(libsDir)
	if err != nil {
		return ""
	}
	var best string
	var bestTime time.Time
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".jar") ||
			strings.HasSuffix(n, "-sources.jar") || strings.HasSuffix(n, "-javadoc.jar") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if best == "" || info.ModTime().After(bestTime) {
			best = filepath.Join(libsDir, n)
			bestTime = info.ModTime()
		}
	}
	return best
}

// parseBytes reads docker-style sizes ("2g", "1536m", "512k", "2048").
func parseBytes(s string) int64 {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0
	}
	mult := int64(1)
	switch s[len(s)-1] {
	case 'k':
		mult, s = 1<<10, s[:len(s)-1]
	case 'm':
		mult, s = 1<<20, s[:len(s)-1]
	case 'g':
		mult, s = 1<<30, s[:len(s)-1]
	}
	n, err := strconv.ParseInt(strings.TrimSuffix(s, "b"), 10, 64)
	if err != nil {
		return 0
	}
	return n * mult
}

// heapFor sizes the JVM heap under a container memory ceiling, leaving room
// for metaspace, thread stacks and the forked decompile process.
func heapFor(memory string) string {
	total := parseBytes(memory)
	if total == 0 {
		return "2g"
	}
	// Half the container: the decompile tool runs in a separate JVM that needs
	// the rest (see JAVA_TOOL_OPTIONS above).
	heap := total * 50 / 100
	const minHeap = 768 << 20
	if heap < minHeap {
		heap = minHeap
	}
	return strconv.FormatInt(heap>>20, 10) + "m"
}

// swapOr returns docker's --memory-swap value: the combined memory+swap
// ceiling, defaulting to "no swap allowed".
func swapOr(memory, swap string) string {
	if swap == "" {
		return memory
	}
	return swap
}

// lineWriter splits a byte stream into lines and hands them to emit. Gradle
// progress output uses carriage returns, which are treated as line breaks so
// the UI sees progress updates instead of one giant line.
type lineWriter struct {
	emit func(string)
	buf  []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexAny(w.buf, "\n\r")
		if i < 0 {
			break
		}
		line := strings.TrimRight(string(w.buf[:i]), " \t")
		w.buf = w.buf[i+1:]
		if line != "" {
			w.emit(line)
		}
	}
	// Never let a pathological no-newline stream grow without bound.
	if len(w.buf) > 32*1024 {
		w.flush()
	}
	return len(p), nil
}

func (w *lineWriter) flush() {
	if len(w.buf) > 0 {
		if line := strings.TrimRight(string(w.buf), " \t"); line != "" {
			w.emit(line)
		}
		w.buf = nil
	}
}

// tail keeps the last chunk of a build log.
func tail(s string) string {
	const max = 200 * 1024
	if len(s) <= max {
		return s
	}
	return "[... earlier output trimmed ...]\n" + s[len(s)-max:]
}
