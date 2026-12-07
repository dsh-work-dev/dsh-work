package distribution

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/local/dsh-work/internal/acquisition"
)

const (
	InstallPhaseIdle        = "idle"
	InstallPhaseDownloading = "downloading"
	InstallPhaseVerifying   = "verifying"
	InstallPhaseExtracting  = "extracting"
	InstallPhaseReady       = "ready"
	InstallPhaseError       = "error"

	componentManifestEnv    = "DSH_WORK_CEF_COMPONENT_MANIFEST"
	maxComponentManifestLen = 256 * 1024
	maxExtractedBytes       = int64(1024 * 1024 * 1024)
	maxExtractedFiles       = 10000
)

// ErrComponentReleaseUnavailable is returned when no pinned managed CEF
// component release is configured or published for the current platform/version.
var ErrComponentReleaseUnavailable = errors.New("CEF_COMPONENT_RELEASE_UNAVAILABLE")

// ComponentRelease describes one pinned, verifiable managed CEF component
// archive and its ordered download candidates.
type ComponentRelease struct {
	Revision         string                        `json:"revision"`
	AppVersion       string                        `json:"appVersion"`
	CEFVersion       string                        `json:"cefVersion"`
	Architecture     string                        `json:"architecture"`
	ArchiveSHA256    string                        `json:"archiveSha256"`
	ManifestSHA256   string                        `json:"manifestSha256"`
	ArchiveFormat    string                        `json:"archiveFormat"`
	ApproximateBytes int64                         `json:"approximateBytes,omitempty"`
	Sources          []acquisition.SourceCandidate `json:"sources"`
}

// InstallProgress is the structured progress projection for an on-demand
// managed CEF component installation.
type InstallProgress struct {
	Phase      string `json:"phase"`
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Percent    int    `json:"percent"`
	Route      string `json:"route,omitempty"`
	Error      string `json:"error,omitempty"`
}

type componentReleaseEntry struct {
	Platform string `json:"platform,omitempty"`
	ComponentRelease
}

type componentReleaseCatalog struct {
	Releases []componentReleaseEntry `json:"releases"`
}

