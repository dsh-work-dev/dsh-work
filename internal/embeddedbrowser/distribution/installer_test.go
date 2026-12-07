package distribution

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/local/dsh-work/internal/acquisition"
)

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func buildValidPublicationFiles(appVersion, arch string) (map[string][]byte, string) {
	files := make(map[string][]byte, len(required)+1)
	pub := Publication{
		SchemaVersion: 1,
		AppVersion:    appVersion,
		CEFVersion:    CEFVersion,
		Architecture:  arch,
	}
	for _, name := range required {
		data := []byte("payload-for-" + name)
		files[name] = data
		pub.Files = append(pub.Files, File{
			Path:   name,
			Size:   int64(len(data)),
			SHA256: sha256HexBytes(data),
		})
	}
	manifestBytes, err := json.Marshal(pub)
	if err != nil {
		panic(err)
	}
	files[Manifest] = manifestBytes
	return files, sha256HexBytes(manifestBytes)
}

func buildZipArchive(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %q: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("zip write %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func buildTarGzArchive(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range entries {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header %q: %v", name, err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatalf("tar write %q: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func TestManagedInstallerOfficialFailoverRangeResume(t *testing.T) {
	for _, format := range []string{"zip", "tar.gz"} {
		t.Run(format, func(t *testing.T) {
			files, manifestSHA := buildValidPublicationFiles("0.4.0", "amd64")
			var archive []byte
			if format == "zip" {
				archive = buildZipArchive(t, files)
			} else {
				archive = buildTarGzArchive(t, files)
			}
			archiveSHA := sha256HexBytes(archive)
			split := len(archive) / 2
			etag := `"cef-release-v1"`

			var officialHits atomic.Int32
			var mirrorRange string
			var mirrorHits atomic.Int32

			official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				officialHits.Add(1)
				w.Header().Set("ETag", etag)
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(archive)))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(archive[:split])
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				// Drop the TCP connection mid-stream to trigger .part preservation and mirror failover.
				if hj, ok := w.(http.Hijacker); ok {
					conn, _, err := hj.Hijack()
					if err == nil {
						_ = conn.Close()
					}
				}
			}))
			defer official.Close()

			mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mirrorHits.Add(1)
				mirrorRange = r.Header.Get("Range")
				wantRange := fmt.Sprintf("bytes=%d-", split)
				if mirrorRange != wantRange {
					http.Error(w, fmt.Sprintf("unexpected Range %q, want %q", mirrorRange, wantRange), http.StatusBadRequest)
					return
				}
				w.Header().Set("ETag", etag)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", split, len(archive)-1, len(archive)))
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(archive)-split))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(archive[split:])
			}))
			defer mirror.Close()

			cacheRoot := t.TempDir()
			var sigCheckedDir string
			installer := ManagedInstaller{
				CacheRoot:  cacheRoot,
				Downloader: acquisition.VerifiedHTTPDownloader{Client: mirror.Client()},
				VerifySignature: func(_ context.Context, releaseDir string) error {
					sigCheckedDir = releaseDir
					return nil
				},
			}
			release := ComponentRelease{
				Revision:         "rev-1",
				AppVersion:       "0.4.0",
				CEFVersion:       CEFVersion,
				Architecture:     "amd64",
				ArchiveSHA256:    archiveSHA,
				ManifestSHA256:   manifestSHA,
				ArchiveFormat:    format,
				ApproximateBytes: int64(len(archive)),
				Sources: []acquisition.SourceCandidate{
					{Route: acquisition.RouteOfficial, Location: official.URL + "/cef." + format},
					{Route: acquisition.RouteMirror, Location: mirror.URL + "/cef." + format},
				},
			}

			var phases []string
			var lastProgress InstallProgress
			res, err := installer.Install(context.Background(), release, func(p InstallProgress) {
				if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
					phases = append(phases, p.Phase)
				}
				lastProgress = p
			})
			if err != nil {
				t.Fatalf("Install(%s) error = %v", format, err)
			}
			if res.State != Ready {
				t.Fatalf("Install(%s) result state = %v, want Ready", format, res.State)
			}
			if officialHits.Load() != 1 || mirrorHits.Load() != 1 {
				t.Fatalf("hits official=%d mirror=%d, want 1 and 1", officialHits.Load(), mirrorHits.Load())
			}
			if mirrorRange != fmt.Sprintf("bytes=%d-", split) {
				t.Fatalf("mirror Range = %q, want bytes=%d-", mirrorRange, split)
			}
			if sigCheckedDir == "" {
				t.Fatal("VerifySignature callback was not invoked")
			}
			if lastProgress.Phase != InstallPhaseReady || lastProgress.Percent != 100 || lastProgress.Route != string(acquisition.RouteMirror) {
				t.Fatalf("final progress = %+v, want ready/100/mirror", lastProgress)
			}
			wantPhases := []string{InstallPhaseDownloading, InstallPhaseExtracting, InstallPhaseVerifying, InstallPhaseReady}
			if strings.Join(phases, ",") != strings.Join(wantPhases, ",") {
				t.Fatalf("phases = %v, want %v", phases, wantPhases)
			}

			inspected := InspectManaged(cacheRoot, "0.4.0", "amd64")
			if inspected.State != Ready {
				t.Fatalf("InspectManaged() = %+v, want Ready", inspected)
			}
		})
	}
}

