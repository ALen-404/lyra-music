package config

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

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

// StorageKind selects a storage backend.
type StorageKind string

const (
	StorageFS StorageKind = "fs"
	StorageS3 StorageKind = "s3"
)

// exampleSecrets are the literals shipped in .env.example. Booting with one of
// them on a publicly reachable bind is the configuration that gets an API token
// spent by strangers, so it is refused rather than warned about.
var exampleSecrets = map[string]string{
	"POSTGRES_PASSWORD": "lyra",
	"S3_ACCESS_KEY":     "lyraminio",
	"S3_SECRET_KEY":     "lyraminio",
}

type Config struct {
	Role Role
	Addr string

	// PublishedBind is the host-side address this API was published on, when
	// something in front of the process knows better than Addr does.
	//
	// Inside a container the API must listen on every interface, so Addr is
	// always ":8080" and says nothing about who can reach it — the Compose port
	// binding does. Without this, the exposure guard below is either always
	// tripped (and has to be disabled with a blanket override, which is how it
	// came to be off in every shipped stack) or always silent. Empty means Addr
	// is the truth, which is the case when the binary runs on a host.
	PublishedBind string

	DatabaseURL string
	CORSOrigins []string

	// AccessPassword, when set, gates every /api route behind a shared secret.
	// Empty means no authentication, which is only safe on a loopback bind.
	AccessPassword string

	// AllowUnauthenticated waives the refusal below, for the real case of
	// something in front already handling authentication.
	//
	// Read here rather than inside checkExposure so it is validated like every
	// other variable: it used to be the one env read outside Load, which meant
	// writing "yes" instead of "true" disabled a security control silently.
	AllowUnauthenticated bool

	Storage StorageKind
	DataDir string

	// PresetsDir holds the starting points loaded at runtime. Missing is fine.
	PresetsDir string
	// StylesDir holds the clickable prompt vocabulary. Missing is fine — the
	// prompt field still takes anything a person can type.
	StylesDir string

	S3Endpoint  string
	S3Bucket    string
	S3AccessKey string
	S3SecretKey string
	S3UseSSL    bool

	ReplicateToken  string
	ReplicateModels []provider.ReplicateModel

	// ACEStepURL points at a local ACE-Step server's REST API. Empty disables
	// the provider. On macOS it must be a host address: Docker cannot pass
	// through the Apple GPU, so a containerised server silently runs on CPU.
	ACEStepURL   string
	ACEStepToken string
	// ACEStepTasks are the verbs the operator has confirmed their server can
	// perform. Empty means generate-only, which is the safe default: a verb we
	// have not confirmed would render as a button that cannot work.
	ACEStepTasks []provider.Task

	WorkerConcurrency int
	MaxAttempts       int

	// JobTimeout bounds one generation. A local model on CPU can legitimately
	// take many minutes, so this is generous; its job is to stop a provider
	// that accepted a task and then went quiet from owning a worker slot
	// forever.
	JobTimeout time.Duration

	// MigrationTimeout bounds schema migrations. Generous, because an index over
	// a year of takes is slow and being killed halfway is worse than waiting.
	MigrationTimeout time.Duration
}

func Load() (*Config, error) {
	c := &Config{
		Role:                 Role(env("LYRA_ROLE", "all")),
		Addr:                 env("LYRA_ADDR", "127.0.0.1:8080"),
		PublishedBind:        env("LYRA_PUBLISHED_BIND", ""),
		DatabaseURL:          env("DATABASE_URL", ""),
		CORSOrigins:          splitCSV(env("LYRA_CORS_ORIGINS", "http://localhost:3000")),
		AccessPassword:       env("LYRA_ACCESS_PASSWORD", ""),
		AllowUnauthenticated: envBool("LYRA_ALLOW_UNAUTHENTICATED", false),
		Storage:              StorageKind(env("LYRA_STORAGE", string(StorageFS))),
		DataDir:              env("LYRA_DATA_DIR", "./data/audio"),
		PresetsDir:           env("LYRA_PRESETS_DIR", "./presets"),
		StylesDir:            env("LYRA_STYLES_DIR", "./styles"),
		S3Endpoint:           env("S3_ENDPOINT", ""),
		S3Bucket:             env("S3_BUCKET", "lyra"),
		S3AccessKey:          env("S3_ACCESS_KEY", ""),
		S3SecretKey:          env("S3_SECRET_KEY", ""),
		S3UseSSL:             envBool("S3_USE_SSL", false),
		ReplicateToken:       env("REPLICATE_API_TOKEN", ""),
		ACEStepURL:           strings.TrimSuffix(env("LYRA_ACESTEP_URL", ""), "/"),
		ACEStepToken:         env("ACESTEP_API_KEY", ""),
		ACEStepTasks:         parseTasks(env("LYRA_ACESTEP_TASKS", "")),
		WorkerConcurrency:    envInt("LYRA_WORKER_CONCURRENCY", 4),
		MaxAttempts:          envInt("LYRA_MAX_ATTEMPTS", 3),
		JobTimeout:           time.Duration(envInt("LYRA_JOB_TIMEOUT_MINUTES", 60)) * time.Minute,
		MigrationTimeout:     time.Duration(envInt("LYRA_MIGRATION_TIMEOUT_MINUTES", 30)) * time.Minute,
	}

	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	switch c.Role {
	case RoleAll, RoleAPI, RoleWorker:
	default:
		return nil, fmt.Errorf("LYRA_ROLE must be all, api, or worker (got %q)", c.Role)
	}
	switch c.Storage {
	case StorageFS:
	case StorageS3:
		if c.S3Endpoint == "" {
			return nil, fmt.Errorf("S3_ENDPOINT is required when LYRA_STORAGE=s3")
		}
	default:
		return nil, fmt.Errorf("LYRA_STORAGE must be fs or s3 (got %q)", c.Storage)
	}

	// Optional catalogue override so operators can add or re-pin Replicate
	// models without rebuilding the image.
	if raw := env("LYRA_REPLICATE_MODELS", ""); raw != "" {
		if err := json.Unmarshal([]byte(raw), &c.ReplicateModels); err != nil {
			return nil, fmt.Errorf("LYRA_REPLICATE_MODELS is not valid JSON: %w", err)
		}
	}

	// Before the exposure guard: a typo in the override must not be reported as
	// the refusal it was meant to waive.
	if len(badValues) > 0 {
		problems := badValues
		badValues = nil
		return nil, fmt.Errorf("refusing to start: %s", strings.Join(problems, "; "))
	}
	if err := c.checkExposure(); err != nil {
		return nil, err
	}
	return c, nil
}

