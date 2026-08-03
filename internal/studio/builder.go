package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Builder compiles a workspace inside a throwaway sibling docker container so
// the (agent-written) build scripts never execute in the panel's environment.
type Builder struct {
	Image   string // gradle+JDK image, e.g. gradle:8.14-jdk21
	Timeout time.Duration
}

func NewBuilder(image string) *Builder {
	if image == "" {
		image = "gradle:8.14-jdk21"
	}
	return &Builder{Image: image, Timeout: 25 * time.Minute}
}

// BuildResult is the outcome of one sandboxed gradle build.
type BuildResult struct {
	OK      bool
	Log     string
	JarPath string // absolute path of the built jar, if any
}

// Build runs `gradle build` in the sandbox. The gradle cache directory is
// shared between builds so dependency downloads happen once.
func (b *Builder) Build(ctx context.Context, ws *Workspace, modID string) (*BuildResult, error) {
	res, err := b.build(ctx, ws, modID, true)
	// Some hosts (kernel/LSM quirks) fail every exec under no-new-privileges;
	// retry once without it, keeping --user and --cap-drop ALL.
	if err == nil && !res.OK && strings.Contains(res.Log, "operation not permitted") &&
		strings.Contains(res.Log, "exec ") {
		return b.build(ctx, ws, modID, false)
	}
	return res, err
}

func (b *Builder) build(ctx context.Context, ws *Workspace, modID string, nnp bool) (*BuildResult, error) {
	workDir := ws.Dir(modID)
	cacheDir := ws.CacheDir()
	if err := os.MkdirAll(cacheDir, 0o777); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, b.Timeout)
	defer cancel()

	name := fmt.Sprintf("mcsp-studio-%s-%d", modID, time.Now().UnixNano()%1e6)
	args := []string{
		"run", "--rm", "--name", name,
		"-v", workDir + ":/work",
		"-v", cacheDir + ":/gradle-home",
		"-w", "/work",
		"-e", "GRADLE_USER_HOME=/gradle-home",
		"-e", "HOME=/gradle-home",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--memory", "4g", "--memory-swap", "4g",
		"--pids-limit", "768",
		"--cpus", "2",
		"--cap-drop", "ALL",
	}
	if nnp {
		args = append(args, "--security-opt", "no-new-privileges")
	}
	args = append(args, b.Image,
		"gradle", "build", "--no-daemon", "--console=plain", "--stacktrace")

	cmd := exec.CommandContext(ctx, "docker", args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()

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
		var execErr *exec.Error
		if errors.As(err, &execErr) {
			return nil, fmt.Errorf("docker not available: %w (the studio sandbox requires access to the docker CLI)", err)
		}
		return res, nil
	}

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

// tail keeps the last chunk of a build log.
func tail(s string) string {
	const max = 200 * 1024
	if len(s) <= max {
		return s
	}
	return "[... earlier output trimmed ...]\n" + s[len(s)-max:]
}
