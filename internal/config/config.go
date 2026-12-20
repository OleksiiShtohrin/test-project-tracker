package config

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime settings loaded from the server configuration file.
type Config struct {
	ServerPort     int
	LogLevel       slog.Level
	RequestTimeout time.Duration
	DatabaseDriver string
	DatabaseURL    string
}

// Addr returns the TCP listen address in ":port" format.
func (c Config) Addr() string {
	return fmt.Sprintf(":%d", c.ServerPort)
}

// Load reads and validates server configuration from a KEY=VALUE file.
func Load(path string) (Config, error) {
	if strings.TrimSpace(path) == "" {
		return Config{}, errors.New("config path is required")
	}

	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open config file: %w", err)
	}
	defer f.Close()

	// Start with sensible defaults matching the specification.
	cfg := Config{
		ServerPort:     8080,
		LogLevel:       slog.LevelInfo,
		RequestTimeout: 5 * time.Second,
		DatabaseDriver: "sqlite",
		DatabaseURL:    "./data/users.db",
	}

	scanner := bufio.NewScanner(f)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, val, ok := strings.Cut(line, "=")
		if !ok {
			return Config{}, fmt.Errorf("config line %d: expected KEY=VALUE format", lineNum)
		}

		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)

		switch key {
		case "SERVER_PORT":
			port, err := strconv.Atoi(val)
			if err != nil || port < 1 || port > 65535 {
				return Config{}, fmt.Errorf("config line %d: invalid SERVER_PORT", lineNum)
			}
			cfg.ServerPort = port
		case "LOG_LEVEL":
			lvl, err := parseLogLevel(val)
			if err != nil {
				return Config{}, fmt.Errorf("config line %d: %w", lineNum, err)
			}
			cfg.LogLevel = lvl
		case "REQUEST_TIMEOUT":
			d, err := time.ParseDuration(val)
			if err != nil || d <= 0 {
				return Config{}, fmt.Errorf("config line %d: invalid REQUEST_TIMEOUT", lineNum)
			}
			cfg.RequestTimeout = d
		case "DATABASE_DRIVER":
			if val == "" {
				return Config{}, fmt.Errorf("config line %d: DATABASE_DRIVER cannot be empty", lineNum)
			}
			cfg.DatabaseDriver = val
		case "DATABASE_URL":
			if val == "" {
				return Config{}, fmt.Errorf("config line %d: DATABASE_URL cannot be empty", lineNum)
			}
			cfg.DatabaseURL = val
		default:
			return Config{}, fmt.Errorf("config line %d: unknown key %q", lineNum, key)
		}
	}

	if err := scanner.Err(); err != nil {
		return Config{}, fmt.Errorf("read config file: %w", err)
	}

	if cfg.DatabaseDriver != "sqlite" {
		return Config{}, fmt.Errorf("unsupported DATABASE_DRIVER: %s (only sqlite is supported)", cfg.DatabaseDriver)
	}

	return cfg, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("invalid LOG_LEVEL %q (allowed: debug, info, warn, error)", raw)
	}
}
