package distribution

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	Directory            = "embedded-cef"
	Manifest             = "publication.json"
	ManagedComponentsDir = "components"
	ManagedPointerFile   = "current.json"
)

// ManagedPointer records the active managed CEF component revision under
// <CacheRoot>/components/embedded-cef/current.json.
type ManagedPointer struct {
	Revision       string `json:"revision"`
	Directory      string `json:"directory"`
	ManifestSHA256 string `json:"manifestSha256"`
}

//go:embed cef-lock.json
var cefLockJSON []byte

var cefLock = func() struct {
	CEFVersion    string   `json:"cefVersion"`
	RequiredFiles []string `json:"requiredFiles"`
} {
	var lock struct {
		CEFVersion    string   `json:"cefVersion"`
		RequiredFiles []string `json:"requiredFiles"`
	}
	if err := json.Unmarshal(cefLockJSON, &lock); err != nil || lock.CEFVersion == "" || len(lock.RequiredFiles) == 0 {
		panic("invalid embedded CEF distribution lock")
	}
	return lock
}()

var CEFVersion = cefLock.CEFVersion
var required = cefLock.RequiredFiles

type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type Publication struct {
	SchemaVersion int    `json:"schemaVersion"`
	AppVersion    string `json:"appVersion"`
	CEFVersion    string `json:"cefVersion"`
	Architecture  string `json:"architecture"`
	Files         []File `json:"files"`
}

type State string

const (
	Ready               State = "ready"
	Missing             State = "missing"
	Incompatible        State = "incompatible"
	Corrupt             State = "corrupt"
	UnsupportedRuntime  State = "unsupported-runtime"
	UnsupportedPlatform State = "unsupported-platform"
)

type Availability struct {
	State State  `json:"state"`
	Code  string `json:"code"`
}

type Result struct {
	State      State
	Executable string
	Reason     error
}

// Inspect accepts only the exact application-owned publication adjacent to the
// running executable. An environment override is never a release locator.
func Inspect(applicationExe, applicationVersion, architecture, expectedManifestSHA256 string) Result {
	root := filepath.Join(filepath.Dir(applicationExe), Directory)
	return inspectDirectory(root, applicationVersion, architecture, expectedManifestSHA256)
}

// ResolveManagedPointer validates <CacheRoot>/components/embedded-cef/current.json
// and returns the canonical target directory and pointer metadata. Path traversal
// and symlinks are rejected.
func ResolveManagedPointer(cacheRoot string) (string, ManagedPointer, error) {
	var pointer ManagedPointer
	if strings.TrimSpace(cacheRoot) == "" {
		return "", pointer, os.ErrNotExist
	}
	base := filepath.Join(cacheRoot, ManagedComponentsDir, Directory)
	pointerPath := filepath.Join(base, ManagedPointerFile)
	info, err := os.Lstat(pointerPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", pointer, os.ErrNotExist
	}
	if err != nil {
		return "", pointer, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", pointer, errors.New("CEF_MANAGED_POINTER_LINK_REJECTED")
	}
	if info.Size() > 65536 {
		return "", pointer, errors.New("CEF_MANAGED_POINTER_TOO_LARGE")
	}
	data, err := os.ReadFile(pointerPath)
	if err != nil {
		return "", pointer, err
	}
	if err := json.Unmarshal(data, &pointer); err != nil {
		return "", pointer, err
	}
	if strings.TrimSpace(pointer.Revision) == "" || len(pointer.ManifestSHA256) != 64 {
		return "", pointer, errors.New("CEF_MANAGED_POINTER_INVALID")
	}
	dir := filepath.FromSlash(pointer.Directory)
	if pointer.Directory == "" || strings.Contains(pointer.Directory, "\\") || strings.Contains(pointer.Directory, ":") ||
		filepath.IsAbs(dir) || filepath.VolumeName(dir) != "" || !filepath.IsLocal(dir) ||
		filepath.Clean(dir) != dir || dir == "." || dir == ".." || strings.HasPrefix(dir, ".."+string(filepath.Separator)) {
		return "", pointer, fmt.Errorf("CEF_MANAGED_POINTER_INVALID_DIRECTORY: %q", pointer.Directory)
	}
	if baseInfo, err := os.Lstat(base); err != nil || baseInfo.Mode()&os.ModeSymlink != 0 || !baseInfo.IsDir() {
		return "", pointer, errors.New("CEF_MANAGED_BASE_REJECTED")
	}
	current := base
	for _, part := range strings.Split(pointer.Directory, "/") {
		current = filepath.Join(current, part)
		segInfo, err := os.Lstat(current)
		if err != nil {
			return "", pointer, err
		}
		if segInfo.Mode()&os.ModeSymlink != 0 || !segInfo.IsDir() {
			return "", pointer, errors.New("CEF_MANAGED_DIRECTORY_LINK_REJECTED")
		}
	}
	canonicalBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", pointer, err
	}
	canonicalTarget, err := filepath.EvalSymlinks(current)
	if err != nil {
		return "", pointer, err
	}
	rel, err := filepath.Rel(canonicalBase, canonicalTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", pointer, errors.New("CEF_MANAGED_DIRECTORY_ESCAPED")
	}
	return canonicalTarget, pointer, nil
}

