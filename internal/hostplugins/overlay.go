package hostplugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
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
		if name == "automation" {
			for _, override := range extraEntries {
				if override["id"] == "cua-animations" && override["disabled"] == true {
					config = maps.Clone(config)
					config["officialVisuals"] = "true"
					break
				}
			}
		}
		entries = append(entries, map[string]any{
			"id": pkg.ID, "name": moduleURL(filepath.Join(pkg.Directory, "host.js")), "config": config,
		})
	}
	var overrides []any
	for _, entry := range extraEntries {
		if entry == nil {
			continue
		}
		if _, hasName := entry["name"]; hasName {
			entries = append(entries, entry)
		} else {
			overrides = append(overrides, entry)
		}
	}
	// JSON is valid YAML; the launcher consumes a patch-list overlay.
	patchList := make([]any, 0, 1+len(overrides))
	patchList = append(patchList, map[string]any{"insert": entries})
	patchList = append(patchList, overrides...)
	data, err := json.Marshal(patchList)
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

// OfficialCUAPatch returns the Cordis patch override that synchronizes DSH
// 0.3.0-rc.2+'s built-in dsh-web-app Computer Use toggle (`ui-cua.enabled`)
// with DSH Work's official Computer Control setting. Unsupported platforms or
// runtimes without dsh-web-app/cua.patch.yml return nil so startup never fails.
func OfficialCUAPatch(runtimePath string, enabled bool) []map[string]any {
	return officialCUAPatchForOS(runtimePath, runtime.GOOS, enabled)
}

func officialCUAPatchForOS(runtimePath, goos string, enabled bool) []map[string]any {
	if goos != "darwin" && goos != "windows" {
		return nil
	}
	path := builtInCUAPatchPath(runtimePath)
	if path == "" {
		return nil
	}
	rows := []map[string]any{
		{"id": "ui-cua", "config": map[string]any{"enabled": enabled}},
	}
	if enabled && workVisualsCompatible(path) {
		rows = append(rows, map[string]any{"id": "cua-animations", "disabled": true},
			map[string]any{"id": "app-cast", "disabled": true})
	}
	return rows
}

// Replace the two matching presentation providers together. Unknown runtime
// layouts keep their own visuals and never load a competing Work animator.
func workVisualsCompatible(path string) bool {
	var patches []struct {
		Insert []struct {
			ID     string
			Group  bool
			Config yaml.Node
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || yaml.Unmarshal(data, &patches) != nil {
		return false
	}
	for _, patch := range patches {
		for _, group := range patch.Insert {
			if group.ID != "cua-runtime" || !group.Group {
				continue
			}
			var entries []struct{ ID, Name string }
			if group.Config.Decode(&entries) != nil {
				return false
			}
			var animator, preview bool
			for _, e := range entries {
				switch e.ID {
				case "cua-animations":
					animator = e.Name == "@deepseek-ai/dsh-cua-animations"
				case "app-cast":
					preview = e.Name == "@deepseek-ai/dsh-app-cast"
				}
			}
			return animator && preview
		}
	}
	return false
}

func builtInCUAPatchPath(runtimePath string) string {
	if strings.TrimSpace(runtimePath) == "" {
		return ""
	}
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
			cuaPatch := filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh-web-app", "cua.patch.yml")
			if info, err := os.Stat(cuaPatch); err == nil && !info.IsDir() {
				return cuaPatch
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return ""
}
