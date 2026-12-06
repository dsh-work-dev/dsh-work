package pet

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/at-wat/ebml-go"
	"github.com/at-wat/ebml-go/webm"
)

// testCacheRoot returns parent/cache and restores write permission on the
// read-only cache tree before t.TempDir removes it; Unix cannot unlink
// entries inside a 0o500 directory.
func testCacheRoot(t *testing.T, parent string) string {
	t.Helper()
	root := filepath.Join(parent, "cache")
	t.Cleanup(func() {
		_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err == nil && entry.IsDir() {
				_ = os.Chmod(path, 0o700)
			}
			return nil
		})
	})
	return root
}

func TestMaterializePackagePrunesOldDigestsWithinBounds(t *testing.T) {
	cacheRoot := testCacheRoot(t, t.TempDir())
	keepFile := filepath.Join(cacheRoot, "keep-me.txt")
	if err := os.MkdirAll(cacheRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keepFile, []byte("do not remove"), 0o600); err != nil {
		t.Fatal(err)
	}

	paths := make([]string, 0, maxDigestCacheEntries+3)
	for index := 0; index < maxDigestCacheEntries+3; index++ {
		path, err := materializePackage(context.Background(), cacheRoot, cacheInventoryForTest(index, []byte{byte(index + 1)}))
		if err != nil {
			t.Fatalf("materializePackage(%d): %v", index, err)
		}
		paths = append(paths, path)
	}

	entries, err := os.ReadDir(cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	digestCount := 0
	for _, entry := range entries {
		if entry.IsDir() && isDigestCacheName(entry.Name()) {
			digestCount++
		}
	}
	if digestCount > maxDigestCacheEntries {
		t.Fatalf("digest cache contains %d entries, want at most %d", digestCount, maxDigestCacheEntries)
	}
	if _, err := os.Stat(paths[len(paths)-1]); err != nil {
		t.Fatalf("current digest was pruned: %v", err)
	}
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Fatalf("old digest still exists, err=%v", err)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("non-digest cache-root entry changed: %v", err)
	}
}

func TestCleanupDigestCacheEnforcesByteLimitAndRetainsCurrent(t *testing.T) {
	cacheRoot := testCacheRoot(t, t.TempDir())
	paths := make([]string, 0, 3)
	for index := 0; index < 3; index++ {
		path, err := materializePackage(context.Background(), cacheRoot, cacheInventoryForTest(index, []byte("x")))
		if err != nil {
			t.Fatalf("materializePackage(%d): %v", index, err)
		}
		paths = append(paths, path)
		stamp := time.Unix(int64(index+1), 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatalf("Chtimes(%q): %v", path, err)
		}
	}

	if err := cleanupDigestCacheWithLimits(cacheRoot, filepath.Base(paths[2]), 10, 1); err != nil {
		t.Fatalf("cleanupDigestCacheWithLimits: %v", err)
	}
	for index, path := range paths[:2] {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("old digest %d remains after byte pruning, err=%v", index, err)
		}
	}
	if _, err := os.Stat(paths[2]); err != nil {
		t.Fatalf("current digest was pruned by byte limit: %v", err)
	}
}