func TestManagedInstallerRejectsTraversalWithoutTouchingPointer(t *testing.T) {
	cacheRoot := t.TempDir()
	base := filepath.Join(cacheRoot, ManagedComponentsDir, Directory)
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	existingPointer := []byte(`{"revision":"prev","directory":"releases/prev","manifestSha256":"` + strings.Repeat("a", 64) + `"}`)
	pointerPath := filepath.Join(base, ManagedPointerFile)
	if err := os.WriteFile(pointerPath, existingPointer, 0o600); err != nil {
		t.Fatal(err)
	}

	maliciousZip := buildZipArchive(t, map[string][]byte{
		"../escape.txt": []byte("evil"),
	})
	archiveSHA := sha256HexBytes(maliciousZip)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(maliciousZip)))
		_, _ = w.Write(maliciousZip)
	}))
	defer srv.Close()

	installer := ManagedInstaller{
		CacheRoot:  cacheRoot,
		Downloader: acquisition.VerifiedHTTPDownloader{Client: srv.Client()},
	}
	_, err := installer.Install(context.Background(), ComponentRelease{
		Revision:       "bad-zip-slip",
		AppVersion:     "0.4.0",
		CEFVersion:     CEFVersion,
		Architecture:   "amd64",
		ArchiveSHA256:  archiveSHA,
		ManifestSHA256: strings.Repeat("b", 64),
		ArchiveFormat:  "zip",
		Sources:        []acquisition.SourceCandidate{{Route: acquisition.RouteOfficial, Location: srv.URL + "/bad.zip"}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "CEF_ARCHIVE_TRAVERSAL_REJECTED") {
		t.Fatalf("expected traversal error, got %v", err)
	}

	gotPointer, err := os.ReadFile(pointerPath)
	if err != nil || !bytes.Equal(gotPointer, existingPointer) {
		t.Fatalf("existing current.json was modified: err=%v got=%q", err, gotPointer)
	}
	entries, err := os.ReadDir(filepath.Join(base, "releases"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed extraction dir was not cleaned up: %v", entries)
	}
}

func TestManagedInstallerRejectsCorruptArchiveAndManifestMismatch(t *testing.T) {
	files, manifestSHA := buildValidPublicationFiles("0.4.0", "amd64")
	validZip := buildZipArchive(t, files)
	validZipSHA := sha256HexBytes(validZip)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(validZip)))
		_, _ = w.Write(validZip)
	}))
	defer srv.Close()

	t.Run("archive sha256 mismatch", func(t *testing.T) {
		cacheRoot := t.TempDir()
		installer := ManagedInstaller{
			CacheRoot:  cacheRoot,
			Downloader: acquisition.VerifiedHTTPDownloader{Client: srv.Client()},
		}
		_, err := installer.Install(context.Background(), ComponentRelease{
			Revision:       "rev-corrupt",
			AppVersion:     "0.4.0",
			CEFVersion:     CEFVersion,
			Architecture:   "amd64",
			ArchiveSHA256:  strings.Repeat("0", 64),
			ManifestSHA256: manifestSHA,
			ArchiveFormat:  "zip",
			Sources:        []acquisition.SourceCandidate{{Route: acquisition.RouteOfficial, Location: srv.URL + "/cef.zip"}},
		}, nil)
		if err == nil {
			t.Fatal("expected archive integrity failure")
		}
		if _, statErr := os.Stat(filepath.Join(cacheRoot, ManagedComponentsDir, Directory, ManagedPointerFile)); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("current.json should not exist after archive digest mismatch: %v", statErr)
		}
	})

	t.Run("manifest sha256 mismatch", func(t *testing.T) {
		cacheRoot := t.TempDir()
		base := filepath.Join(cacheRoot, ManagedComponentsDir, Directory)
		if err := os.MkdirAll(base, 0o700); err != nil {
			t.Fatal(err)
		}
		existingPointer := []byte(`{"revision":"keep","directory":"releases/keep","manifestSha256":"` + strings.Repeat("c", 64) + `"}`)
		pointerPath := filepath.Join(base, ManagedPointerFile)
		if err := os.WriteFile(pointerPath, existingPointer, 0o600); err != nil {
			t.Fatal(err)
		}

		installer := ManagedInstaller{
			CacheRoot:  cacheRoot,
			Downloader: acquisition.VerifiedHTTPDownloader{Client: srv.Client()},
		}
		_, err := installer.Install(context.Background(), ComponentRelease{
			Revision:       "rev-bad-manifest",
			AppVersion:     "0.4.0",
			CEFVersion:     CEFVersion,
			Architecture:   "amd64",
			ArchiveSHA256:  validZipSHA,
			ManifestSHA256: strings.Repeat("f", 64),
			ArchiveFormat:  "zip",
			Sources:        []acquisition.SourceCandidate{{Route: acquisition.RouteOfficial, Location: srv.URL + "/cef.zip"}},
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "CEF_PUBLICATION_MANIFEST_DIGEST_MISMATCH") {
			t.Fatalf("expected manifest digest mismatch, got %v", err)
		}
		gotPointer, readErr := os.ReadFile(pointerPath)
		if readErr != nil || !bytes.Equal(gotPointer, existingPointer) {
			t.Fatalf("existing current.json was modified: err=%v got=%q", readErr, gotPointer)
		}
		entries, readDirErr := os.ReadDir(filepath.Join(base, "releases"))
		if readDirErr != nil {
			t.Fatal(readDirErr)
		}
		if len(entries) != 0 {
			t.Fatalf("failed release dir was not cleaned up: %v", entries)
		}
	})
}

