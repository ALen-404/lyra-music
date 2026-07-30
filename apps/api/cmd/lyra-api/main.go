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

	"github.com/ALen-404/lyra-music/apps/api/internal/config"
	"github.com/ALen-404/lyra-music/apps/api/internal/events"
	"github.com/ALen-404/lyra-music/apps/api/internal/httpapi"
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
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// SIGINT/SIGTERM cancels this context, which unwinds the worker, the notify
	// listener, and the HTTP server in that order.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	boot, cancelBoot := context.WithTimeout(ctx, 30*time.Second)
	defer cancelBoot()

	st, err := store.Open(boot, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	if err := st.Migrate(boot); err != nil {
		return err
	}
	log.Info("database ready")

	blobs, err := storage.New(boot, cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey,
		cfg.S3Bucket, cfg.S3UseSSL)
	if err != nil {
		return err
	}
	log.Info("object storage ready", "bucket", cfg.S3Bucket)

	// Order matters: the frontend defaults to the first entry in the catalog, so
	// real providers come first and the offline mock is the fallback.
	registry := provider.NewRegistry(
		provider.NewReplicate(cfg.ReplicateToken, cfg.ReplicateModels),
		provider.NewMock(),
	)
	if cfg.ReplicateToken == "" {
		log.Warn("no hosted provider configured — only the offline mock is available; " +
			"set REPLICATE_API_TOKEN to generate real audio")
	}

	var wg sync.WaitGroup

	if cfg.Role == config.RoleAll || cfg.Role == config.RoleWorker {
		w := &worker.Worker{
			Store: st, Storage: blobs, Registry: registry, Log: log,
			Concurrency: cfg.WorkerConcurrency, MaxAttempts: cfg.MaxAttempts,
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

	api := &httpapi.API{
		Store: st, Storage: blobs, Registry: registry, Hub: hub,
		Log: log, Origins: cfg.CORSOrigins,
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
