package desktopapp

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/local/dsh-work/internal/embeddedbrowser/distribution"
	"github.com/local/dsh-work/internal/version"
)

var (
	publicationMu        sync.Mutex
	publicationLoaded    bool
	publicationResult    distribution.Result
	embeddedCacheRootDir string
)

func setEmbeddedCacheRoot(cacheRoot string) {
	publicationMu.Lock()
	changed := embeddedCacheRootDir != cacheRoot
	embeddedCacheRootDir = cacheRoot
	if changed {
		publicationLoaded = false
	}
	publicationMu.Unlock()
	if changed {
		invalidateMacPublication()
	}
}

func embeddedCacheRoot() string {
	publicationMu.Lock()
	defer publicationMu.Unlock()
	return embeddedCacheRootDir
}

func invalidateEmbeddedPublication() {
	publicationMu.Lock()
	publicationLoaded = false
	publicationMu.Unlock()
	invalidateMacPublication()
}

// The checkpoint override is confined to its explicit development gate.
// Formal builds resolve only the application-owned or managed publication.
func embeddedPublication() distribution.Result {
	publicationMu.Lock()
	if publicationLoaded {
		result := publicationResult
		publicationMu.Unlock()
		return result
	}
	publicationMu.Unlock()

	result := inspectEmbeddedPublication()

	publicationMu.Lock()
	if !publicationLoaded {
		publicationResult = result
		publicationLoaded = true
	} else {
		result = publicationResult
	}
	publicationMu.Unlock()
	return result
}

func inspectEmbeddedPublication() distribution.Result {
	if runtime.GOOS == "darwin" {
		return inspectDarwinPublication()
	}
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return distribution.Result{State: distribution.UnsupportedPlatform}
	}
	exe, err := os.Executable()
	if err != nil {
		return distribution.Result{State: distribution.Corrupt, Reason: err}
	}
	// The Windows installer binds the exact publication digest into the host.
	// When the bundled copy is absent, fall back to a verified managed component.
	result := distribution.Inspect(exe, version.String(), runtime.GOARCH, version.CEFPublicationSHA256)
	if result.State == distribution.Missing {
		if cacheRoot := embeddedCacheRoot(); cacheRoot != "" {
			if managed := distribution.InspectManaged(cacheRoot, version.String(), runtime.GOARCH); managed.State != distribution.Missing {
				return managed
			}
		}
	}
	return result
}

func embeddedExecutable() string {
	if embeddedDevelopmentRoot() != "" {
		return embeddedDevelopmentExecutable()
	}
	result := embeddedPublication()
	if result.State != distribution.Ready {
		return ""
	}
	return result.Executable
}

func embeddedRuntimeReady() bool { return embeddedExecutable() != "" }

func embeddedExpectedUserData() string {
	if root := embeddedDevelopmentRoot(); root != "" {
		return filepath.Join(root, "data")
	}
	return ""
}