// ResolveComponentRelease resolves a pinned managed CEF component release for
// the requested platform, architecture, and application version. When
// DSH_WORK_CEF_COMPONENT_MANIFEST is set, it reads a local/CI JSON manifest;
// otherwise it returns ErrComponentReleaseUnavailable until a release catalog
// is published. Unpinned releases are never returned.
func ResolveComponentRelease(goos, goarch, appVersion string) (ComponentRelease, error) {
	manifestPath := strings.TrimSpace(os.Getenv(componentManifestEnv))
	if manifestPath == "" {
		return ComponentRelease{}, fmt.Errorf("%w: no component release published for %s/%s (%s)", ErrComponentReleaseUnavailable, goos, goarch, appVersion)
	}
	info, err := os.Lstat(manifestPath)
	if err != nil {
		return ComponentRelease{}, fmt.Errorf("%w: %v", ErrComponentReleaseUnavailable, err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxComponentManifestLen {
		return ComponentRelease{}, fmt.Errorf("%w: invalid component manifest file", ErrComponentReleaseUnavailable)
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return ComponentRelease{}, fmt.Errorf("%w: %v", ErrComponentReleaseUnavailable, err)
	}

	var catalog componentReleaseCatalog
	if err := json.Unmarshal(data, &catalog); err == nil && len(catalog.Releases) > 0 {
		for _, entry := range catalog.Releases {
			if matchReleaseEntry(entry, goos, goarch, appVersion) {
				if err := validateComponentRelease(entry.ComponentRelease); err != nil {
					return ComponentRelease{}, fmt.Errorf("%w: %v", ErrComponentReleaseUnavailable, err)
				}
				return entry.ComponentRelease, nil
			}
		}
		return ComponentRelease{}, fmt.Errorf("%w: no matching release for %s/%s (%s)", ErrComponentReleaseUnavailable, goos, goarch, appVersion)
	}

	var single componentReleaseEntry
	if err := json.Unmarshal(data, &single); err != nil {
		return ComponentRelease{}, fmt.Errorf("%w: %v", ErrComponentReleaseUnavailable, err)
	}
	if !matchReleaseEntry(single, goos, goarch, appVersion) {
		return ComponentRelease{}, fmt.Errorf("%w: no matching release for %s/%s (%s)", ErrComponentReleaseUnavailable, goos, goarch, appVersion)
	}
	if err := validateComponentRelease(single.ComponentRelease); err != nil {
		return ComponentRelease{}, fmt.Errorf("%w: %v", ErrComponentReleaseUnavailable, err)
	}
	return single.ComponentRelease, nil
}

func matchReleaseEntry(entry componentReleaseEntry, goos, goarch, appVersion string) bool {
	if entry.Platform != "" && !strings.EqualFold(entry.Platform, goos) {
		return false
	}
	if entry.Architecture != "" && !strings.EqualFold(entry.Architecture, goarch) {
		return false
	}
	if appVersion != "" && entry.AppVersion != "" && entry.AppVersion != appVersion {
		return false
	}
	return true
}

func validateComponentRelease(release ComponentRelease) error {
	if strings.TrimSpace(release.Revision) == "" {
		return errors.New("CEF_COMPONENT_REVISION_REQUIRED")
	}
	if strings.TrimSpace(release.Architecture) == "" {
		return errors.New("CEF_COMPONENT_ARCHITECTURE_REQUIRED")
	}
	if !isSHA256Hex(release.ArchiveSHA256) {
		return errors.New("CEF_COMPONENT_ARCHIVE_SHA256_REQUIRED")
	}
	if !isSHA256Hex(release.ManifestSHA256) {
		return errors.New("CEF_COMPONENT_MANIFEST_SHA256_REQUIRED")
	}
	if release.ArchiveFormat != "zip" && release.ArchiveFormat != "tar.gz" {
		return fmt.Errorf("CEF_COMPONENT_ARCHIVE_FORMAT_UNSUPPORTED: %q", release.ArchiveFormat)
	}
	if len(release.Sources) == 0 {
		return errors.New("CEF_COMPONENT_SOURCES_REQUIRED")
	}
	return nil
}

func isSHA256Hex(value string) bool {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) != 64 {
		return false
	}
	_, err := hex.DecodeString(trimmed)
	return err == nil
}

// ManagedInstaller downloads, safely extracts, verifies, and atomically
// activates a managed CEF component under <CacheRoot>/components/embedded-cef/.
type ManagedInstaller struct {
	CacheRoot       string
	Downloader      acquisition.VerifiedHTTPDownloader
	VerifySignature func(ctx context.Context, releaseDir string) error
	VerifyRelease   func(ctx context.Context, releaseDir string, release ComponentRelease) (Result, error)
}

// Install acquires and activates one pinned ComponentRelease. On failure,
// incomplete extraction directories are removed without modifying any existing
// current.json pointer, while transient partial download files (.part) are
// preserved for HTTP Range resume.
func (m ManagedInstaller) Install(ctx context.Context, release ComponentRelease, onProgress func(InstallProgress)) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	emit := func(progress InstallProgress) {
		if onProgress != nil {
			onProgress(progress)
		}
	}
	fail := func(route string, err error) (Result, error) {
		emit(InstallProgress{
			Phase: InstallPhaseError,
			Route: route,
			Error: err.Error(),
		})
		return Result{State: Corrupt, Reason: err}, err
	}

	if strings.TrimSpace(m.CacheRoot) == "" {
		return fail("", errors.New("CEF_MANAGED_CACHE_ROOT_REQUIRED"))
	}
	if err := validateComponentRelease(release); err != nil {
		return fail("", err)
	}

	base := filepath.Join(m.CacheRoot, ManagedComponentsDir, Directory)
	downloadsDir := filepath.Join(base, "downloads")
	stagingRoot := filepath.Join(base, "staging")
	releasesRoot := filepath.Join(base, "releases")
	for _, dir := range []string{downloadsDir, stagingRoot, releasesRoot} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fail("", err)
		}
	}

	archiveFilename := strings.ToLower(strings.TrimSpace(release.ArchiveSHA256)) + "." + release.ArchiveFormat
	var lastRoute string
	emit(InstallProgress{
		Phase: InstallPhaseDownloading,
		Total: release.ApproximateBytes,
	})

	adapter := acquisition.VerifiedArchive{
		Downloader:     m.Downloader,
		SHA256:         release.ArchiveSHA256,
		DestinationDir: downloadsDir,
		Report: func(route acquisition.Route, received, total int64, known bool) {
			lastRoute = string(route)
			effectiveTotal := total
			if !known || effectiveTotal <= 0 {
				effectiveTotal = release.ApproximateBytes
			}
			percent := 0
			if effectiveTotal > 0 {
				percent = int(received * 100 / effectiveTotal)
				if percent > 100 {
					percent = 100
				}
				if percent < 0 {
					percent = 0
				}
			}
			emit(InstallProgress{
				Phase:      InstallPhaseDownloading,
				Downloaded: received,
				Total:      effectiveTotal,
				Percent:    percent,
				Route:      string(route),
			})
		},
	}

	acqResult, err := acquisition.Acquire(ctx, acquisition.Request{
		OperationID: "embedded-cef-" + sanitizePathToken(release.Revision),
		Identity: acquisition.ArtifactIdentity{
			Kind:         acquisition.ArtifactEmbeddedCEF,
			Name:         Directory,
			Version:      release.CEFVersion,
			Architecture: release.Architecture,
			Filename:     archiveFilename,
		},
		Candidates:  release.Sources,
		StagingRoot: stagingRoot,
		StagePrefix: "acquire-",
	}, adapter, func(p acquisition.Progress) {
		lastRoute = string(p.Route)
	})
	if err != nil {
		return fail(lastRoute, err)
	}
	if acqResult.StagingPath != "" {
		defer func() { _ = os.RemoveAll(acqResult.StagingPath) }()
	}

	route := string(acqResult.Route)
	var archiveSize int64
	if info, statErr := os.Stat(acqResult.PayloadPath); statErr == nil {
		archiveSize = info.Size()
	}

	emit(InstallProgress{
		Phase:      InstallPhaseExtracting,
		Downloaded: archiveSize,
		Total:      archiveSize,
		Percent:    100,
		Route:      route,
	})

	releaseDirName, err := uniqueReleaseDirName(release.Revision)
	if err != nil {
		return fail(route, err)
	}
	releaseDir := filepath.Join(releasesRoot, releaseDirName)
	if err := os.Mkdir(releaseDir, 0o700); err != nil {
		return fail(route, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(releaseDir)
		}
	}()

	switch release.ArchiveFormat {
	case "zip":
		err = extractZipSafely(acqResult.PayloadPath, releaseDir)
	case "tar.gz":
		err = extractTarGzSafely(acqResult.PayloadPath, releaseDir)
	default:
		err = fmt.Errorf("CEF_COMPONENT_ARCHIVE_FORMAT_UNSUPPORTED: %q", release.ArchiveFormat)
	}
	if err != nil {
		_ = os.Remove(acqResult.PayloadPath)
		return fail(route, err)
	}

	emit(InstallProgress{
		Phase:      InstallPhaseVerifying,
		Downloaded: archiveSize,
		Total:      archiveSize,
		Percent:    100,
		Route:      route,
	})

	var res Result
	if m.VerifyRelease != nil {
		res, err = m.VerifyRelease(ctx, releaseDir, release)
	} else {
		res = inspectDirectory(releaseDir, release.AppVersion, release.Architecture, release.ManifestSHA256)
		if res.State != Ready {
			if res.Reason != nil {
				err = res.Reason
			} else {
				err = fmt.Errorf("CEF_INSTALL_VERIFY_FAILED: %s", res.State)
			}
		} else if m.VerifySignature != nil {
			err = m.VerifySignature(ctx, releaseDir)
		}
	}
	if err != nil {
		_ = os.Remove(acqResult.PayloadPath)
		return fail(route, err)
	}

	pointer := ManagedPointer{
		Revision:       release.Revision,
		Directory:      "releases/" + releaseDirName,
		ManifestSHA256: strings.ToLower(strings.TrimSpace(release.ManifestSHA256)),
	}
	if err := writeManagedPointerAtomic(base, pointer); err != nil {
		return fail(route, err)
	}

	committed = true
	_ = os.Remove(acqResult.PayloadPath)
	emit(InstallProgress{
		Phase:      InstallPhaseReady,
		Downloaded: archiveSize,
		Total:      archiveSize,
		Percent:    100,
		Route:      route,
	})
	return res, nil
}

