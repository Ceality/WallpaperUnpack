package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	defaultMaxUpload    = int64(2 << 30)
	defaultMaxExtracted = int64(8 << 30)
)

type Config struct {
	ListenAddr        string
	DataDir           string
	MaxUploadBytes    int64
	MaxExtractedBytes int64
	MaxEntries        int
	Workers           int
	QueueSize         int
	JobTTL            time.Duration
	TrustProxy        bool
}

func Load() (Config, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		ListenAddr:        envString("LISTEN_ADDR", ":3178"),
		DataDir:           envString("DATA_DIR", filepath.Join(cwd, "data")),
		MaxUploadBytes:    defaultMaxUpload,
		MaxExtractedBytes: defaultMaxExtracted,
		MaxEntries:        100_000,
		Workers:           2,
		QueueSize:         20,
		JobTTL:            time.Hour,
	}

	if cfg.MaxUploadBytes, err = envInt64("MAX_UPLOAD_BYTES", cfg.MaxUploadBytes); err != nil {
		return Config{}, err
	}
	if cfg.MaxExtractedBytes, err = envInt64("MAX_EXTRACTED_BYTES", cfg.MaxExtractedBytes); err != nil {
		return Config{}, err
	}
	if cfg.MaxEntries, err = envInt("MAX_ENTRIES", cfg.MaxEntries); err != nil {
		return Config{}, err
	}
	if cfg.Workers, err = envInt("WORKERS", cfg.Workers); err != nil {
		return Config{}, err
	}
	if cfg.QueueSize, err = envInt("QUEUE_SIZE", cfg.QueueSize); err != nil {
		return Config{}, err
	}
	if cfg.JobTTL, err = envDuration("JOB_TTL", cfg.JobTTL); err != nil {
		return Config{}, err
	}
	if cfg.TrustProxy, err = envBool("TRUST_PROXY", false); err != nil {
		return Config{}, err
	}

	if cfg.Workers < 1 || cfg.QueueSize < 1 || cfg.MaxEntries < 1 || cfg.MaxUploadBytes < 1 || cfg.MaxExtractedBytes < 1 || cfg.JobTTL <= 0 {
		return Config{}, fmt.Errorf("numeric limits must be positive")
	}
	cfg.DataDir, err = filepath.Abs(cfg.DataDir)
	return cfg, err
}

func envString(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt64(key string, fallback int64) (int64, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}

func envInt(key string, fallback int) (int, error) {
	n, err := envInt64(key, int64(fallback))
	return int(n), err
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}

func envBool(key string, fallback bool) (bool, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s: %w", key, err)
	}
	return b, nil
}
