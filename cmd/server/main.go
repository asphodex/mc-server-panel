package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mc-server-panel/internal/api"
	"mc-server-panel/internal/audit"
	"mc-server-panel/internal/auth"
	"mc-server-panel/internal/config"
	"mc-server-panel/internal/db"
	"mc-server-panel/internal/events"
	"mc-server-panel/internal/providers"
	"mc-server-panel/internal/registry"
	"mc-server-panel/internal/runner"
	"mc-server-panel/internal/storage"
	"mc-server-panel/internal/store"
	"mc-server-panel/internal/studio"
	"mc-server-panel/web"
)

func main() {
	cfg := config.Load()
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[mc-panel] ")

	ctx := context.Background()
	database, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer database.Close()
	if err := database.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	log.Printf("database connected and migrated")

	st, err := storage.New(cfg.DataDir)
	if err != nil {
		log.Fatalf("storage: %v", err)
	}
	log.Printf("data directory: %s", st.Root)

	bus := events.NewBus()
	studioWS, err := studio.NewWorkspace(cfg.DataDir)
	if err != nil {
		log.Fatalf("studio workspace: %v", err)
	}
	caches, err := studio.NewCacheStore(cfg.StudioCache, studioWS, func(level, msg string) {
		bus.Publish("notification", map[string]any{"level": level, "title": msg})
		bus.Publish("studio", map[string]any{"modId": "", "kind": "caches"})
	})
	if err != nil {
		log.Fatalf("studio cache directory: %v", err)
	}
	log.Printf("toolchain cache directory: %s", caches.Dir)

	panelStore := store.New(database.Pool)
	agent := studio.NewAgent(panelStore, bus, studioWS,
		studio.NewBuilder(cfg.StudioImage, cfg.DataDir, cfg.StudioMount, studio.Limits{
			Memory: cfg.StudioMemory,
			Swap:   cfg.StudioSwap,
			CPUs:   cfg.StudioCPUs,
		}))
	app := &api.App{
		Cfg:       cfg,
		Store:     panelStore,
		Auth:      auth.New(database.Pool, cfg.JWTSecret, cfg.AdminUser, cfg.AdminPassword),
		Runner:    runner.NewManager(cfg.JavaBin, bus),
		Providers: providers.NewRegistry(),
		Mods:      registry.New(cfg.CurseForgeKey),
		Storage:   st,
		Bus:       bus,
		Audit:     audit.New(database.Pool, bus),
		StudioWS:  studioWS,
		Agent:     agent,
		Caches:    caches,
		WebFS:     webAssets(),
	}
	agent.Caches = caches
	agent.OnBuild = app.DistributeStudioJar

	srv := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: app.Handler(),
	}

	// Periodically broadcast metrics for running servers.
	go metricsLoop(app)

	go func() {
		log.Printf("listening on %s", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Printf("shutting down, stopping servers...")
	app.Runner.StopAll()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

// metricsLoop pushes live metrics for running servers onto the event bus.
func metricsLoop(app *api.App) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		servers, err := app.Store.ListServers(context.Background())
		if err != nil {
			continue
		}
		for _, s := range servers {
			if !app.Runner.IsRunning(s.ID) {
				continue
			}
			if m := app.Runner.Metric(s.ID); m != nil {
				app.Bus.Publish("metric", map[string]any{"serverId": s.ID, "metric": m})
			}
		}
	}
}

// webAssets returns the embedded SPA filesystem, or nil if not built.
func webAssets() fs.FS {
	sub := web.Assets()
	if sub == nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}
