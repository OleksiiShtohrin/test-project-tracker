package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadValidConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.env")

	content := `
# Comment line
SERVER_PORT=9090
LOG_LEVEL=debug
REQUEST_TIMEOUT=3s
DATABASE_DRIVER=sqlite
DATABASE_URL=./data/test.db
`
	if err := os.WriteFile(cfgPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.ServerPort != 9090 {
		t.Errorf("ServerPort = %d, want 9090", cfg.ServerPort)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want debug", cfg.LogLevel)
	}
	if cfg.RequestTimeout != 3*time.Second {
		t.Errorf("RequestTimeout = %v, want 3s", cfg.RequestTimeout)
	}
	if cfg.Addr() != ":9090" {
		t.Errorf("Addr() = %q, want :9090", cfg.Addr())
	}
}

func TestLoadInvalidPort(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "bad.env")

	if err := os.WriteFile(cfgPath, []byte("SERVER_PORT=99999\n"), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	if _, err := Load(cfgPath); err == nil {
		t.Fatal("Load() expected error for invalid port, got nil")
	}
}

func TestLoadInvalidTimeout(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "bad.env")

	if err := os.WriteFile(cfgPath, []byte("REQUEST_TIMEOUT=-5s\n"), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	if _, err := Load(cfgPath); err == nil {
		t.Fatal("Load() expected error for invalid timeout, got nil")
	}
}

func TestLoadInvalidConfigs(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{name: "unknown key typo", content: "SERVER_POR=9090\n"},
		{name: "invalid log level", content: "LOG_LEVEL=verbose\n"},
		{name: "bad line format", content: "JUST_A_LINE_WITHOUT_EQUALS\n"},
		{name: "unsupported driver", content: "DATABASE_DRIVER=postgres\n"},
		{name: "empty database url", content: "DATABASE_URL=\n"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "bad.env")
			if err := os.WriteFile(cfgPath, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("write temp config: %v", err)
			}
			if _, err := Load(cfgPath); err == nil {
				t.Fatalf("Load() expected error for case %q, got nil", tc.name)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "does-not-exist.env")); err == nil {
		t.Fatal("Load() expected error for missing file, got nil")
	}
}
