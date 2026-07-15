package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"wallpaperunpack/internal/config"
	"wallpaperunpack/internal/jobs"
)

type server struct {
	cfg    config.Config
	jobs   *jobs.Manager
	assets fs.FS
}

func Run(ctx context.Context, cfg config.Config, assets fs.FS) error {
	manager, err := jobs.NewManager(cfg)
	if err != nil {
		return fmt.Errorf("initialize job manager: %w", err)
	}
	manager.Start(ctx)
	s := &server{cfg: cfg, jobs: manager, assets: assets}
	httpServer := &http.Server{
		Addr: cfg.ListenAddr, Handler: s.routes(),
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		ReadTimeout: 15 * time.Minute, WriteTimeout: 15 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()
	slog.Info("Wallpaper Unpack listening", "address", cfg.ListenAddr)
	err = httpServer.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/healthz", s.health)
	mux.HandleFunc("POST /api/jobs", s.createJob)
	mux.HandleFunc("GET /api/jobs/{id}", s.getJob)
	mux.HandleFunc("GET /api/jobs/{id}/download", s.download)
	mux.HandleFunc("GET /", s.frontend)
	return securityHeaders(mux)
}

func (s *server) createJob(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > s.cfg.MaxUploadBytes+(1<<20) {
		writeError(w, http.StatusRequestEntityTooLarge, "文件超过上传上限")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "请求必须使用 multipart/form-data")
		return
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "无法读取上传内容")
			return
		}
		if part.FormName() != "file" || part.FileName() == "" {
			_ = part.Close()
			continue
		}
		filename := path.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))
		if !strings.EqualFold(filepath.Ext(filename), ".pkg") {
			_ = part.Close()
			writeError(w, http.StatusBadRequest, "仅支持 .pkg 文件")
			return
		}
		job, err := s.jobs.Reserve(clientIP(r, s.cfg.TrustProxy), filename)
		if err != nil {
			_ = part.Close()
			switch {
			case errors.Is(err, jobs.ErrQueueFull):
				writeError(w, http.StatusServiceUnavailable, "服务器任务队列已满")
			default:
				writeError(w, http.StatusInternalServerError, "无法创建任务")
			}
			return
		}
		output, err := os.OpenFile(job.InputPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = part.Close()
			s.jobs.FailUpload(job.ID, "无法保存上传文件")
			writeError(w, http.StatusInternalServerError, "无法保存上传文件")
			return
		}
		written, copyErr := io.Copy(output, io.LimitReader(part, s.cfg.MaxUploadBytes+1))
		closeErr := output.Close()
		_ = part.Close()
		if copyErr != nil || closeErr != nil || written > s.cfg.MaxUploadBytes {
			s.jobs.FailUpload(job.ID, "文件超过上传上限或上传中断")
			writeError(w, http.StatusRequestEntityTooLarge, "文件超过上传上限或上传中断")
			return
		}
		if err := s.jobs.Enqueue(job.ID); err != nil {
			s.jobs.FailUpload(job.ID, "无法进入任务队列")
			writeError(w, http.StatusInternalServerError, "无法进入任务队列")
			return
		}
		snapshot, _ := s.jobs.Get(job.ID)
		if r.URL.Query().Get("type") == "json" {
			s.writeJobJSON(w, r, snapshot)
		} else {
			writeJSON(w, http.StatusAccepted, snapshot)
		}
		return
	}
	writeError(w, http.StatusBadRequest, "缺少 file 上传字段")
}

func (s *server) getJob(w http.ResponseWriter, r *http.Request) {
	snapshot, err := s.jobs.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "任务不存在或已过期")
		return
	}
	if r.URL.Query().Get("type") == "json" {
		s.writeJobJSON(w, r, snapshot)
	} else {
		writeJSON(w, http.StatusOK, snapshot)
	}
}

func (s *server) download(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.URL.Query().Get("type") == "json" {
		snapshot, err := s.jobs.Get(id)
		if err != nil {
			writeError(w, http.StatusNotFound, "任务不存在或已过期")
			return
		}
		s.writeJobJSON(w, r, snapshot)
		return
	}
	snapshot, filename, err := s.jobs.ClaimDownload(id)
	if err != nil {
		if errors.Is(err, jobs.ErrDownloaded) {
			writeError(w, http.StatusGone, "文件已下载或已被删除")
			return
		}
		writeError(w, http.StatusNotFound, "任务不存在或已过期")
		return
	}
	if snapshot.Status != jobs.StatusReady {
		writeError(w, http.StatusConflict, "ZIP 尚未生成完成")
		return
	}
	if err := func() error {
		file, err := os.Open(filename)
		if err != nil {
			return err
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": snapshot.ZIPName()}))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, snapshot.ZIPName(), stat.ModTime(), file)
		return nil
	}(); err != nil {
		s.jobs.ReleaseDownload(id)
		if os.IsNotExist(err) {
			writeError(w, http.StatusGone, "下载文件已不存在")
		} else {
			writeError(w, http.StatusInternalServerError, "无法读取下载文件")
		}
		return
	}
	s.jobs.ConsumeDownload(id)
}

func (s *server) health(w http.ResponseWriter, _ *http.Request) {
	if err := s.jobs.Healthy(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "临时目录不可写")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) frontend(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "." || name == "" {
		name = "index.html"
	}
	data, err := fs.ReadFile(s.assets, name)
	if err != nil {
		data, err = fs.ReadFile(s.assets, "index.html")
		name = "index.html"
	}
	if err != nil {
		http.Error(w, "frontend is not built", http.StatusInternalServerError)
		return
	}
	if ext := path.Ext(name); ext != "" {
		w.Header().Set("Content-Type", mime.TypeByExtension(ext))
	}
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		for _, value := range strings.Split(r.Header.Get("X-Forwarded-For"), ",") {
			if ip := net.ParseIP(strings.TrimSpace(value)); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (s *server) writeJobJSON(w http.ResponseWriter, r *http.Request, snapshot jobs.Snapshot) {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	if s.cfg.TrustProxy && r.Header.Get("X-Forwarded-Proto") != "" {
		scheme = r.Header.Get("X-Forwarded-Proto")
	}
	baseURL := fmt.Sprintf("%s://%s", scheme, r.Host)
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           snapshot.ID,
		"status":       snapshot.Status,
		"progress":     snapshot.Progress,
		"originalName": snapshot.OriginalName,
		"statusUrl":    baseURL + snapshot.StatusURL,
		"downloadUrl":  baseURL + snapshot.DownloadURL,
		"filename":     snapshot.ZIPName(),
	})
}
