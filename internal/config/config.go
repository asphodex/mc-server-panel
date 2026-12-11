package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration loaded from environment / .env file.
type Config struct {
	HTTPAddr      string
	DatabaseURL   string
	DataDir       string
	JWTSecret     string
	AdminUser     string
	AdminPassword string
	JavaBin       string
	CurseForgeKey string
	StudioImage   string
	StudioMount   string
	StudioCache   string
	StudioMemory  string
	StudioSwap    string
	StudioCPUs    string
}

// Load reads configuration from the environment. If a .env file exists in the
// working directory it is loaded first (without overriding already-set vars).
func Load() *Config {
	loadDotEnv(".env")

	c := &Config{
		HTTPAddr:      env("HTTP_ADDR", ":8080"),
		DatabaseURL:   env("DATABASE_URL", "postgres://mcpanel:mcpanel@localhost:5432/mcpanel?sslmode=disable"),
		DataDir:       env("DATA_DIR", "./data"),
		JWTSecret:     env("JWT_SECRET", "change-me-in-production"),
		AdminUser:     env("ADMIN_USER", "admin"),
		AdminPassword: env("ADMIN_PASSWORD", "admin"),
		JavaBin:       env("JAVA_BIN", "java"),
		CurseForgeKey: env("CURSEFORGE_API_KEY", ""),
		StudioImage:   env("STUDIO_BUILDER_IMAGE", "gradle:8.14-jdk21"),
		// Docker volume (or host path) backing DATA_DIR. Required when the
		// panel itself runs in a container: build containers are siblings, so
		// they cannot see the panel's own filesystem paths.
		StudioMount: env("STUDIO_DATA_MOUNT", ""),
		// Prewarmed toolchain caches. Lives next to the code by default so it
		// travels with the project to the server, where builds pick it up.
		StudioCache: env("STUDIO_CACHE_DIR", "./toolchains"),
		// Build sandbox limits. The first build of an MC version decompiles
		// Minecraft and is memory-hungry; on a small host lower the memory and
		// allow swap (STUDIO_BUILD_SWAP is memory+swap combined) so that
		// one-time step survives instead of being OOM-killed.
		// 5g is what the one-time Minecraft decompile actually needs (3g was
		// measured to fail); warm builds run fine in 2g.
		StudioMemory: env("STUDIO_BUILD_MEMORY", "5g"),
		StudioSwap:   env("STUDIO_BUILD_SWAP", ""),
		StudioCPUs:   env("STUDIO_BUILD_CPUS", "2"),
	}
	return c
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

// EnvInt is a small helper for optional integer env vars.
func EnvInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// loadDotEnv loads KEY=VALUE pairs from a dotenv file into the process
// environment without overriding variables that are already set.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		val = strings.Trim(val, `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}