func sanitizePathToken(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "release"
	}
	if len(out) > 48 {
		return out[:48]
	}
	return out
}

func uniqueReleaseDirName(revision string) (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return sanitizePathToken(revision) + "-" + hex.EncodeToString(buf[:]), nil
}

func writeManagedPointerAtomic(base string, pointer ManagedPointer) error {
	data, err := json.MarshalIndent(pointer, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(base, "current-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	pointerPath := filepath.Join(base, ManagedPointerFile)
	if err := os.Rename(tmpPath, pointerPath); err != nil {
		return err
	}
	success = true
	return nil
}

func safeExtractPath(root, rawName string) (string, bool, error) {
	if rawName == "" || strings.ContainsRune(rawName, '\x00') || strings.Contains(rawName, "\\") || strings.Contains(rawName, ":") {
		return "", false, fmt.Errorf("CEF_ARCHIVE_PATH_REJECTED: %q", rawName)
	}
	if strings.HasPrefix(rawName, "/") {
		return "", false, fmt.Errorf("CEF_ARCHIVE_ABSOLUTE_PATH_REJECTED: %q", rawName)
	}
	trimmed := rawName
	for strings.HasPrefix(trimmed, "./") {
		trimmed = strings.TrimPrefix(trimmed, "./")
	}
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" || trimmed == "." {
		return root, true, nil
	}
	parts := strings.Split(trimmed, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", false, fmt.Errorf("CEF_ARCHIVE_TRAVERSAL_REJECTED: %q", rawName)
		}
	}
	rel := filepath.FromSlash(trimmed)
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" || !filepath.IsLocal(rel) {
		return "", false, fmt.Errorf("CEF_ARCHIVE_PATH_REJECTED: %q", rawName)
	}
	dest := filepath.Join(root, rel)
	check, err := filepath.Rel(root, dest)
	if err != nil || check == "." || check == ".." || strings.HasPrefix(check, ".."+string(filepath.Separator)) {
		return "", false, fmt.Errorf("CEF_ARCHIVE_TRAVERSAL_REJECTED: %q", rawName)
	}
	return dest, false, nil
}

