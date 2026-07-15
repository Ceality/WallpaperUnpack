package jobs

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"wallpaperunpack/internal/config"
	"wallpaperunpack/internal/pkgformat"
)

type Status string

const (
	StatusUploading Status = "uploading"
	StatusQueued    Status = "queued"
	StatusUnpacking Status = "unpacking"
	StatusPackaging Status = "packaging"
	StatusReady     Status = "ready"
	StatusFailed    Status = "failed"
	StatusExpired   Status = "expired"
)

var (
	ErrQueueFull  = errors.New("server queue is full")
	ErrNotFound   = errors.New("job not found")
	ErrDownloaded = errors.New("download already claimed")
)

type Snapshot struct {
	ID                string    `json:"id"`
	Status            Status    `json:"status"`
	Progress          int       `json:"progress"`
	FilesDone         int       `json:"filesDone"`
	FilesTotal        int       `json:"filesTotal"`
	BytesDone         int64     `json:"bytesDone"`
	BytesTotal        int64     `json:"bytesTotal"`
	TexturesConverted int       `json:"texturesConverted"`
	TexturesPreserved int       `json:"texturesPreserved"`
	Error             string    `json:"error,omitempty"`
	OriginalName      string    `json:"originalName"`
	CreatedAt         time.Time `json:"createdAt"`
	ExpiresAt         time.Time `json:"expiresAt"`
	StatusURL         string    `json:"statusUrl"`
	DownloadURL       string    `json:"downloadUrl"`
}

type Job struct {
	Snapshot
	IP              string
	Dir             string
	InputPath       string
	ZIPPath         string
	terminal        bool
	downloadClaimed bool
}

type Manager struct {
	cfg   config.Config
	mu    sync.RWMutex
	jobs  map[string]*Job
	queue chan *Job
	slots chan struct{}
}

func NewManager(cfg config.Config) (*Manager, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "job-") {
			_ = os.RemoveAll(filepath.Join(cfg.DataDir, entry.Name()))
		}
	}
	return &Manager{
		cfg: cfg, jobs: make(map[string]*Job),
		queue: make(chan *Job, cfg.QueueSize), slots: make(chan struct{}, cfg.QueueSize+cfg.Workers),
	}, nil
}

func (m *Manager) Start(ctx context.Context) {
	for i := 0; i < m.cfg.Workers; i++ {
		go m.worker(ctx)
	}
	go m.cleanupLoop(ctx)
}

func (m *Manager) Reserve(ip, originalName string) (*Job, error) {
	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case m.slots <- struct{}{}:
	default:
		return nil, ErrQueueFull
	}
	id, err := randomID()
	if err != nil {
		<-m.slots
		return nil, err
	}
	dir := filepath.Join(m.cfg.DataDir, "job-"+id)
	if err := os.Mkdir(dir, 0o700); err != nil {
		<-m.slots
		return nil, err
	}
	snapshot := Snapshot{ID: id, Status: StatusUploading, OriginalName: originalName, CreatedAt: now, ExpiresAt: now.Add(m.cfg.JobTTL), StatusURL: "/api/jobs/" + id, DownloadURL: "/api/jobs/" + id + "/download"}
	job := &Job{
		Snapshot:  snapshot,
		IP:        ip,
		Dir:       dir,
		InputPath: filepath.Join(dir, "input.pkg"),
		ZIPPath:   filepath.Join(dir, snapshot.ZIPName()),
	}
	m.jobs[id] = job
	return cloneJob(job), nil
}

func (m *Manager) Enqueue(id string) error {
	m.mu.Lock()
	job, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	job.Status = StatusQueued
	m.mu.Unlock()
	m.queue <- job
	return nil
}

func (m *Manager) FailUpload(id, message string) {
	m.finish(id, StatusFailed, message)
}

func (m *Manager) Get(id string) (Snapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	job, ok := m.jobs[id]
	if !ok {
		return Snapshot{}, ErrNotFound
	}
	return job.Snapshot, nil
}

func (m *Manager) ClaimDownload(id string) (Snapshot, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[id]
	if !ok {
		return Snapshot{}, "", ErrNotFound
	}
	if job.downloadClaimed {
		return Snapshot{}, "", ErrDownloaded
	}
	if job.Status != StatusReady {
		return job.Snapshot, "", nil
	}
	job.downloadClaimed = true
	return job.Snapshot, job.ZIPPath, nil
}

