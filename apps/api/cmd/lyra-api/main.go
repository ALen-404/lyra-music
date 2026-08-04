// Command lyra-api is Lyra's control plane: REST API, job queue, and object
// storage glue. One binary runs the API, the worker, or both (LYRA_ROLE), so a
// single-box self-host is one container and a scaled deployment is the same
// image with a different env var.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/ALen-404/lyra-music/apps/api/internal/build"
	"github.com/ALen-404/lyra-music/apps/api/internal/config"
	"github.com/ALen-404/lyra-music/apps/api/internal/events"
	"github.com/ALen-404/lyra-music/apps/api/internal/httpapi"
	"github.com/ALen-404/lyra-music/apps/api/internal/presets"
	"github.com/ALen-404/lyra-music/apps/api/internal/provider"
	"github.com/ALen-404/lyra-music/apps/api/internal/storage"
	"github.com/ALen-404/lyra-music/apps/api/internal/store"
	"github.com/ALen-404/lyra-music/apps/api/internal/worker"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	log.Info("lyra starting", "version", build.String())

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// SIGINT/SIGTERM cancels this context, which unwinds the worker, the notify
	// listener, and the HTTP server in that order.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Thirty seconds is a connect timeout, which is what a boot deadline is for.
	boot, cancelBoot := context.WithTimeout(ctx, 30*time.Second)
	defer cancelBoot()

	st, err := store.Open(boot, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	st.SetLogger(log)

	// Migrations get their own, generous, budget. They used to share the boot
	// deadline, so a migration that indexed a large table — which is what every
	// migration in this repo so far has done to a small one — expired, rolled
	// back, exited 1, and `restart: unless-stopped` retried the same doomed
	// work forever. The operator saw a container restarting every thirty
	// seconds with an error naming the timeout rather than the cause.
	// max(…, 1 minute): a zero duration is an already-expired context, so one
	// unassigned field turns "give migrations more room" into a boot loop that
	// fails before the first statement. It did, exactly once.
	migrate, cancelMigrate := context.WithTimeout(ctx, max(cfg.MigrationTimeout, time.Minute))
	defer cancelMigrate()
	if err := st.Migrate(migrate); err != nil {
		return err
	}
	log.Info("database ready")

	blobs, err := openStorage(boot, cfg)
	if err != nil {
		return err
	}
	log.Info("storage ready", "backend", blobs.Describe())

	// Order matters: the frontend defaults to the first entry in the catalog, so
	// real providers come first and the offline mock is the fallback.
	// Order matters: the frontend defaults to the first entry in the catalogue.
	// Local first — it is free and private, so when it is available it should
	// be what a user lands on.
	registry := provider.NewRegistry(
		provider.NewACEStep(cfg.ACEStepURL, cfg.ACEStepToken, cfg.ACEStepTasks),
		provider.NewReplicate(cfg.ReplicateToken, cfg.ReplicateModels),
		provider.NewMock(),
	)
	if cfg.ReplicateToken == "" && cfg.ACEStepURL == "" {
		log.Warn("no real provider configured — only the offline mock is available; " +
			"set REPLICATE_API_TOKEN for hosted models, or LYRA_ACESTEP_URL for a local one")
	}
	if cfg.ACEStepURL != "" {
		log.Info("local provider configured",
			"acestep", cfg.ACEStepURL, "tasks", cfg.ACEStepTasks)
	}

	var wg sync.WaitGroup

	if cfg.Role == config.RoleAll || cfg.Role == config.RoleWorker {
		w := &worker.Worker{
			Store: st, Storage: blobs, Registry: registry, Log: log,
			Concurrency: cfg.WorkerConcurrency, MaxAttempts: cfg.MaxAttempts,
			JobTimeout: cfg.JobTimeout,
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.Run(ctx)
		}()
	}

	if cfg.Role == config.RoleWorker {
		wg.Wait()
		return nil
	}

	hub := events.NewHub()
	wg.Add(1)
	go func() {
		defer wg.Done()
		hub.Listen(ctx, st.Pool, log)
	}()

	// A malformed preset is reported and skipped, never fatal: one bad
	// contribution must not stop the API from booting.
	starters, problems := presets.Load(cfg.PresetsDir)
	for _, p := range problems {
		log.Warn("skipping preset", "err", p)
	}
	log.Info("presets loaded", "count", len(starters), "dir", cfg.PresetsDir)

	palette, styleProblems := presets.LoadStyles(cfg.StylesDir)
	for _, err := range styleProblems {
		log.Warn("style file skipped", "err", err)
	}
	log.Info("styles loaded", "groups", len(palette), "dir", cfg.StylesDir)

	api := &httpapi.API{
		Store: st, Storage: blobs, Registry: registry, Hub: hub,
		Log: log, Origins: cfg.CORSOrigins, AccessPassword: cfg.AccessPassword,
		Presets: starters,
		Styles:  palette,
	}
	if cfg.AccessPassword == "" && cfg.Loopback() {
		log.Info("no access password set; listening on loopback only")
	}
	srv := &http.Server{
		Addr:    cfg.Addr,
		Handler: api.Router(),
		// No WriteTimeout: SSE connections are long-lived by design.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Error("graceful shutdown failed", "err", err)
		}
	}()

	log.Info("api listening", "addr", cfg.Addr, "role", string(cfg.Role))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	wg.Wait()
	log.Info("shutdown complete")
	return nil
}

// openStorage builds the configured backend. Filesystem is the default because
// it needs nothing installed; S3 is for deployments that have outgrown a disk.
func openStorage(ctx context.Context, cfg *config.Config) (storage.Backend, error) {
	if cfg.Storage == config.StorageS3 {
		return storage.NewS3(ctx, storage.S3Config{
			Endpoint:  cfg.S3Endpoint,
			AccessKey: cfg.S3AccessKey,
			SecretKey: cfg.S3SecretKey,
			Bucket:    cfg.S3Bucket,
			UseSSL:    cfg.S3UseSSL,
		})
	}
	return storage.NewFS(cfg.DataDir)
}
