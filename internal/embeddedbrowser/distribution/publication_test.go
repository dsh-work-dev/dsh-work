package distribution

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectPublication(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "dsh-work.exe")
	if got := Inspect(exe, "0.3.0", "amd64", ""); got.State != Missing {
		t.Fatal(got)
	}
	dir := filepath.Join(root, Directory)
	if err := os.MkdirAll(filepath.Join(dir, "locales"), 0700); err != nil {
		t.Fatal(err)
	}
	pub := Publication{SchemaVersion: 1, AppVersion: "0.3.0", CEFVersion: CEFVersion, Architecture: "amd64"}
	for _, name := range required {
		data := []byte(name)
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), data, 0600); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(data)
		pub.Files = append(pub.Files, File{Path: name, Size: int64(len(data)), SHA256: hex.EncodeToString(h[:])})
	}
	write := func() string {
		data, err := json.Marshal(pub)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, Manifest), data, 0600); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(data)
		return hex.EncodeToString(h[:])
	}
	anchor := write()
	if got := Inspect(exe, "0.3.0", "amd64", anchor); got.State != Ready || got.Executable != filepath.Join(dir, "dsh_cef_broker.exe") {
		t.Fatal(got)
	}
	if got := Inspect(exe, "0.2.9", "amd64", anchor); got.State != Incompatible {
		t.Fatal(got)
	}
	if got := Inspect(exe, "0.3.0", "arm64", anchor); got.State != Incompatible {
		t.Fatal(got)
	}
	if err := os.WriteFile(filepath.Join(dir, "unlisted.pak"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(exe, "0.3.0", "amd64", anchor); got.State != Corrupt {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(dir, "unlisted.pak")); err != nil {
		t.Fatal(err)
	}
	// Rehashing a replacement DLL and rewriting the adjacent manifest cannot
	// change the digest already compiled into the application executable.
	newDLL := []byte("replacement")
	if err := os.WriteFile(filepath.Join(dir, "libcef.dll"), newDLL, 0600); err != nil {
		t.Fatal(err)
	}
	for i := range pub.Files {
		if pub.Files[i].Path == "libcef.dll" {
			h := sha256.Sum256(newDLL)
			pub.Files[i].Size = int64(len(newDLL))
			pub.Files[i].SHA256 = hex.EncodeToString(h[:])
		}
	}
	write()
	if got := Inspect(exe, "0.3.0", "amd64", anchor); got.State != Corrupt {
		t.Fatal(got)
	}
	anchor = write()
	if err := os.Remove(filepath.Join(dir, "libcef.dll")); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(exe, "0.3.0", "amd64", anchor); got.State != Corrupt {
		t.Fatal(got)
	}
	pub.Files[0].Path = "../escape"
	anchor = write()
	if got := Inspect(exe, "0.3.0", "amd64", anchor); got.State != Corrupt {
		t.Fatal(got)
	}
}

func TestAdmitProfileRejectsUnknownOrDifferentEngine(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile")
	if err := AdmitProfile(profile); err != nil {
		t.Fatal(err)
	}
	if err := AdmitProfile(profile); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, profileMarker), []byte(`{"cefVersion":"older"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := AdmitProfile(profile); err == nil {
		t.Fatal("older engine accepted")
	}
	unknown := filepath.Join(t.TempDir(), "unknown")
	if err := os.Mkdir(unknown, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unknown, "Cookies"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := AdmitProfile(unknown); err == nil {
		t.Fatal("unversioned data accepted")
	}
	if _, err := os.Stat(filepath.Join(unknown, "Cookies")); err != nil {
		t.Fatal(err)
	}
}

func TestProfileAdmissionRecoversInterruptedMarkerWrite(t *testing.T) {
	for _, test := range []struct {
		name, suffix               string
		directory, cookies, reject bool
	}{
		{name: "staging file only", suffix: "327680001"},
		{name: "staging file and browser data", suffix: "327680001", cookies: true, reject: true},
		{name: "staging directory", suffix: "327680001", directory: true, reject: true},
		{name: "unrecognized staging name", suffix: "backup", reject: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			profile := t.TempDir()
			stage := filepath.Join(profile, profileMarkerStagePrefix+test.suffix)
			if test.directory {
				if err := os.Mkdir(stage, 0700); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.WriteFile(stage, []byte(`{"cefVersion":`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if test.cookies {
				if err := os.WriteFile(filepath.Join(profile, "Cookies"), []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}

			err := AdmitProfile(profile)
			if test.reject {
				if err == nil || err.Error() != "CEF_PROFILE_ENGINE_UNKNOWN" {
					t.Fatalf("unknown profile data was not rejected: %v", err)
				}
				if _, statErr := os.Stat(filepath.Join(profile, profileMarker)); !os.IsNotExist(statErr) {
					t.Fatalf("unexpected profile marker after rejection: %v", statErr)
				}
				if test.cookies {
					data, err := os.ReadFile(filepath.Join(profile, "Cookies"))
					if err != nil || string(data) != "keep" {
						t.Fatalf("browser data changed after rejection: %q (%v)", data, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := readProfileIdentity(profile); err != nil {
				t.Fatalf("recovered profile identity: %v", err)
			}
		})
	}
}

func TestInspectManagedPublication(t *testing.T) {
	writeManagedFixture := func(t *testing.T, cacheRoot, revision, relDir string) (string, string) {
		t.Helper()
		base := filepath.Join(cacheRoot, ManagedComponentsDir, Directory)
		target := filepath.Join(base, filepath.FromSlash(relDir))
		if err := os.MkdirAll(filepath.Join(target, "locales"), 0700); err != nil {
			t.Fatal(err)
		}
		pub := Publication{SchemaVersion: 1, AppVersion: "0.3.0", CEFVersion: CEFVersion, Architecture: "amd64"}
		for _, name := range required {
			data := []byte("managed-" + name)
			if err := os.WriteFile(filepath.Join(target, filepath.FromSlash(name)), data, 0600); err != nil {
				t.Fatal(err)
			}
			h := sha256.Sum256(data)
			pub.Files = append(pub.Files, File{Path: name, Size: int64(len(data)), SHA256: hex.EncodeToString(h[:])})
		}
		manifestData, err := json.Marshal(pub)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, Manifest), manifestData, 0600); err != nil {
			t.Fatal(err)
		}
		manifestHash := sha256.Sum256(manifestData)
		digest := hex.EncodeToString(manifestHash[:])
		pointerData, err := json.Marshal(ManagedPointer{Revision: revision, Directory: relDir, ManifestSHA256: digest})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, ManagedPointerFile), pointerData, 0600); err != nil {
			t.Fatal(err)
		}
		canonicalTarget, err := filepath.EvalSymlinks(target)
		if err != nil {
			t.Fatal(err)
		}
		return canonicalTarget, digest
	}

	t.Run("missing store", func(t *testing.T) {
		if got := InspectManaged(t.TempDir(), "0.3.0", "amd64"); got.State != Missing {
			t.Fatalf("missing store state = %+v, want Missing", got)
		}
	})

	t.Run("valid managed store", func(t *testing.T) {
		cacheRoot := t.TempDir()
		target, _ := writeManagedFixture(t, cacheRoot, "rev-1", "rev-1")
		got := InspectManaged(cacheRoot, "0.3.0", "amd64")
		wantExe := filepath.Join(target, "dsh_cef_broker.exe")
		if got.State != Ready || got.Executable != wantExe {
			t.Fatalf("valid managed store = %+v, want Ready (%s)", got, wantExe)
		}
	})

	t.Run("corrupted manifest digest", func(t *testing.T) {
		cacheRoot := t.TempDir()
		writeManagedFixture(t, cacheRoot, "rev-1", "rev-1")
		base := filepath.Join(cacheRoot, ManagedComponentsDir, Directory)
		badPointer, _ := json.Marshal(ManagedPointer{
			Revision:       "rev-1",
			Directory:      "rev-1",
			ManifestSHA256: "0000000000000000000000000000000000000000000000000000000000000000",
		})
		if err := os.WriteFile(filepath.Join(base, ManagedPointerFile), badPointer, 0600); err != nil {
			t.Fatal(err)
		}
		if got := InspectManaged(cacheRoot, "0.3.0", "amd64"); got.State != Corrupt {
			t.Fatalf("corrupted digest state = %+v, want Corrupt", got)
		}
	})

	t.Run("path traversal rejected", func(t *testing.T) {
		for _, badDir := range []string{"../escape", "rev-1/../../escape", "/abs/path", `rev-1\sub`, "."} {
			cacheRoot := t.TempDir()
			_, digest := writeManagedFixture(t, cacheRoot, "rev-1", "rev-1")
			base := filepath.Join(cacheRoot, ManagedComponentsDir, Directory)
			badPointer, _ := json.Marshal(ManagedPointer{Revision: "rev-1", Directory: badDir, ManifestSHA256: digest})
			if err := os.WriteFile(filepath.Join(base, ManagedPointerFile), badPointer, 0600); err != nil {
				t.Fatal(err)
			}
			if got := InspectManaged(cacheRoot, "0.3.0", "amd64"); got.State != Corrupt {
				t.Fatalf("directory %q state = %+v, want Corrupt", badDir, got)
			}
		}
	})

	t.Run("symlink pointer rejected", func(t *testing.T) {
		cacheRoot := t.TempDir()
		writeManagedFixture(t, cacheRoot, "rev-1", "rev-1")
		base := filepath.Join(cacheRoot, ManagedComponentsDir, Directory)
		pointerPath := filepath.Join(base, ManagedPointerFile)
		realCopy := filepath.Join(base, "real-current.json")
		if err := os.Rename(pointerPath, realCopy); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realCopy, pointerPath); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if got := InspectManaged(cacheRoot, "0.3.0", "amd64"); got.State != Corrupt {
			t.Fatalf("symlink pointer state = %+v, want Corrupt", got)
		}
	})
}