// InspectManaged verifies a managed CEF component installed under
// <CacheRoot>/components/embedded-cef/current.json.
func InspectManaged(cacheRoot, applicationVersion, architecture string) Result {
	dir, pointer, err := ResolveManagedPointer(cacheRoot)
	if errors.Is(err, os.ErrNotExist) {
		return Result{State: Missing, Reason: err}
	}
	if err != nil {
		return Result{State: Corrupt, Reason: err}
	}
	return inspectDirectory(dir, applicationVersion, architecture, pointer.ManifestSHA256)
}

func inspectDirectory(root, applicationVersion, architecture, expectedManifestSHA256 string) Result {
	manifestPath := filepath.Join(root, Manifest)
	manifestInfo, statErr := os.Lstat(manifestPath)
	if errors.Is(statErr, os.ErrNotExist) {
		return Result{State: Missing, Reason: statErr}
	}
	if statErr != nil || manifestInfo.Mode()&os.ModeSymlink != 0 || !manifestInfo.Mode().IsRegular() {
		if statErr == nil {
			statErr = errors.New("CEF_PUBLICATION_LINK_REJECTED")
		}
		return Result{State: Corrupt, Reason: statErr}
	}
	data, err := os.ReadFile(manifestPath)
	if errors.Is(err, os.ErrNotExist) {
		return Result{State: Missing, Reason: err}
	}
	if err != nil {
		return Result{State: Corrupt, Reason: err}
	}
	if len(expectedManifestSHA256) != 64 {
		return Result{State: Incompatible, Reason: errors.New("CEF_PUBLICATION_UNBOUND")}
	}
	manifestDigest := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(manifestDigest[:]), expectedManifestSHA256) {
		return Result{State: Corrupt, Reason: errors.New("CEF_PUBLICATION_MANIFEST_DIGEST_MISMATCH")}
	}
	var pub Publication
	if err = json.Unmarshal(data, &pub); err != nil {
		return Result{State: Corrupt, Reason: err}
	}
	if pub.SchemaVersion != 1 || pub.AppVersion != applicationVersion || pub.CEFVersion != CEFVersion || pub.Architecture != architecture {
		return Result{State: Incompatible, Reason: errors.New("CEF_PUBLICATION_VERSION_MISMATCH")}
	}
	seen := make(map[string]bool, len(pub.Files))
	for _, f := range pub.Files {
		path := filepath.FromSlash(f.Path)
		if f.Path == "" || strings.Contains(f.Path, "\\") || strings.Contains(f.Path, ":") || filepath.IsAbs(path) || filepath.VolumeName(path) != "" || filepath.Clean(path) != path || path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator)) || seen[f.Path] || f.Size < 0 || len(f.SHA256) != 64 {
			return Result{State: Corrupt, Reason: fmt.Errorf("CEF_PUBLICATION_INVALID_FILE: %q", f.Path)}
		}
		seen[f.Path] = true
		full := filepath.Join(root, path)
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() || info.Size() != f.Size {
			return Result{State: Corrupt, Reason: fmt.Errorf("CEF_PUBLICATION_MISSING_FILE: %s", f.Path)}
		}
		file, err := os.Open(full)
		if err != nil {
			return Result{State: Corrupt, Reason: err}
		}
		h := sha256.New()
		_, copyErr := io.Copy(h, file)
		closeErr := file.Close()
		if copyErr != nil || closeErr != nil || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), f.SHA256) {
			return Result{State: Corrupt, Reason: fmt.Errorf("CEF_PUBLICATION_DIGEST_MISMATCH: %s", f.Path)}
		}
	}
	for _, path := range required {
		if !seen[path] {
			return Result{State: Corrupt, Reason: fmt.Errorf("CEF_PUBLICATION_MISSING_FILE: %s", path)}
		}
	}
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("CEF_PUBLICATION_LINK_REJECTED")
		}
		if entry.IsDir() || path == filepath.Join(root, Manifest) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if !seen[name] {
			return fmt.Errorf("CEF_PUBLICATION_UNLISTED_FILE: %s", name)
		}
		return nil
	}); err != nil {
		return Result{State: Corrupt, Reason: err}
	}
	return Result{State: Ready, Executable: filepath.Join(root, "dsh_cef_broker.exe")}
}
