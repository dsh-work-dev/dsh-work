package acquisition

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestVerifiedHTTPDownloaderResumesViaPartialContent(t *testing.T) {
	payload := bytes.Repeat([]byte("resumable-artifact-chunk-"), 128)
	digest := sha256Hex(payload)
	split := len(payload) / 2
	etag := `"v1-resumable"`

	var gotRange, gotIfRange string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		gotIfRange = r.Header.Get("If-Range")
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", split, len(payload)-1, len(payload)))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)-split))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[split:])
	}))
	defer server.Close()

	dir := t.TempDir()
	destination := filepath.Join(dir, "archive.tar.gz")
	part := destination + ".part"
	metaPath := destination + ".part.json"
	if err := os.WriteFile(part, payload[:split], 0o600); err != nil {
		t.Fatalf("write part: %v", err)
	}
	metaBytes, _ := json.Marshal(downloadPartMetadata{
		ETag:           etag,
		ExpectedSHA256: digest,
		TotalBytes:     int64(len(payload)),
	})
	if err := os.WriteFile(metaPath, metaBytes, 0o600); err != nil {
		t.Fatalf("write metadata: %v", err)
	}

	var firstProgress, lastProgress int64
	var sawTotal bool
	downloader := VerifiedHTTPDownloader{Client: server.Client()}
	err := downloader.Download(context.Background(), server.URL+"/archive.tar.gz", destination, digest, func(received, total int64, hasTotal bool) {
		if firstProgress == 0 {
			firstProgress = received
		}
		lastProgress = received
		if hasTotal && total == int64(len(payload)) {
			sawTotal = true
		}
	})
	if err != nil {
		t.Fatalf("Download() error = %v", err)
	}
	if want := fmt.Sprintf("bytes=%d-", split); gotRange != want {
		t.Fatalf("Range header = %q, want %q", gotRange, want)
	}
	if gotIfRange != etag {
		t.Fatalf("If-Range header = %q, want %q", gotIfRange, etag)
	}
	if firstProgress < int64(split) || lastProgress != int64(len(payload)) || !sawTotal {
		t.Fatalf("progress = first:%d last:%d sawTotal:%v, want [%d..%d]", firstProgress, lastProgress, sawTotal, split, len(payload))
	}
	got, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("final file mismatch: err=%v len=%d want=%d", err, len(got), len(payload))
	}
	if _, err := os.Stat(part); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".part still exists after completion: %v", err)
	}
	if _, err := os.Stat(metaPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".part.json still exists after completion: %v", err)
	}
}

func TestVerifiedHTTPDownloaderFallsBackToFullBodyOn200OK(t *testing.T) {
	payload := []byte("fresh-full-payload-after-if-range-mismatch")
	digest := sha256Hex(payload)

	var gotRange, gotIfRange string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		gotIfRange = r.Header.Get("If-Range")
		w.Header().Set("ETag", `"v2-new"`)
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	dir := t.TempDir()
	destination := filepath.Join(dir, "archive.zip")
	if err := os.WriteFile(destination+".part", []byte("stale-bytes"), 0o600); err != nil {
		t.Fatalf("write stale part: %v", err)
	}
	metaBytes, _ := json.Marshal(downloadPartMetadata{
		ETag:           `"v1-old"`,
		ExpectedSHA256: digest,
		TotalBytes:     int64(len(payload)),
	})
	if err := os.WriteFile(destination+".part.json", metaBytes, 0o600); err != nil {
		t.Fatalf("write metadata: %v", err)
	}

	downloader := VerifiedHTTPDownloader{Client: server.Client()}
	if err := downloader.Download(context.Background(), server.URL+"/archive.zip", destination, digest, nil); err != nil {
		t.Fatalf("Download() error = %v", err)
	}
	if gotRange == "" || gotIfRange != `"v1-old"` {
		t.Fatalf("expected Range + If-Range headers, got Range=%q If-Range=%q", gotRange, gotIfRange)
	}
	got, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("final file mismatch: err=%v got=%q", err, string(got))
	}
}

