package hostplugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

// Overlay owns the per-launch core overlay that mounts every host plugin
// without editing the user's profile. The plugin files are installed once per
// process; each launch only writes the small patch that carries that
// generation's configuration. One Worker generation runs at a time, so a new
// patch replaces the previous one.
type Overlay struct {
	root    string
	version string
	install func(root, version string) (map[string]Package, error)

	mu       sync.Mutex
	packages map[string]Package
}

var safeGeneration = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

// NewOverlay keeps installed plugins and launch patches below root.
func NewOverlay(root, version string) *Overlay {
	return &Overlay{root: root, version: version, install: Install}
}

// Prepare installs this application version's plugins and writes the patch
// that inserts them for generation. configs holds each plugin's per-launch
// configuration by package name (shell, account, pet). extraEntries appends
// optional runtime-provided Cordis entries to the same launch overlay.
func (o *Overlay) Prepare(generation string, configs map[string]map[string]string, extraEntries ...map[string]any) (string, error) {
	if !safeGeneration.MatchString(generation) {
		return "", errors.New("host plugin overlay needs a safe generation")
	}
	root, err := filepath.Abs(o.root)
	if err != nil {
		return "", fmt.Errorf("resolve host plugin root: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("create host plugin root: %w", err)
	}
	packages, err := o.installed(root)
	if err != nil {
		return "", err
	}
	entries := make([]any, 0, len(packageNames)+len(extraEntries))
	for _, name := range packageNames {
		pkg, ok := packages[name]
		if !ok {
			return "", fmt.Errorf("host plugin %s is unavailable", name)
		}
		config := configs[name]
		if config == nil {
			config = map[string]string{}
		}
		entries = append(entries, map[string]any{
			"id": pkg.ID, "name": moduleURL(filepath.Join(pkg.Directory, "host.js")), "config": config,
		})
	}
	for _, entry := range extraEntries {
		if entry != nil {
			entries = append(entries, entry)
		}
	}
	// JSON is valid YAML; the launcher consumes a patch-list overlay.
	data, err := json.Marshal([]any{map[string]any{"insert": entries}})
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, "launch-"+generation+".patch.yml")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", fmt.Errorf("write host plugin overlay: %w", err)
	}
	removeOtherPatches(root, path)
	return path, nil
}

// installed installs and verifies the plugins on first use, then removes
// plugin versions this process does not use.
func (o *Overlay) installed(root string) (map[string]Package, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.packages != nil {
		return o.packages, nil
	}
	packages, err := o.install(root, o.version)
	if err != nil {
		return nil, fmt.Errorf("install host plugins: %w", err)
	}
	removeOtherVersions(root, o.version, filepath.Dir(packages[packageNames[0]].Directory))
	o.packages = packages
	return packages, nil
}

// Removal is best effort: a locked file is retried on the next launch.
func removeOtherPatches(root, currentPatch string) {
	patches, err := filepath.Glob(filepath.Join(root, "launch-*.patch.yml"))
	if err != nil {
		return
	}
	for _, patch := range patches {
		if patch != currentPatch {
			_ = os.Remove(patch)
		}
	}
}

func removeOtherVersions(root, currentVersion, currentDigestDir string) {
	versions, err := os.ReadDir(filepath.Join(root, "versions"))
	if err != nil {
		return
	}
	for _, version := range versions {
		versionDir := filepath.Join(root, "versions", version.Name())
		digests, err := os.ReadDir(versionDir)
		if err != nil {
			continue
		}
		for _, digest := range digests {
			candidate := filepath.Join(versionDir, digest.Name())
			if candidate != currentDigestDir {
				_ = os.RemoveAll(candidate)
			}
		}
		if version.Name() != currentVersion {
			_ = os.Remove(versionDir)
		}
	}
}