func (m *Manager) ReleaseDownload(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if job := m.jobs[id]; job != nil {
		job.downloadClaimed = false
	}
}

func (m *Manager) ConsumeDownload(id string) {
	m.mu.Lock()
	job := m.jobs[id]
	if job != nil {
		delete(m.jobs, id)
	}
	m.mu.Unlock()
	if job != nil {
		_ = os.RemoveAll(job.Dir)
	}
}

func (m *Manager) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-m.queue:
			m.process(job)
		}
	}
}

func (m *Manager) process(job *Job) {
	m.update(job.ID, func(j *Job) { j.Status = StatusUnpacking; j.Progress = 5 })
	input, err := os.Open(job.InputPath)
	if err != nil {
		m.finish(job.ID, StatusFailed, "无法读取上传文件")
		return
	}
	defer input.Close()
	pkg, err := pkgformat.Parse(input, pkgformat.Limits{MaxEntries: m.cfg.MaxEntries, MaxExtractedBytes: m.cfg.MaxExtractedBytes})
	if err != nil {
		slog.Warn("package rejected", "job", shortID(job.ID), "error", err)
		m.finish(job.ID, StatusFailed, "PKG 文件无效或不受支持")
		return
	}
	m.update(job.ID, func(j *Job) {
		j.Status = StatusPackaging
		j.Progress = 10
		j.FilesTotal = len(pkg.Entries)
		j.BytesTotal = pkg.TotalSize
	})
	stats, err := pkgformat.WriteZIP(input, job.ZIPPath, pkg, func(files int, bytes int64) {
		progress := 100
		if pkg.TotalSize > 0 {
			progress = 10 + int(bytes*90/pkg.TotalSize)
		}
		m.update(job.ID, func(j *Job) { j.FilesDone = files; j.BytesDone = bytes; j.Progress = min(progress, 99) })
	})
	if err != nil {
		slog.Error("zip creation failed", "job", shortID(job.ID), "error", err)
		m.finish(job.ID, StatusFailed, "生成 ZIP 失败")
		return
	}
	m.update(job.ID, func(j *Job) {
		j.TexturesConverted = stats.Converted
		j.TexturesPreserved = stats.Preserved
	})
	_ = os.Remove(job.InputPath)
	m.finish(job.ID, StatusReady, "")
}

func (m *Manager) update(id string, fn func(*Job)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if job := m.jobs[id]; job != nil && !job.terminal {
		fn(job)
	}
}

func (m *Manager) finish(id string, status Status, message string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job := m.jobs[id]
	if job == nil || job.terminal {
		return
	}
	job.Status = status
	job.Error = message
	job.terminal = true
	job.ExpiresAt = time.Now().UTC().Add(m.cfg.JobTTL)
	if status == StatusReady {
		job.Progress = 100
	} else {
		_ = os.Remove(job.InputPath)
		_ = os.Remove(job.ZIPPath)
	}
	<-m.slots
}

func (m *Manager) cleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			m.cleanup(now.UTC())
		}
	}
}

func (m *Manager) cleanup(now time.Time) {
	var dirs []string
	m.mu.Lock()
	for id, job := range m.jobs {
		if job.terminal && !job.ExpiresAt.After(now) {
			job.Status = StatusExpired
			dirs = append(dirs, job.Dir)
			delete(m.jobs, id)
		}
	}
	m.mu.Unlock()
	for _, dir := range dirs {
		_ = os.RemoveAll(dir)
	}
}

func (m *Manager) Healthy() error {
	file, err := os.CreateTemp(m.cfg.DataDir, ".health-*")
	if err != nil {
		return err
	}
	name := file.Name()
	_ = file.Close()
	return os.Remove(name)
}

func randomID() (string, error) {
	data := make([]byte, 24)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func cloneJob(job *Job) *Job {
	copy := *job
	return &copy
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func (s Snapshot) ZIPName() string {
	timestamp := s.CreatedAt.UTC().Format("20060102150405")
	milliseconds := s.CreatedAt.Nanosecond() / int(time.Millisecond)
	return fmt.Sprintf("%s%03d.zip", timestamp, milliseconds)
}
