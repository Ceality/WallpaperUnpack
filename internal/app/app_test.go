package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"wallpaperunpack/internal/config"
	"wallpaperunpack/internal/jobs"
)

func TestUploadStatusAndDownload(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir(), MaxUploadBytes: 1024, MaxExtractedBytes: 4096, MaxEntries: 10, Workers: 1, QueueSize: 2, JobTTL: time.Hour}
	manager, err := jobs.NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.Start(ctx)
	assets := fstest.MapFS{"index.html": {Data: []byte("ok")}}
	ts := httptest.NewServer((&server{cfg: cfg, jobs: manager, assets: assets}).routes())
	defer ts.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "scene.pkg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(testPackage())
	_ = mw.Close()
	request, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/jobs", &body)
	request.Header.Set("Content-Type", mw.FormDataContentType())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(response.Body)
		t.Fatalf("upload status %d: %s", response.StatusCode, data)
	}
	var job jobs.Snapshot
	if err := json.NewDecoder(response.Body).Decode(&job); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		statusResponse, err := http.Get(ts.URL + job.StatusURL)
		if err != nil {
			t.Fatal(err)
		}
		_ = json.NewDecoder(statusResponse.Body).Decode(&job)
		_ = statusResponse.Body.Close()
		if job.Status == jobs.StatusReady {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if job.Status != jobs.StatusReady {
		t.Fatalf("job did not complete: %#v", job)
	}
	download, err := http.Get(ts.URL + job.DownloadURL)
	if err != nil {
		t.Fatal(err)
	}
	zipData, _ := io.ReadAll(download.Body)
	_ = download.Body.Close()
	if download.StatusCode != http.StatusOK || download.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("bad download response: %d %s", download.StatusCode, download.Header.Get("Content-Type"))
	}
	if disposition := download.Header.Get("Content-Disposition"); !regexp.MustCompile(`filename=\d{17}\.zip`).MatchString(disposition) {
		t.Fatalf("unexpected download filename: %q", disposition)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "hello.txt" {
		t.Fatalf("unexpected zip entries: %#v", zr.File)
	}
	secondDownload, err := http.Get(ts.URL + job.DownloadURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = secondDownload.Body.Close()
	if secondDownload.StatusCode != http.StatusNotFound {
		t.Fatalf("second download status %d, want %d", secondDownload.StatusCode, http.StatusNotFound)
	}
	statusAfterDownload, err := http.Get(ts.URL + job.StatusURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = statusAfterDownload.Body.Close()
	if statusAfterDownload.StatusCode != http.StatusNotFound {
		t.Fatalf("status after download %d, want %d", statusAfterDownload.StatusCode, http.StatusNotFound)
	}
}

func TestFrontendFallback(t *testing.T) {
	assets := fstest.MapFS{"index.html": {Data: []byte("app")}}
	s := &server{assets: fs.FS(assets)}
	r := httptest.NewRequest(http.MethodGet, "/some/route", nil)
	w := httptest.NewRecorder()
	s.frontend(w, r)
	if w.Code != http.StatusOK || w.Body.String() != "app" {
		t.Fatalf("unexpected response: %d %q", w.Code, w.Body.String())
	}
}

func TestTypeJSONQueryParam(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir(), MaxUploadBytes: 1024, MaxExtractedBytes: 4096, MaxEntries: 10, Workers: 1, QueueSize: 2, JobTTL: time.Hour}
	manager, err := jobs.NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.Start(ctx)
	assets := fstest.MapFS{"index.html": {Data: []byte("ok")}}
	ts := httptest.NewServer((&server{cfg: cfg, jobs: manager, assets: assets}).routes())
	defer ts.Close()

	// 1. Upload with type=json
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "scene.pkg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(testPackage())
	_ = mw.Close()
	request, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/jobs?type=json", &body)
	request.Header.Set("Content-Type", mw.FormDataContentType())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(response.Body)
		t.Fatalf("upload status %d: %s", response.StatusCode, data)
	}
	var job map[string]any
	if err := json.NewDecoder(response.Body).Decode(&job); err != nil {
		t.Fatal(err)
	}
	if job["downloadUrl"] == nil || !strings.HasPrefix(job["downloadUrl"].(string), "http://") {
		t.Fatalf("expected absolute downloadUrl: %v", job["downloadUrl"])
	}

	// 2. Query status with type=json
	statusResponse, err := http.Get(ts.URL + "/api/jobs/" + job["id"].(string) + "?type=json")
	if err != nil {
		t.Fatal(err)
	}
	var jobStatus map[string]any
	if err := json.NewDecoder(statusResponse.Body).Decode(&jobStatus); err != nil {
		t.Fatal(err)
	}
	_ = statusResponse.Body.Close()
	if jobStatus["downloadUrl"] == nil || !strings.HasPrefix(jobStatus["downloadUrl"].(string), "http://") {
		t.Fatalf("expected absolute downloadUrl on status page: %v", jobStatus["downloadUrl"])
	}

	// 3. Query download endpoint with type=json
	downloadURL := jobStatus["downloadUrl"].(string)
	metaResponse, err := http.Get(downloadURL + "?type=json")
	if err != nil {
		t.Fatal(err)
	}
	var jobMeta map[string]any
	if err := json.NewDecoder(metaResponse.Body).Decode(&jobMeta); err != nil {
		t.Fatal(err)
	}
	_ = metaResponse.Body.Close()
	if jobMeta["downloadUrl"] == nil || !strings.HasPrefix(jobMeta["downloadUrl"].(string), "http://") {
		t.Fatalf("expected absolute downloadUrl on download meta: %v", jobMeta["downloadUrl"])
	}

	// Wait for status ready
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		statusResponse, err := http.Get(ts.URL + "/api/jobs/" + job["id"].(string))
		if err != nil {
			t.Fatal(err)
		}
		var j jobs.Snapshot
		_ = json.NewDecoder(statusResponse.Body).Decode(&j)
		_ = statusResponse.Body.Close()
		if j.Status == jobs.StatusReady {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Now download without type=json
	binResponse, err := http.Get(downloadURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = binResponse.Body.Close()
	if binResponse.StatusCode != http.StatusOK {
		t.Fatalf("expected binary download success: %v", binResponse.StatusCode)
	}

	// Second download should return 404
	secResponse, err := http.Get(downloadURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = secResponse.Body.Close()
	if secResponse.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after consumption: %v", secResponse.StatusCode)
	}
}

func testPackage() []byte {
	var output bytes.Buffer
	writeTestString(&output, "PKGV0005")
	_ = binary.Write(&output, binary.LittleEndian, int32(1))
	writeTestString(&output, "hello.txt")
	_ = binary.Write(&output, binary.LittleEndian, int32(0))
	_ = binary.Write(&output, binary.LittleEndian, int32(5))
	output.WriteString("hello")
	return output.Bytes()
}

func writeTestString(output *bytes.Buffer, value string) {
	_ = binary.Write(output, binary.LittleEndian, int32(len(value)))
	output.WriteString(value)
}