func moduleURL(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// OfficialCUAEntries returns the official DSH CUA Cordis overlay entries when
// running on macOS or Windows and the resolved DSH runtime provides the CUA
// bundle and platform provider packages. Older DSH runtimes or unsupported
// platforms return nil so startup never fails.
func OfficialCUAEntries(runtimePath string) []map[string]any {
	return officialCUAEntriesForOS(runtimePath, runtime.GOOS)
}

// officialCUAProvider is one platform provider package a DSH runtime can ship.
// The default node id follows the package name; the runtime's own bundle patch
// overrides it, because the macOS provider was renamed and re-addressed
// between runtime lines (dsh-experimental-cua-macos under "cua" in the 0.2.2
// line, dsh-cua-macos under "cua-macos" from 0.2.3-alpha).
type officialCUAProvider struct {
	id     string
	pkg    string
	inject []string
}

func officialCUAEntriesForOS(runtimePath, goos string) []map[string]any {
	var providers []officialCUAProvider
	switch goos {
	case "darwin":
		providers = []officialCUAProvider{
			{id: "cua-macos", pkg: "dsh-cua-macos"},
			{id: "cua", pkg: "dsh-experimental-cua-macos"},
		}
	case "windows":
		providers = []officialCUAProvider{{id: "cua-windows", pkg: "dsh-cua-windows"}}
	default:
		return nil
	}
	scope, provider, ok := resolveOfficialCUA(runtimePath, providers)
	if !ok {
		return nil
	}
	if entry, found := bundlePatchEntryFor(scope, "@deepseek-ai/"+provider.pkg); found {
		if entry.id != "" {
			provider.id = entry.id
		}
		provider.inject = entry.inject
	}
	providerEntry := map[string]any{
		"id": provider.id, "name": "@deepseek-ai/" + provider.pkg,
		"config": map[string]any{"agentPreset": false},
	}
	if len(provider.inject) > 0 {
		providerEntry["inject"] = provider.inject
	}
	return []map[string]any{
		{"id": "cua-provider-registry", "name": "@deepseek-ai/dsh-computer-use"},
		providerEntry,
		{"id": "ui-cua", "name": "@deepseek-ai/dsh-cua"},
	}
}

// resolveOfficialCUA returns the @deepseek-ai scope that holds the CUA bundle
// together with the first provider package this platform can mount.
func resolveOfficialCUA(runtimePath string, providers []officialCUAProvider) (string, officialCUAProvider, bool) {
	if strings.TrimSpace(runtimePath) == "" {
		return "", officialCUAProvider{}, false
	}
	base := []string{"dsh-cua-bundle", "dsh-computer-use", "dsh-cua"}
	candidates := []string{runtimePath}
	if resolved, err := filepath.EvalSymlinks(runtimePath); err == nil && resolved != runtimePath {
		candidates = append(candidates, resolved)
	}
	for _, candidate := range candidates {
		dir := candidate
		if info, err := os.Stat(dir); err == nil && !info.IsDir() {
			dir = filepath.Dir(dir)
		} else if err != nil {
			dir = filepath.Dir(dir)
		}
		for range 8 {
			if hasDeepSeekPackages(dir, base) {
				for _, provider := range providers {
					if hasDeepSeekPackages(dir, []string{provider.pkg}) {
						return filepath.Join(dir, "node_modules", "@deepseek-ai"), provider, true
					}
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", officialCUAProvider{}, false
}

// bundlePatchEntry is one Cordis node declared by a runtime's own bundle patch.
type bundlePatchEntry struct {
	id     string
	name   string
	inject []string
}

// bundlePatchEntryFor reads the runtime's @deepseek-ai/dsh-cua-bundle patch so
// the overlay mounts a provider under the node id and injections that runtime
// expects. A missing or unreadable patch keeps the package-name defaults.
func bundlePatchEntryFor(scope, packageName string) (bundlePatchEntry, bool) {
	data, err := os.ReadFile(filepath.Join(scope, "dsh-cua-bundle", "cordis.patch.yml"))
	if err != nil {
		return bundlePatchEntry{}, false
	}
	for _, entry := range parseBundlePatch(string(data)) {
		if entry.name == packageName {
			return entry, true
		}
	}
	return bundlePatchEntry{}, false
}

// parseBundlePatch reads the flat list items of a bundle patch; nested config
// keys never reach the id, name and inject fields this overlay mirrors.
func parseBundlePatch(text string) []bundlePatchEntry {
	var entries []bundlePatchEntry
	var current *bundlePatchEntry
	flush := func() {
		if current != nil {
			entries = append(entries, *current)
			current = nil
		}
	}
	injectBlock := false
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "- "))
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			if injectBlock && current != nil && strings.HasPrefix(strings.TrimSpace(raw), "- ") {
				current.inject = append(current.inject, unquoteScalar(line))
				continue
			}
			injectBlock = false
			continue
		}
		injectBlock = false
		switch strings.TrimSpace(key) {
		case "id":
			flush()
			current = &bundlePatchEntry{id: unquoteScalar(value)}
		case "name":
			if current == nil {
				current = &bundlePatchEntry{}
			}
			current.name = unquoteScalar(value)
		case "inject":
			if current == nil {
				continue
			}
			if items := parseInlineList(value); len(items) > 0 {
				current.inject = items
			} else {
				injectBlock = true
			}
		}
	}
	flush()
	return entries
}

func parseInlineList(value string) []string {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
		return nil
	}
	var items []string
	for _, item := range strings.Split(value[1:len(value)-1], ",") {
		if item = unquoteScalar(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

func unquoteScalar(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 {
		if quote := value[0]; (quote == '\'' || quote == '"') && value[len(value)-1] == quote {
			return value[1 : len(value)-1]
		}
	}
	return value
}

func hasDeepSeekPackages(runtimeDir string, names []string) bool {
	scope := filepath.Join(runtimeDir, "node_modules", "@deepseek-ai")
	for _, name := range names {
		info, err := os.Stat(filepath.Join(scope, name))
		if err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}