func extractZipSafely(archivePath, destRoot string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer reader.Close()

	var totalBytes int64
	var fileCount int
	for _, file := range reader.File {
		fileCount++
		if fileCount > maxExtractedFiles {
			return errors.New("CEF_ARCHIVE_FILE_LIMIT_EXCEEDED")
		}
		mode := file.Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("CEF_ARCHIVE_SYMLINK_REJECTED: %q", file.Name)
		}
		if !file.FileInfo().IsDir() && !mode.IsRegular() && mode.Type() != 0 {
			return fmt.Errorf("CEF_ARCHIVE_ENTRY_TYPE_REJECTED: %q", file.Name)
		}
		target, isRoot, err := safeExtractPath(destRoot, file.Name)
		if err != nil {
			return err
		}
		if file.FileInfo().IsDir() || strings.HasSuffix(file.Name, "/") {
			if isRoot {
				continue
			}
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			continue
		}
		if isRoot {
			return fmt.Errorf("CEF_ARCHIVE_PATH_REJECTED: %q", file.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		src, err := file.Open()
		if err != nil {
			return err
		}
		perm := os.FileMode(0o600)
		if mode&0o111 != 0 {
			perm = 0o700
		}
		written, copyErr := copyExtractedFile(target, src, perm, maxExtractedBytes-totalBytes)
		closeErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		totalBytes += written
	}
	return nil
}

func extractTarGzSafely(archivePath, destRoot string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()

	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var totalBytes int64
	var fileCount int
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		fileCount++
		if fileCount > maxExtractedFiles {
			return errors.New("CEF_ARCHIVE_FILE_LIMIT_EXCEEDED")
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			target, isRoot, err := safeExtractPath(destRoot, hdr.Name)
			if err != nil {
				return err
			}
			if isRoot {
				continue
			}
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			target, isRoot, err := safeExtractPath(destRoot, hdr.Name)
			if err != nil {
				return err
			}
			if isRoot {
				return fmt.Errorf("CEF_ARCHIVE_PATH_REJECTED: %q", hdr.Name)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return err
			}
			perm := os.FileMode(0o600)
			if hdr.Mode&0o111 != 0 {
				perm = 0o700
			}
			written, err := copyExtractedFile(target, tr, perm, maxExtractedBytes-totalBytes)
			if err != nil {
				return err
			}
			totalBytes += written
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("CEF_ARCHIVE_SYMLINK_REJECTED: %q", hdr.Name)
		default:
			return fmt.Errorf("CEF_ARCHIVE_ENTRY_TYPE_REJECTED: %q", hdr.Name)
		}
	}
}

func copyExtractedFile(target string, src io.Reader, perm os.FileMode, remainingLimit int64) (int64, error) {
	if remainingLimit < 0 {
		return 0, errors.New("CEF_ARCHIVE_SIZE_LIMIT_EXCEEDED")
	}
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
	if err != nil {
		return 0, err
	}
	written, copyErr := io.Copy(dst, io.LimitReader(src, remainingLimit+1))
	closeErr := dst.Close()
	if copyErr != nil {
		return 0, copyErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if written > remainingLimit {
		return 0, errors.New("CEF_ARCHIVE_SIZE_LIMIT_EXCEEDED")
	}
	return written, nil
}