func TestResolveComponentRelease(t *testing.T) {
	t.Setenv(componentManifestEnv, "")
	if _, err := ResolveComponentRelease("windows", "amd64", "0.4.0"); !errors.Is(err, ErrComponentReleaseUnavailable) {
		t.Fatalf("unset env error = %v, want ErrComponentReleaseUnavailable", err)
	}

	manifestPath := filepath.Join(t.TempDir(), "cef-releases.json")
	catalog := componentReleaseCatalog{
		Releases: []componentReleaseEntry{{
			Platform: "windows",
			ComponentRelease: ComponentRelease{
				Revision:       "rev-1",
				AppVersion:     "0.4.0",
				CEFVersion:     CEFVersion,
				Architecture:   "amd64",
				ArchiveSHA256:  strings.Repeat("1", 64),
				ManifestSHA256: strings.Repeat("2", 64),
				ArchiveFormat:  "zip",
				Sources:        []acquisition.SourceCandidate{{Route: acquisition.RouteOfficial, Location: "https://example.invalid/cef.zip"}},
			},
		}},
	}
	raw, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(componentManifestEnv, manifestPath)

	got, err := ResolveComponentRelease("windows", "amd64", "0.4.0")
	if err != nil || got.Revision != "rev-1" {
		t.Fatalf("ResolveComponentRelease() = %+v, %v", got, err)
	}
	if _, err := ResolveComponentRelease("darwin", "arm64", "0.4.0"); !errors.Is(err, ErrComponentReleaseUnavailable) {
		t.Fatalf("mismatched platform error = %v, want ErrComponentReleaseUnavailable", err)
	}
}
