package config

import (
	"strings"
	"testing"
	"time"
)

// The exposure guard is the loudest safety promise this project makes, and it
// spent a release turned off in the only deployment anybody runs — a hardcoded
// LYRA_ALLOW_UNAUTHENTICATED=true in docker-compose.yml, because the
// container's own listen address always looks public and the guard had no other
// signal. This table is that signal's contract.
func TestExposureGuard(t *testing.T) {
	cases := []struct {
		name      string
		env       map[string]string
		wantError bool
	}{
		{
			name: "loopback with no password is the default and is fine",
			env:  map[string]string{"LYRA_ADDR": "127.0.0.1:8080"},
		},
		{
			name:      "off loopback with no password is refused",
			env:       map[string]string{"LYRA_ADDR": "0.0.0.0:8080"},
			wantError: true,
		},
		{
			name: "off loopback with a password is fine",
			env: map[string]string{
				"LYRA_ADDR":            "0.0.0.0:8080",
				"LYRA_ACCESS_PASSWORD": "hunter2",
			},
		},
		{
			// The container case: the API must listen on every interface, so
			// only the published bind knows whether anyone outside can reach it.
			name: "a container published on loopback is fine despite listening everywhere",
			env: map[string]string{
				"LYRA_ADDR":            ":8080",
				"LYRA_PUBLISHED_BIND":  "127.0.0.1",
				"LYRA_ACCESS_PASSWORD": "",
			},
		},
		{
			name: "a container published on every interface with no password is refused",
			env: map[string]string{
				"LYRA_ADDR":           ":8080",
				"LYRA_PUBLISHED_BIND": "0.0.0.0",
			},
			wantError: true,
		},
		{
			name: "the published bind overrides a loopback listen address too",
			env: map[string]string{
				"LYRA_ADDR":           "127.0.0.1:8080",
				"LYRA_PUBLISHED_BIND": "0.0.0.0",
			},
			wantError: true,
		},
		{
			name: "an explicit override still works, for something else doing auth",
			env: map[string]string{
				"LYRA_ADDR":                  ":8080",
				"LYRA_PUBLISHED_BIND":        "0.0.0.0",
				"LYRA_ALLOW_UNAUTHENTICATED": "true",
			},
		},
		{
			// A strong Lyra password does not make the example database password
			// safe: publishing the API means the host is on the internet.
			name: "the example database password is refused even with a real password",
			env: map[string]string{
				"LYRA_ADDR":            ":8080",
				"LYRA_PUBLISHED_BIND":  "0.0.0.0",
				"LYRA_ACCESS_PASSWORD": "hunter2",
				"POSTGRES_PASSWORD":    "lyra",
			},
			wantError: true,
		},
		{
			name: "example S3 credentials are ignored when S3 is not the backend",
			env: map[string]string{
				"LYRA_ADDR":            ":8080",
				"LYRA_PUBLISHED_BIND":  "0.0.0.0",
				"LYRA_ACCESS_PASSWORD": "hunter2",
				"LYRA_STORAGE":         "fs",
				"S3_ACCESS_KEY":        "lyraminio",
			},
		},
		{
			name: "and refused when it is",
			env: map[string]string{
				"LYRA_ADDR":            ":8080",
				"LYRA_PUBLISHED_BIND":  "0.0.0.0",
				"LYRA_ACCESS_PASSWORD": "hunter2",
				"LYRA_STORAGE":         "s3",
				"S3_ENDPOINT":          "http://minio:9000",
				"S3_ACCESS_KEY":        "lyraminio",
			},
			wantError: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Cleared rather than merely set: t.Setenv restores on exit, and a
			// leftover from the developer's own shell would make this lie.
			for _, k := range []string{
				"LYRA_ADDR", "LYRA_PUBLISHED_BIND", "LYRA_ACCESS_PASSWORD",
				"LYRA_ALLOW_UNAUTHENTICATED", "LYRA_STORAGE", "S3_ENDPOINT",
				"S3_ACCESS_KEY", "S3_SECRET_KEY", "POSTGRES_PASSWORD",
			} {
				t.Setenv(k, "")
			}
			t.Setenv("DATABASE_URL", "postgres://lyra@localhost/lyra")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			_, err := Load()
			if tc.wantError && err == nil {
				t.Fatal("expected a refusal, got none")
			}
			if !tc.wantError && err != nil {
				t.Fatalf("expected to boot, got: %v", err)
			}
		})
	}
}

func TestLoopbackHost(t *testing.T) {
	for host, want := range map[string]bool{
		"127.0.0.1":      true,
		"127.0.0.1:8080": true,
		"localhost":      true,
		"::1":            true,
		"[::1]:8080":     true,
		"0.0.0.0":        false,
		"0.0.0.0:8080":   false,
		"192.168.1.10":   false,
		"":               false,
	} {
		if got := loopbackHost(host); got != want {
			t.Errorf("loopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

// A value that was set but does not parse used to behave exactly like one that
// was never set, and nothing logged the resolved configuration — so an operator
// who wrote LYRA_ALLOW_UNAUTHENTICATED=yes had a security control quietly not
// taking effect, with a clean boot as their only evidence either way.
func TestAnUnusableValueIsRefusedRatherThanIgnored(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"LYRA_WORKER_CONCURRENCY", "eight"},
		{"LYRA_WORKER_CONCURRENCY", "0"},
		{"LYRA_MAX_ATTEMPTS", "-1"},
		{"LYRA_ALLOW_UNAUTHENTICATED", "yes"},
		{"S3_USE_SSL", "sure"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://lyra@localhost/lyra")
			t.Setenv("LYRA_ADDR", "127.0.0.1:8080")
			t.Setenv(tc.key, tc.value)

			_, err := Load()
			if err == nil {
				t.Fatalf("%s=%q was accepted and silently ignored", tc.key, tc.value)
			}
			if !strings.Contains(err.Error(), tc.key) {
				t.Errorf("the refusal does not name the variable: %v", err)
			}
		})
	}
}

// And an unset variable is not a bad value.
func TestDefaultsStillApply(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://lyra@localhost/lyra")
	t.Setenv("LYRA_ADDR", "127.0.0.1:8080")
	c, err := Load()
	if err != nil {
		t.Fatalf("a config with nothing but a database url was refused: %v", err)
	}
	if c.WorkerConcurrency != 4 || c.MaxAttempts != 3 {
		t.Errorf("defaults did not apply: concurrency=%d attempts=%d",
			c.WorkerConcurrency, c.MaxAttempts)
	}
}

// Every duration must be usable. A zero is an already-expired context, and one
// unassigned field turned "give migrations more room" into a container that
// failed before its first statement and restarted every two seconds.
func TestEveryTimeoutIsNonZero(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://lyra@localhost/lyra")
	t.Setenv("LYRA_ADDR", "127.0.0.1:8080")

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]time.Duration{
		"JobTimeout":       c.JobTimeout,
		"MigrationTimeout": c.MigrationTimeout,
	} {
		if d <= 0 {
			t.Errorf("%s is %v — a zero duration is an expired context, not an absent limit", name, d)
		}
	}
}
