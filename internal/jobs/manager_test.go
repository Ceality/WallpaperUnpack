package jobs

import (
	"errors"
	"testing"
	"time"

	"wallpaperunpack/internal/config"
)

func TestManagerEnforcesQueueLimit(t *testing.T) {
	m, err := NewManager(config.Config{DataDir: t.TempDir(), MaxExtractedBytes: 1024, MaxEntries: 10, Workers: 1, QueueSize: 1, JobTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	first, err := m.Reserve("10.0.0.1", "one.pkg")
	if err != nil {
		t.Fatal(err)
	}
	// With concurrent jobs allowed, a second job from 10.0.0.1 should succeed if queue space is available.
	second, err := m.Reserve("10.0.0.1", "again.pkg")
	if err != nil {
		t.Fatal(err)
	}
	// Slots capacity is cfg.QueueSize + cfg.Workers = 2.
	// Since 2 slots are reserved (first, second), reserving a third job should fail with ErrQueueFull.
	if _, err := m.Reserve("10.0.0.2", "three.pkg"); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("got %v, want ErrQueueFull", err)
	}
	m.FailUpload(first.ID, "test")
	m.FailUpload(second.ID, "test")
}

func TestZIPNameUsesNumericTimestampOnly(t *testing.T) {
	snapshot := Snapshot{CreatedAt: time.Date(2026, 7, 14, 12, 34, 56, 123_000_000, time.UTC)}
	if got, want := snapshot.ZIPName(), "20260714123456123.zip"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