// Loopback reports whether this API is reachable only from the machine it runs
// on.
//
// PublishedBind wins when it is set, because a containerised API always listens
// on every interface and the only thing that decides real exposure is the
// host-side port binding.
func (c *Config) Loopback() bool {
	if c.PublishedBind != "" {
		return loopbackHost(c.PublishedBind)
	}
	host, _, err := net.SplitHostPort(c.Addr)
	if err != nil {
		// A bare ":8080" means every interface.
		return false
	}
	return loopbackHost(host)
}

func loopbackHost(host string) bool {
	// A published bind may be a bare address rather than host:port.
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// checkExposure refuses the combinations that hand a stranger the operator's
// provider bill.
//
// The API holds REPLICATE_API_TOKEN, and anyone who can reach POST
// /api/generations can spend it without ever seeing it. On loopback that is a
// non-issue. Off loopback it needs either a password or a deliberate override,
// and it must never run on shipped example credentials.
func (c *Config) checkExposure() error {
	if c.Loopback() {
		return nil
	}

	if c.AccessPassword == "" && !c.AllowUnauthenticated {
		return fmt.Errorf(
			"refusing to start: %s is reachable from outside this machine and "+
				"LYRA_ACCESS_PASSWORD is not set. The API holds your provider token "+
				"and anyone who can reach it can spend your money. Set "+
				"LYRA_ACCESS_PASSWORD, bind to 127.0.0.1, or set "+
				"LYRA_ALLOW_UNAUTHENTICATED=true if something else in front of this "+
				"already handles authentication", c.reachableAt())
	}

	for name, example := range exampleSecrets {
		// S3 credentials are only a secret when S3 is the backend. Refusing over
		// an unused variable would be a boot failure nobody can act on.
		if strings.HasPrefix(name, "S3_") && c.Storage != StorageS3 {
			continue
		}
		if os.Getenv(name) == example {
			return fmt.Errorf(
				"refusing to start: %s is still the example value from .env.example "+
					"while %s is reachable from outside this machine. "+
					"Change it, or bind to 127.0.0.1", name, c.reachableAt())
		}
	}

	return nil
}

// reachableAt names the address the operator can act on, which is the published
// one when there is one — telling a container operator that ":8080" is exposed
// sends them looking at the wrong file.
func (c *Config) reachableAt() string {
	if c.PublishedBind != "" {
		return c.PublishedBind + " (LYRA_PUBLISHED_BIND)"
	}
	return c.Addr
}

// parseTasks reads a comma-separated capability list, ignoring anything it does
// not recognise rather than refusing to boot over a typo in an optional field.
func parseTasks(raw string) []provider.Task {
	var out []provider.Task
	for _, part := range splitCSV(raw) {
		t := provider.Task(strings.ToLower(part))
		if t.Valid() && t.ActsOnAudio() {
			out = append(out, t)
		}
	}
	return out
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

// badValues collects variables that were set to something unusable, so Load can
// refuse with all of them named at once rather than one restart at a time.
//
// Silently falling back to the default meant a value that was set behaved
// exactly like one that was never set: LYRA_WORKER_CONCURRENCY=eight merely
// confused, but LYRA_ALLOW_UNAUTHENTICATED=yes is a security control quietly
// not taking effect, and the operator's only evidence either way was that the
// service started — which it did regardless.
var badValues []string

func envInt(k string, def int) int {
	raw := env(k, "")
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		badValues = append(badValues, fmt.Sprintf("%s=%q is not a positive whole number", k, raw))
		return def
	}
	return v
}

func envBool(k string, def bool) bool {
	raw := env(k, "")
	if raw == "" {
		return def
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		badValues = append(badValues, fmt.Sprintf("%s=%q is not true or false", k, raw))
		return def
	}
	return v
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
