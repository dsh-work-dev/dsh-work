//go:build darwin && cgo

package macowner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/local/dsh-work/internal/embeddedbrowser/distribution"
)

const installedManifest = "dsh-cef-publication.json"
const installedBrowser = "Frameworks/DSHWorkBrowser.app"
const workBundleID = "com.local.dsh-work"
const workExecutable = "dsh-work"

// OpenInstalledPublication opens the browser sealed inside the running app's
// signed bundle. All paths are relative to Contents so the app can move.
func OpenInstalledPublication(ctx context.Context, executable string) (Publication, error) {
	var publication Publication
	executable, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return publication, err
	}
	macOS := filepath.Dir(executable)
	contents := filepath.Dir(macOS)
	app := filepath.Dir(contents)
	if filepath.Base(macOS) != "MacOS" || filepath.Base(contents) != "Contents" || filepath.Ext(app) != ".app" {
		return publication, os.ErrNotExist
	}
	manifest := filepath.Join(contents, "Resources", installedManifest)
	if _, err = os.Lstat(manifest); err != nil {
		return publication, err
	}
	if resolved, err := filepath.EvalSymlinks(manifest); err != nil || resolved != manifest {
		return publication, errors.New("installed CEF resource path rejected")
	}
	// Verify the outer seal before trusting its manifest or any nested code.
	if err = exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", app).Run(); err != nil {
		return publication, errors.New("installed CEF host signature rejected")
	}
	if err = readPublication(manifest, &publication); err != nil {
		return publication, err
	}
	if publication.App != installedBrowser {
		return publication, errors.New("installed CEF bundle path rejected")
	}
	expected := []string{"", " (Alerts)", " (GPU)", " (Plugin)", " (Renderer)"}
	helpers := make([]string, 0, len(expected))
	for _, suffix := range expected {
		name := browserExecutable + " Helper" + suffix
		helpers = append(helpers, filepath.Join(installedBrowser, "Contents", "Frameworks", name+".app", "Contents", "MacOS", name))
	}
	slices.Sort(helpers)
	slices.Sort(publication.Helpers)
	if !slices.Equal(publication.Helpers, helpers) {
		return publication, errors.New("installed CEF helper layout rejected")
	}
	paths := []*string{&publication.App, &publication.Executable, &publication.Owner}
	for i := range publication.Helpers {
		paths = append(paths, &publication.Helpers[i])
	}
	for _, path := range paths {
		if !filepath.IsLocal(*path) || filepath.Clean(*path) != *path {
			return publication, errors.New("installed CEF component path rejected")
		}
		*path = filepath.Join(contents, *path)
		if resolved, err := filepath.EvalSymlinks(*path); err != nil || resolved != *path {
			return publication, errors.New("installed CEF component path rejected")
		}
	}
	publication, err = verifyPublication(ctx, publication)
	if err != nil {
		return publication, err
	}
	if publication.InstalledOwner == "" {
		return publication, nil
	}
	plist := filepath.Join(contents, "Info.plist")
	identifier, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", plist).Output()
	if err != nil || strings.TrimSpace(string(identifier)) != workBundleID || publication.InstalledOwner != workExecutable {
		return Publication{}, errors.New("installed CEF host identity rejected")
	}
	host := filepath.Join(macOS, workExecutable)
	info, err := os.Lstat(host)
	if err != nil || !info.Mode().IsRegular() {
		return Publication{}, errors.New("installed CEF host entry point rejected")
	}
	publication.hostOwner = host
	return publication, nil
}

// OpenHostPublication shares the installed locator with isolated preview runs.
func OpenHostPublication(ctx context.Context, previewManifest string) (Publication, error) {
	executable, err := os.Executable()
	if err != nil {
		return Publication{}, err
	}
	publication, err := OpenInstalledPublication(ctx, executable)
	if errors.Is(err, os.ErrNotExist) && previewManifest != "" {
		return OpenPublication(ctx, previewManifest)
	}
	return publication, err
}

// OpenManagedPublication opens a managed macOS CEF component referenced by
// <CacheRoot>/components/embedded-cef/current.json, verifying the pointer's
// manifest SHA-256, component path confinement, and strict code signature.
func OpenManagedPublication(ctx context.Context, cacheRoot string) (Publication, error) {
	dir, pointer, err := distribution.ResolveManagedPointer(cacheRoot)
	if err != nil {
		return Publication{}, err
	}
	return VerifyManagedDirectory(ctx, dir, pointer.ManifestSHA256)
}

// VerifyManagedDirectory verifies an extracted managed macOS CEF release
// directory before or after pointer activation, checking its manifest SHA-256,
// path confinement, and strict code signature.
func VerifyManagedDirectory(ctx context.Context, dir, expectedManifestSHA256 string) (Publication, error) {
	var publication Publication
	canonicalDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return publication, err
	}
	manifest := filepath.Join(canonicalDir, distribution.Manifest)
	info, err := os.Lstat(manifest)
	if err != nil {
		return publication, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() > 65536 {
		return publication, errors.New("managed CEF publication manifest rejected")
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		return publication, err
	}
	digest := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), expectedManifestSHA256) {
		return publication, errors.New("managed CEF publication manifest digest mismatch")
	}
	if err := json.Unmarshal(data, &publication); err != nil {
		return publication, err
	}
	paths := []*string{&publication.App, &publication.Executable, &publication.Owner}
	for i := range publication.Helpers {
		paths = append(paths, &publication.Helpers[i])
	}
	for _, path := range paths {
		if !filepath.IsLocal(*path) || filepath.Clean(*path) != *path {
			return publication, errors.New("managed CEF component path rejected")
		}
		joined := filepath.Join(canonicalDir, *path)
		resolved, err := filepath.EvalSymlinks(joined)
		if err != nil || resolved != joined {
			return publication, errors.New("managed CEF component path rejected")
		}
		*path = resolved
	}
	return verifyPublication(ctx, publication)
}