func TestCleanupDigestCacheSkipsNonCompliantEntriesAndStaysInsideRoot(t *testing.T) {
	root := t.TempDir()
	cacheRoot := testCacheRoot(t, root)
	outsideRoot := filepath.Join(root, "outside")
	if err := os.MkdirAll(cacheRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	outsideMarker := filepath.Join(outsideRoot, "marker.txt")
	if err := os.WriteFile(outsideMarker, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}

	nonDigestDir := filepath.Join(cacheRoot, "not-a-digest")
	if err := os.MkdirAll(nonDigestDir, 0o700); err != nil {
		t.Fatal(err)
	}
	nonDigestMarker := filepath.Join(nonDigestDir, "marker.txt")
	if err := os.WriteFile(nonDigestMarker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	uppercaseDigest := filepath.Join(cacheRoot, strings.Repeat("A", sha256.Size*2))
	if err := os.MkdirAll(uppercaseDigest, 0o700); err != nil {
		t.Fatal(err)
	}
	uppercaseMarker := filepath.Join(uppercaseDigest, "marker.txt")
	if err := os.WriteFile(uppercaseMarker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	regularDigest := filepath.Join(cacheRoot, strings.Repeat("b", sha256.Size*2))
	if err := os.WriteFile(regularDigest, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	oldPath, err := materializePackage(context.Background(), cacheRoot, cacheInventoryForTest(10, []byte("old")))
	if err != nil {
		t.Fatal(err)
	}
	currentPath, err := materializePackage(context.Background(), cacheRoot, cacheInventoryForTest(11, []byte("current")))
	if err != nil {
		t.Fatal(err)
	}
	oldStamp := time.Unix(1, 0)
	currentStamp := time.Unix(2, 0)
	if err := os.Chtimes(oldPath, oldStamp, oldStamp); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(currentPath, currentStamp, currentStamp); err != nil {
		t.Fatal(err)
	}

	symlinkDigest := filepath.Join(cacheRoot, strings.Repeat("c", sha256.Size*2))
	symlinkCreated := os.Symlink(outsideRoot, symlinkDigest) == nil
	if symlinkCreated {
		t.Cleanup(func() { _ = os.Remove(symlinkDigest) })
	}

	if err := cleanupDigestCacheWithLimits(cacheRoot, filepath.Base(currentPath), 1, 0); err != nil {
		t.Fatalf("cleanupDigestCacheWithLimits: %v", err)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("old compliant digest remains, err=%v", err)
	}
	if _, err := os.Stat(currentPath); err != nil {
		t.Fatalf("current compliant digest was removed: %v", err)
	}
	if _, err := os.Stat(nonDigestMarker); err != nil {
		t.Fatalf("non-digest directory changed: %v", err)
	}
	if _, err := os.Stat(uppercaseMarker); err != nil {
		t.Fatalf("uppercase digest directory changed: %v", err)
	}
	if _, err := os.Stat(regularDigest); err != nil {
		t.Fatalf("digest-looking regular file changed: %v", err)
	}
	if _, err := os.Stat(outsideMarker); err != nil {
		t.Fatalf("path outside cache root was affected: %v", err)
	}
	outsideDigest := filepath.Join(outsideRoot, strings.Repeat("d", sha256.Size*2))
	if err := os.MkdirAll(outsideDigest, 0o700); err != nil {
		t.Fatal(err)
	}
	outsideDigestMarker := filepath.Join(outsideDigest, "marker.txt")
	if err := os.WriteFile(outsideDigestMarker, []byte("outside digest"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeDigestCacheEntry(cacheRoot, digestCacheEntry{
		name: strings.Repeat("d", sha256.Size*2), path: outsideDigest,
	}); err == nil {
		t.Fatal("removeDigestCacheEntry accepted a path outside the cache root")
	}
	if _, err := os.Stat(outsideDigestMarker); err != nil {
		t.Fatalf("outside digest path was affected by rejected removal: %v", err)
	}
	if symlinkCreated {
		if _, err := os.Lstat(symlinkDigest); err != nil {
			t.Fatalf("digest-looking symlink was removed: %v", err)
		}
	}
}

func TestIsDigestCacheNameRequiresLowercaseSHA256Hex(t *testing.T) {
	tests := map[string]bool{
		strings.Repeat("a", sha256.Size*2):         true,
		strings.Repeat("A", sha256.Size*2):         false,
		strings.Repeat("a", sha256.Size*2-1):       false,
		strings.Repeat("g", sha256.Size*2):         false,
		"../" + strings.Repeat("a", sha256.Size*2): false,
	}
	for name, want := range tests {
		if got := isDigestCacheName(name); got != want {
			t.Errorf("isDigestCacheName(%q) = %v, want %v", name, got, want)
		}
	}
}

func cacheInventoryForTest(index int, data []byte) packageInventory {
	payload := append([]byte{byte(index)}, data...)
	return packageInventory{
		Source: PackageSource{Kind: SourceDshPets, Folder: "cache-test"},
		Files: map[string]packageFile{
			"asset.dat": {RelativePath: "asset.dat", Data: payload},
		},
		Ordered: []string{"asset.dat"},
	}
}

func videoFixture(t *testing.T, width uint64) []byte {
	t.Helper()
	var b bytes.Buffer
	doc := struct {
		EBML    webm.EBMLHeader
		Segment struct {
			Info   webm.Info
			Tracks webm.Tracks
		}
	}{}
	doc.EBML.DocType = "webm"
	doc.Segment.Info = webm.Info{TimecodeScale: 1000000, Duration: 1000}
	doc.Segment.Tracks.TrackEntry = []webm.TrackEntry{{TrackNumber: 1, TrackUID: 1, TrackType: 1, CodecID: "V_VP9", Video: &webm.Video{PixelWidth: width, PixelHeight: 36}}}
	if err := ebml.Marshal(&doc, &b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCommunityCatalogLoadsJSONCAndBoundsWebM(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "pets", "whale")
	if err := os.MkdirAll(filepath.Join(root, "webm"), 0700); err != nil {
		t.Fatal(err)
	}
	config := `{ // community package
 "pets":[{"id":"main","name":"Whale"}],
 "animations":{"idle":["breath"],"clicks":["wave"],"categories":[{"weight":10,"actions":["wave"]}],"events":{"workStatus":["breath","wave","breath","wave","wave","wave"]}},
 "animationWeights":{"idle":80,"turn":0,"move":0},
 }`
	if err := os.WriteFile(filepath.Join(root, "config.jsonc"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"breath", "wave"} {
		if err := os.WriteFile(filepath.Join(root, "webm", n+".webm"), videoFixture(t, 64), 0600); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := NewPetCatalog(CatalogConfig{CommunityHome: home, CacheRoot: testCacheRoot(t, home), HomeDir: func() (string, error) { return home, nil }, Env: func(string) string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := catalog.Refresh(context.Background())
	if err != nil || len(snapshot.Items) != 1 {
		t.Fatalf("catalog: %+v %v", snapshot, err)
	}
	d, err := catalog.Resolve(context.Background(), snapshot.Items[0].StableSourceKey)
	if err != nil {
		t.Fatal(err)
	}
	if d.Source.Profile != RendererWebM || d.Behavior == nil || d.States["working"].Track != "wave" || !d.States["working"].Loop {
		t.Fatalf("adaptation: %+v", d)
	}
	p := ProjectPlayback(d, "opaque")
	if !p.Video || p.Tracks["wave"][0].Width != 64 {
		t.Fatalf("playback: %+v", p)
	}
	if _, _, _, err := webmMetadata(videoFixture(t, MaxImageWidth+1)); err == nil {
		t.Fatal("oversized video accepted")
	}
	if err := os.Remove(filepath.Join(root, "webm", "wave.webm")); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Revalidate(context.Background(), snapshot.Items[0].StableSourceKey); err == nil {
		t.Fatal("missing declared media accepted")
	}
}

func TestClickRestoresWorkAndIdleRespectsVisibility(t *testing.T) {
	now := time.Unix(100, 0)
	d := runtimeTestDefinition()
	d.Actions["wave"] = ActionSpec{Track: "attention", Fallback: "idle", Interruptible: true}
	r := NewRuntime(RuntimeConfig{Clock: func() time.Time { return now }, Random: func() float64 { return .99 }})
	if err := r.Start(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	_ = r.Dispatch(PetInputEvent{Type: "task.working"})
	_ = r.Dispatch(PetInputEvent{Type: "click"})
	if s := r.Snapshot(now); s.BaseState != BaseWorking || s.Action != "wave" {
		t.Fatalf("click: %+v", s)
	}
	now = now.Add(200 * time.Millisecond)
	if s := r.Snapshot(now); s.TrackID != "working" || s.Action != "" {
		t.Fatalf("did not resume work: %+v", s)
	}
	_ = r.Dispatch(PetInputEvent{Type: "host.ready"})
	r.Snapshot(now)
	now = now.Add(30 * time.Second)
	if s := r.Snapshot(now); s.Action != "wave" {
		t.Fatalf("idle did not vary: %+v", s)
	}
	r.SetHidden(true)
	_ = r.Dispatch(PetInputEvent{Type: "click"})
	r.SetHidden(false)
	r.SetReducedMotion(true)
	now = now.Add(time.Hour)
	_ = r.Dispatch(PetInputEvent{Type: "click"})
	if s := r.Snapshot(now); s.Action != "" || !s.ReducedMotion {
		t.Fatalf("reduced motion: %+v", s)
	}
}