func TestVerifiedHTTPDownloaderHandles416RangeNotSatisfiable(t *testing.T) {
	payload := []byte("complete-archive-payload-for-416-handling")
	digest := sha256Hex(payload)

	t.Run("completes without redownload when part is already complete and valid", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		}))
		defer server.Close()

		dir := t.TempDir()
		destination := filepath.Join(dir, "already-complete.zip")
		if err := os.WriteFile(destination+".part", payload, 0o600); err != nil {
			t.Fatalf("write part: %v", err)
		}
		metaBytes, _ := json.Marshal(downloadPartMetadata{
			ExpectedSHA256: digest,
			TotalBytes:     int64(len(payload)),
		})
		if err := os.WriteFile(destination+".part.json", metaBytes, 0o600); err != nil {
			t.Fatalf("write metadata: %v", err)
		}

		downloader := VerifiedHTTPDownloader{Client: server.Client()}
		if err := downloader.Download(context.Background(), server.URL+"/file.zip", destination, digest, nil); err != nil {
			t.Fatalf("Download() error = %v", err)
		}
		if requests.Load() != 1 {
			t.Fatalf("requests = %d, want 1", requests.Load())
		}
		got, err := os.ReadFile(destination)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("final file mismatch: err=%v", err)
		}
	})

	t.Run("retries once from byte 0 when part size does not match", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			count := requests.Add(1)
			if count == 1 && r.Header.Get("Range") != "" {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		}))
		defer server.Close()

		dir := t.TempDir()
		destination := filepath.Join(dir, "retry-416.zip")
		if err := os.WriteFile(destination+".part", append([]byte(nil), payload...), 0o600); err != nil {
			t.Fatalf("write part: %v", err)
		}
		metaBytes, _ := json.Marshal(downloadPartMetadata{
			ExpectedSHA256: digest,
			TotalBytes:     int64(len(payload) + 10),
		})
		if err := os.WriteFile(destination+".part.json", metaBytes, 0o600); err != nil {
			t.Fatalf("write metadata: %v", err)
		}

		downloader := VerifiedHTTPDownloader{Client: server.Client()}
		if err := downloader.Download(context.Background(), server.URL+"/file.zip", destination, digest, nil); err != nil {
			t.Fatalf("Download() error = %v", err)
		}
		if requests.Load() != 2 {
			t.Fatalf("requests = %d, want 2", requests.Load())
		}
	})
}

func TestVerifiedHTTPDownloaderCleansCorruptedPartOnIntegrityFailure(t *testing.T) {
	payload := []byte("expected-good-payload-content-for-sha256")
	digest := sha256Hex(payload)
	split := len(payload) / 2

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", split, len(payload)-1, len(payload)))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)-split))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[split:])
	}))
	defer server.Close()

	dir := t.TempDir()
	destination := filepath.Join(dir, "corrupt.tar.gz")
	part := destination + ".part"
	metaPath := destination + ".part.json"
	corruptPrefix := bytes.Repeat([]byte("X"), split)
	if err := os.WriteFile(part, corruptPrefix, 0o600); err != nil {
		t.Fatalf("write corrupt part: %v", err)
	}
	metaBytes, _ := json.Marshal(downloadPartMetadata{
		ExpectedSHA256: digest,
		TotalBytes:     int64(len(payload)),
	})
	if err := os.WriteFile(metaPath, metaBytes, 0o600); err != nil {
		t.Fatalf("write metadata: %v", err)
	}

	downloader := VerifiedHTTPDownloader{Client: server.Client()}
	err := downloader.Download(context.Background(), server.URL+"/corrupt.tar.gz", destination, digest, nil)
	if !errors.Is(err, ErrArtifactIntegrity) {
		t.Fatalf("Download() error = %v, want ErrArtifactIntegrity", err)
	}
	for _, path := range []string{destination, part, metaPath} {
		if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("%s still exists after integrity failure: %v", filepath.Base(path), statErr)
		}
	}
}

func TestVerifiedHTTPDownloaderStallTimeoutPreservesPartAndResumes(t *testing.T) {
	payload := bytes.Repeat([]byte("stalled-stream-segment-"), 64)
	digest := sha256Hex(payload)
	split := len(payload) / 2
	etag := `"v1-stall"`

	var attempt atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := attempt.Add(1)
		w.Header().Set("ETag", etag)
		if current == 1 {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:split])
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			<-r.Context().Done()
			return
		}
		rangeHeader := r.Header.Get("Range")
		if !strings.HasPrefix(rangeHeader, "bytes=") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", split, len(payload)-1, len(payload)))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)-split))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[split:])
	}))
	defer server.Close()

	dir := t.TempDir()
	destination := filepath.Join(dir, "stalled.tar.gz")
	downloader := VerifiedHTTPDownloader{
		Client:       server.Client(),
		StallTimeout: 80 * time.Millisecond,
	}

	start := time.Now()
	err := downloader.Download(context.Background(), server.URL+"/stalled.tar.gz", destination, digest, nil)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("first Download() unexpectedly succeeded")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("first Download() error = %v (%T), want net.Error timeout", err, err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("stall took %s, expected prompt timeout", elapsed)
	}
	failure := classifyMetadataHTTPFailure(err)
	if failure.Kind != FailureReachability {
		t.Fatalf("classified stall failure = %q, want %q", failure.Kind, FailureReachability)
	}

	partInfo, statErr := os.Stat(destination + ".part")
	if statErr != nil || partInfo.Size() != int64(split) {
		t.Fatalf("preserved .part = size:%v err:%v, want size %d", partInfo, statErr, split)
	}
	if _, statErr := os.Stat(destination + ".part.json"); statErr != nil {
		t.Fatalf("preserved .part.json missing: %v", statErr)
	}

	if err := downloader.Download(context.Background(), server.URL+"/stalled.tar.gz", destination, digest, nil); err != nil {
		t.Fatalf("resumed Download() error = %v", err)
	}
	got, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("resumed file mismatch: err=%v len=%d want=%d", err, len(got), len(payload))
	}
}
