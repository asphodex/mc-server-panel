package api

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"mc-server-panel/internal/models"
)

// installCore resolves and downloads (and, for Forge, installs) the core for a
// server, mutating the server's loader/version/core-jar fields. It does not
// persist; the caller is responsible for saving.
func (a *App) installCore(ctx context.Context, sv *models.Server) error {
	prov, ok := a.Providers.Get(sv.Loader)
	if !ok {
		return fmt.Errorf("unknown loader %q", sv.Loader)
	}
	res, err := prov.Resolve(ctx, sv.MCVersion, sv.LoaderVersion)
	if err != nil {
		return err
	}
	dir, err := a.Storage.EnsureServerDir(sv.ID)
	if err != nil {
		return err
	}
	dest := filepath.Join(dir, res.Filename)
	if _, err := a.Storage.Download(ctx, res.URL, dest); err != nil {
		return err
	}
	sv.LoaderVersion = res.LoaderVersion

	if res.NeedsInstall {
		// Forge/NeoForge: run the installer to lay down libraries + launch args.
		if err := runJarInstaller(ctx, a.Cfg.JavaBin, dir, res.Filename); err != nil {
			return fmt.Errorf("%s install: %w", sv.Loader, err)
		}
		launch, err := detectInstallerLaunch(dir, sv.Loader, sv.MCVersion, sv.LoaderVersion)
		if err != nil {
			return err
		}
		sv.CoreJar = launch
	} else {
		sv.CoreJar = res.Filename
	}
	return nil
}

func runJarInstaller(ctx context.Context, javaBin, dir, installer string) error {
	cmd := exec.CommandContext(ctx, javaBin, "-jar", installer, "--installServer")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, string(out))
	}
	return nil
}

// detectInstallerLaunch finds how to start a freshly installed Forge/NeoForge
// server.
func detectInstallerLaunch(dir, loader, mc, ver string) (string, error) {
	full := mc + "-" + ver
	// Modern installers ship an args file under libraries/.
	argFiles := []string{
		filepath.Join("libraries", "net", "neoforged", "neoforge", ver, "unix_args.txt"),
		filepath.Join("libraries", "net", "minecraftforge", "forge", full, "unix_args.txt"),
	}
	for _, argFile := range argFiles {
		if _, err := os.Stat(filepath.Join(dir, argFile)); err == nil {
			return "@" + argFile, nil
		}
	}
	// Older Forge produces a runnable jar.
	for _, cand := range []string{
		fmt.Sprintf("forge-%s.jar", full),
		fmt.Sprintf("forge-%s-universal.jar", full),
	} {
		if _, err := os.Stat(filepath.Join(dir, cand)); err == nil {
			return cand, nil
		}
	}
	// Fallback: any loader jar that is not the installer.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		n := e.Name()
		if filepath.Ext(n) == ".jar" && strings.HasPrefix(n, loader+"-") && !strings.Contains(n, "installer") {
			return n, nil
		}
	}
	return "", fmt.Errorf("could not locate %s launch target after install", loader)
}
