package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/ALen-404/lyra-music/apps/api/internal/provider"
)

// Role selects what a process runs. A single-container self-host uses "all";
// larger deployments scale the worker independently.
type Role string

const (
	RoleAll    Role = "all"
	RoleAPI    Role = "api"
	RoleWorker Role = "worker"
)

type Config struct {
	Role        Role
	Addr        string
	DatabaseURL string
	CORSOrigins []string

	S3Endpoint  string
	S3Bucket    string
	S3AccessKey string
	S3SecretKey string
	S3UseSSL    bool
	S3PublicURL string // base URL browsers use to fetch objects

	ReplicateToken  string
	ReplicateModels []provider.ReplicateModel

	WorkerConcurrency int
	MaxAttempts       int
}

func Load() (*Config, error) {
	c := &Config{
		Role:              Role(env("LYRA_ROLE", "all")),
		Addr:              env("LYRA_ADDR", ":8080"),
		DatabaseURL:       env("DATABASE_URL", ""),
		CORSOrigins:       splitCSV(env("LYRA_CORS_ORIGINS", "http://localhost:3000")),
		S3Endpoint:        env("S3_ENDPOINT", "localhost:9000"),
		S3Bucket:          env("S3_BUCKET", "lyra"),
		S3AccessKey:       env("S3_ACCESS_KEY", ""),
		S3SecretKey:       env("S3_SECRET_KEY", ""),
		S3UseSSL:          envBool("S3_USE_SSL", false),
		S3PublicURL:       env("S3_PUBLIC_URL", "http://localhost:9000"),
		ReplicateToken:    env("REPLICATE_API_TOKEN", ""),
		WorkerConcurrency: envInt("LYRA_WORKER_CONCURRENCY", 4),
		MaxAttempts:       envInt("LYRA_MAX_ATTEMPTS", 3),
	}

	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	switch c.Role {
	case RoleAll, RoleAPI, RoleWorker:
	default:
		return nil, fmt.Errorf("LYRA_ROLE must be all, api, or worker (got %q)", c.Role)
	}

	// Optional catalog override so operators can add or re-pin Replicate models
	// without rebuilding the image.
	if raw := env("LYRA_REPLICATE_MODELS", ""); raw != "" {
		if err := json.Unmarshal([]byte(raw), &c.ReplicateModels); err != nil {
			return nil, fmt.Errorf("LYRA_REPLICATE_MODELS is not valid JSON: %w", err)
		}
	}

	return c, nil
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(env(k, "")); err == nil && v > 0 {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	if v, err := strconv.ParseBool(env(k, "")); err == nil {
		return v
	}
	return def
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
