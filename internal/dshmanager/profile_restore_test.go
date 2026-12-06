package dshmanager

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/local/dsh-work/internal/lifecycle"
)

func TestProfileExportIsPortableAndIndependentOfLocalBackups(t *testing.T) {
	m := newTestManager(t)
	m.config.ProfileCatalog = testProfileCatalog{definitions: []ProfileDefinition{{Name: "web"}}}
	ctx := context.Background()
	ref := ProfileRef{DataDirectoryID: "dsh-work", Name: "web"}
	profile := filepath.Join(m.config.DataDirectories[0].Path, "profiles", ref.Name)
	if err := os.WriteFile(filepath.Join(profile, "package.json"), []byte(`{"name":"portable"}`), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "profile.zip")
	if err := m.ExportProfile(ctx, ref, output); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(profile, profileBackupFolder)); !os.IsNotExist(err) {
		t.Fatal("export created a local backup")
	}
	result, err := m.ImportProfileBackup(ctx, ref.DataDirectoryID, output)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(m.config.DataDirectories[0].Path, "profiles", result.Profile.Name, "package.json"))
	if err != nil || string(data) != `{"name":"portable"}` {
		t.Fatalf("imported content = %s, %v", data, err)
	}
	before, _ := os.ReadFile(output)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	assertFailureCode(t, m.ExportProfile(cancelled, ref, output), lifecycle.ErrorCancelled)
	after, _ := os.ReadFile(output)
	if string(before) != string(after) {
		t.Fatal("cancelled export changed existing file")
	}
	if err := m.ExportProfile(ctx, ref, filepath.Join(profile, "recursive.zip")); err == nil {
		t.Fatal("export inside its own source accepted")
	}
	if _, err := m.DeleteProfile(ctx, ProfileDeleteRequest{Profile: result.Profile}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(output); err != nil {
		t.Fatalf("profile deletion removed external export: %v", err)
	}
}

func TestProfileBackupsFollowOwnerAndDelete(t *testing.T) {
	for _, rename := range []bool{false, true} {
		t.Run(map[bool]string{false: "delete-legacy", true: "rename-then-delete"}[rename], func(t *testing.T) {
			m := newTestManager(t)
			m.config.ProfileCatalog = testProfileCatalog{definitions: []ProfileDefinition{{Name: "web"}}}
			ctx := context.Background()
			home := m.config.DataDirectories[0].Path
			web := ProfileRef{DataDirectoryID: "dsh-work", Name: "web"}
			if err := os.WriteFile(filepath.Join(home, "profiles", "web", "package.json"), []byte(`{}`), 0600); err != nil {
				t.Fatal(err)
			}
			other, err := m.BackupProfile(ctx, ProfileBackupRequest{Profile: web})
			if err != nil {
				t.Fatal(err)
			}
			clone, err := m.CloneProfile(ctx, ProfileCloneRequest{Profile: web})
			if err != nil {
				t.Fatal(err)
			}
			owner := clone.Profile
			inherited, err := m.ListProfileBackups(ctx, owner)
			if err != nil || len(inherited) != 0 {
				t.Fatalf("clone inherited history: %#v %v", inherited, err)
			}
			backup, err := m.BackupProfile(ctx, ProfileBackupRequest{Profile: owner})
			if err != nil {
				t.Fatal(err)
			}
			backupPath := filepath.Join(home, "profiles", owner.Name, profileBackupFolder, backup.FileName)
			archive, err := zip.OpenReader(backupPath)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range archive.File {
				if strings.Contains(entry.Name, profileBackupFolder) {
					t.Fatal("backup includes backup history")
				}
			}
			archive.Close()
			legacy := filepath.Join(home, "profile-backups")
			if err := os.MkdirAll(legacy, 0700); err != nil {
				t.Fatal(err)
			}
			legacyFile := filepath.Join(legacy, backup.FileName)
			if err := os.Rename(backupPath, legacyFile); err != nil {
				t.Fatal(err)
			}
			if rename {
				if _, err := m.RenameProfile(ctx, ProfileRenameRequest{Profile: owner, NewName: "renamed"}); err != nil {
					t.Fatal(err)
				}
				owner.Name = "renamed"
				backups, err := m.ListProfileBackups(ctx, owner)
				if err != nil || len(backups) != 1 || backups[0].Profile != owner {
					t.Fatalf("renamed history: %#v %v", backups, err)
				}
				if _, err := m.RestoreProfileBackup(ctx, ProfileRestoreRequest{DataDirectoryID: owner.DataDirectoryID, ProfileName: owner.Name, FileName: backup.FileName}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := m.DeleteProfile(ctx, ProfileDeleteRequest{Profile: owner}); err != nil {
				t.Fatal(err)
			}
			for _, removed := range []string{legacyFile, filepath.Join(home, "profiles", owner.Name)} {
				if _, err := os.Stat(removed); !os.IsNotExist(err) {
					t.Fatalf("deleted owner retained %s: %v", removed, err)
				}
			}
			if _, err := os.Stat(filepath.Join(home, "profiles", web.Name, profileBackupFolder, other.FileName)); err != nil {
				t.Fatalf("another profile's backup was affected: %v", err)
			}
		})
	}
}

func TestListProfileBackupsWhileProfileIsBeingCreated(t *testing.T) {
	m := newTestManager(t)
	ctx := context.Background()
	ref := ProfileRef{DataDirectoryID: "dsh-work", Name: "pending-profile"}
	directory := filepath.Join(m.config.DataDirectories[0].Path, "profiles", ref.Name)
	backups, err := m.ListProfileBackups(ctx, ref)
	if err != nil || backups == nil || len(backups) != 0 {
		t.Fatalf("backups before profile creation = %#v, %v", backups, err)
	}
	if _, err := os.Lstat(directory); !os.IsNotExist(err) {
		t.Fatalf("listing modified the absent profile: %v", err)
	}
	_, err = m.ProfileBackupDirectory(ctx, ref)
	assertFailureCode(t, err, lifecycle.ErrorProfileBackupFailed)
}

func TestProfileBackupRestoreRoundTripPreservesSource(t *testing.T) {
	m := newTestManager(t)
	m.config.ProfileCatalog = testProfileCatalog{definitions: []ProfileDefinition{{Name: "web"}}}
	ctx := context.Background()
	ref := ProfileRef{DataDirectoryID: "dsh-work", Name: "web"}
	home := m.config.DataDirectories[0].Path
	source := filepath.Join(home, "profiles", "web", "package.json")
	if err := os.WriteFile(source, []byte(`{"name":"working","dependencies":{"plugin":"1.0.0"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	backup, err := m.BackupProfile(ctx, ProfileBackupRequest{Profile: ref})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte(`{"name":"changed"}`), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := m.ListProfileBackups(ctx, ref)
	if err != nil || len(list) != 1 || list[0].FileName != backup.FileName {
		t.Fatalf("list = %#v, %v", list, err)
	}
	for i := 0; i < 2; i++ {
		result, err := m.RestoreProfileBackup(ctx, ProfileRestoreRequest{DataDirectoryID: ref.DataDirectoryID, FileName: backup.FileName, ProfileName: "web"})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(home, "profiles", result.Profile.Name, "package.json"))
		if err != nil || string(data) != `{"name":"working","dependencies":{"plugin":"1.0.0"}}` {
			t.Fatalf("restored = %s, %v", data, err)
		}
		if result.Snapshot.Configured.Profile != ref || result.Profile == ref {
			t.Fatal("restore changed the selected profile")
		}
	}
	data, _ := os.ReadFile(source)
	if string(data) != `{"name":"changed"}` {
		t.Fatal("source overwritten")
	}
}

func TestProfileRestoreRejectsUnsafeArchivesWithoutPublication(t *testing.T) {
	for _, name := range []string{"../outside", "/absolute", `C:\escape`, "nested/../../outside", "file:stream", "trailing.", "CON", "linked", "_dsh-work/extra", "missing-package", "invalid-package", "null-package", "invalid-time"} {
		t.Run(name, func(t *testing.T) {
			if name == "CON" && runtime.GOOS != "windows" {
				t.Skip("Windows reserved filename")
			}
			m := newTestManager(t)
			file := filepath.Join(t.TempDir(), "invalid.zip")
			output, err := os.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			archive := zip.NewWriter(output)
			meta, _ := archive.Create("_dsh-work/manifest.json")
			createdAt := "2026-09-09T00:00:00Z"
			if name == "invalid-time" {
				createdAt = ""
			}
			json.NewEncoder(meta).Encode(profileBackupManifest{Format: "dsh-work-profile-v1", CreatedAt: createdAt, Profile: ProfileRef{DataDirectoryID: "old-home", Name: "web"}})
			if name != "missing-package" {
				payload, _ := archive.Create("package.json")
				data := `{}`
				if name == "invalid-package" {
					data = `{`
				}
				if name == "null-package" {
					data = `null`
				}
				payload.Write([]byte(data))
			}
			header := &zip.FileHeader{Name: name, Method: zip.Deflate}
			header.SetMode(0600)
			if name == "linked" {
				header.SetMode(os.ModeSymlink | 0777)
			}
			entry, _ := archive.CreateHeader(header)
			entry.Write([]byte("outside"))
			archive.Close()
			output.Close()
			_, err = m.ImportProfileBackup(context.Background(), "dsh-work", file)
			if err == nil {
				t.Fatal("unsafe archive accepted")
			}
			home := m.config.DataDirectories[0].Path
			profiles, _ := os.ReadDir(filepath.Join(home, "profiles"))
			if len(profiles) != 2 {
				t.Fatal("partial profile published")
			}
			staging, _ := filepath.Glob(filepath.Join(home, ".profile-restore-*"))
			if len(staging) != 0 {
				t.Fatal("staging leaked")
			}
		})
	}
}

func TestProfileRestoreRejectsLinkedProfilesDirectory(t *testing.T) {
	m := newTestManager(t)
	m.config.ProfileCatalog = testProfileCatalog{definitions: []ProfileDefinition{{Name: "web"}}}
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(m.config.DataDirectories[0].Path, "profiles", "web", "package.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	backup, err := m.BackupProfile(ctx, ProfileBackupRequest{Profile: ProfileRef{DataDirectoryID: "dsh-work", Name: "web"}})
	if err != nil {
		t.Fatal(err)
	}
	profiles := filepath.Join(m.config.DataDirectories[0].Path, "profiles")
	if err := os.Rename(profiles, profiles+"-original"); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, profiles); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := m.RestoreProfileBackup(ctx, ProfileRestoreRequest{DataDirectoryID: "dsh-work", FileName: backup.FileName, ProfileName: "web"}); err == nil {
		t.Fatal("published through an escaping profiles link")
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Fatal("restore wrote outside selected home")
	}
}

func TestDeleteProfileBackupOnlyRemovesSelectedArchive(t *testing.T) {
	m := newTestManager(t)
	m.config.ProfileCatalog = testProfileCatalog{definitions: []ProfileDefinition{{Name: "web"}}}
	ctx := context.Background()
	ref := ProfileRef{DataDirectoryID: "dsh-work", Name: "web"}
	if err := os.WriteFile(filepath.Join(m.config.DataDirectories[0].Path, "profiles", "web", "package.json"), []byte(`{"name":"backup-delete-test"}`), 0600); err != nil {
		t.Fatal(err)
	}

	backup, err := m.BackupProfile(ctx, ProfileBackupRequest{Profile: ref})
	if err != nil {
		t.Fatal(err)
	}
	directory, err := m.ProfileBackupDirectory(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(directory, "keep.zip")
	if err := os.WriteFile(keep, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../keep.zip", `..\keep.zip`, "keep.zip:stream", "package.json"} {
		if err := m.DeleteProfileBackup(ctx, ref, name); err == nil {
			t.Fatalf("accepted invalid name %q", name)
		}
	}
	if err := os.Mkdir(filepath.Join(directory, "folder.zip"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteProfileBackup(ctx, ref, "folder.zip"); err == nil {
		t.Fatal("deleted a directory")
	}
	if err := m.DeleteProfileBackup(ctx, ref, backup.FileName); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(directory, backup.FileName)); !os.IsNotExist(err) {
		t.Fatalf("archive remains: %v", err)
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "untouched" {
		t.Fatalf("other file changed: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(m.config.DataDirectories[0].Path, "profiles", "web")); err != nil {
		t.Fatal(err)
	}
}

func TestProfilePreparationPreservesUnavailableUserHomeAndExistingFile(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "user-home")
	if err := prepareProfileWorkingDirectory(DataDirectoryInfo{Path: missing, Ownership: DataDirectoryOwnershipUser}); err == nil {
		t.Fatal("missing user directory was accepted")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("user directory was created: %v", err)
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := prepareProfileWorkingDirectory(DataDirectoryInfo{Path: file, Ownership: DataDirectoryOwnershipDSHWork}); err == nil {
		t.Fatal("file was accepted as working directory")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
}

type testAppProfileProvider struct {
	paths []string
	err   error
}

func (p *testAppProfileProvider) AppProfileBundles() []string {
	return []string{"@deepseek-ai/dsh-base", "@deepseek-ai/dsh-web-app"}
}

func (p *testAppProfileProvider) InitializeAppProfile(profilePath string) error {
	p.paths = append(p.paths, profilePath)
	if p.err != nil {
		return p.err
	}
	if err := os.MkdirAll(profilePath, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(profilePath, "package.json"), []byte(`{}`), 0o600)
}

func appProfileLaunch(directory DataDirectoryInfo) ResolvedLaunch {
	return ResolvedLaunch{
		DataDirectory: directory,
		Target: RunContext{
			RuntimeID: "dsh-test",
			Node:      NodeSelection{Kind: NodeSelectionSystem},
			Profile:   ProfileRef{DataDirectoryID: directory.ID, Name: AppProfileName},
		},
	}
}

func TestPrepareRunContextInitializesManagedAppProfile(t *testing.T) {
	m := newTestManager(t)
	provider := &testAppProfileProvider{}
	m.config.AppProfile = provider
	directory := m.config.DataDirectories[0]
	if err := m.PrepareRunContext(context.Background(), appProfileLaunch(directory)); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(directory.Path, "profiles", AppProfileName)
	if len(provider.paths) != 1 || provider.paths[0] != want {
		t.Fatalf("initialized paths = %v, want %s", provider.paths, want)
	}
}

func TestPrepareRunContextDoesNotInitializeOtherProfiles(t *testing.T) {
	m := newTestManager(t)
	provider := &testAppProfileProvider{}
	m.config.AppProfile = provider
	directory := m.config.DataDirectories[0]
	web := ResolvedLaunch{DataDirectory: directory, Target: RunContext{RuntimeID: "dsh-test", Profile: ProfileRef{DataDirectoryID: directory.ID, Name: "web"}}}
	if err := m.PrepareRunContext(context.Background(), web); err != nil {
		t.Fatal(err)
	}

	userPath := filepath.Join(t.TempDir(), "user-home")
	if err := os.MkdirAll(userPath, 0o700); err != nil {
		t.Fatal(err)
	}
	user := DataDirectoryInfo{ID: "user-home", Path: userPath, Ownership: DataDirectoryOwnershipUser}
	userProfile := ResolvedLaunch{DataDirectory: user, Target: RunContext{RuntimeID: "dsh-test", Profile: ProfileRef{DataDirectoryID: user.ID, Name: AppProfileName}}}
	if err := m.PrepareRunContext(context.Background(), userProfile); err != nil {
		t.Fatal(err)
	}
	if len(provider.paths) != 0 {
		t.Fatalf("initialized non-app profiles: %v", provider.paths)
	}
}

func TestResolveStartupLaunchInitializesManagedAppProfile(t *testing.T) {
	m := newTestManager(t)
	provider := &testAppProfileProvider{}
	m.config.AppProfile = provider
	launch, err := m.ResolveStartupLaunch(context.Background(), LaunchRequest{RuntimeID: "dsh-test", Profile: ProfileRef{DataDirectoryID: "dsh-work", Name: AppProfileName}})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(m.config.DataDirectories[0].Path, "profiles", AppProfileName)
	if len(provider.paths) != 1 || provider.paths[0] != want || launch.Target.Profile.Name != AppProfileName {
		t.Fatalf("launch=%+v initialized=%v, want path %s", launch, provider.paths, want)
	}
}

func TestPrepareRunContextRequiresAppProfileProvider(t *testing.T) {
	m := newTestManager(t)
	err := m.PrepareRunContext(context.Background(), appProfileLaunch(m.config.DataDirectories[0]))
	if err == nil {
		t.Fatal("PrepareRunContext succeeded without an app profile provider")
	}
	assertFailureCode(t, err, lifecycle.ErrorProfilePreparationFailed)
}

func TestSnapshotListsManagedAppProfileAsProtected(t *testing.T) {
	m := newTestManager(t)
	snapshot, err := m.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range snapshot.Profiles {
		if profile.Ref != (ProfileRef{DataDirectoryID: "dsh-work", Name: AppProfileName}) {
			continue
		}
		if profile.Exists || profile.Kind != ProfileKindApp || profile.Renamable || profile.Deletable || !profile.AutoInitialize {
			t.Fatalf("app profile info = %+v", profile)
		}
		return
	}
	t.Fatal("managed app profile was not listed")
}

func TestRenameProfileRejectsReservedAppProfileName(t *testing.T) {
	for _, name := range []string{AppProfileName, "DSH-Work"} {
		t.Run(name, func(t *testing.T) {
			m := newTestManager(t)
			_, err := m.RenameProfile(context.Background(), ProfileRenameRequest{
				Profile: ProfileRef{DataDirectoryID: "dsh-work", Name: "web-clean"}, NewName: name,
			})
			if err == nil {
				t.Fatal("RenameProfile accepted a reserved app profile name")
			}
			assertFailureCode(t, err, lifecycle.ErrorProfileInvalid)
		})
	}
}

func TestCloneProfileInitializesMissingManagedAppProfile(t *testing.T) {
	m := newTestManager(t)
	provider := &testAppProfileProvider{}
	m.config.AppProfile = provider
	result, err := m.CloneProfile(context.Background(), ProfileCloneRequest{Profile: ProfileRef{DataDirectoryID: "dsh-work", Name: AppProfileName}})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(m.config.DataDirectories[0].Path, "profiles", AppProfileName)
	if len(provider.paths) != 1 || provider.paths[0] != want {
		t.Fatalf("initialized paths = %v, want %s", provider.paths, want)
	}
	if result.Profile.Name != AppProfileName+" 1" {
		t.Fatalf("clone name = %q", result.Profile.Name)
	}
}

func TestResolveImportSourceListsProfilesFromChosenHome(t *testing.T) {
	root := t.TempDir()
	managed := DataDirectoryInfo{ID: "dsh-work", Path: filepath.Join(root, "managed")}
	chosen := filepath.Join(root, "chosen")
	profiles := filepath.Join(chosen, "profiles")
	for _, name := range []string{"zeta", "alpha", ".private", "node_modules"} {
		if err := os.MkdirAll(filepath.Join(profiles, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(profiles, "not-a-profile"), []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(profiles, ".linked-target"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(profiles, ".linked-target"), filepath.Join(profiles, "linked-profile")); err != nil {
		t.Logf("symlink creation unavailable; continuing without the symlink case: %v", err)
	}

	source, err := resolveImportSource("  "+chosen+"  ", managed)
	if err != nil {
		t.Fatal(err)
	}
	wantHome := canonicalImportPath(chosen)
	if source.Home != wantHome {
		t.Fatalf("Home = %q, want %q", source.Home, wantHome)
	}
	if !reflect.DeepEqual(source.Profiles, []string{"alpha", "zeta"}) {
		t.Fatalf("Profiles = %#v, want [alpha zeta]", source.Profiles)
	}
}

func TestResolveImportSourceFindsLegacyEnvironmentHome(t *testing.T) {
	root := t.TempDir()
	managed := DataDirectoryInfo{ID: "dsh-work", Path: filepath.Join(root, "managed")}
	chosen := filepath.Join(root, "legacy")
	home := filepath.Join(chosen, "environment")
	if err := os.MkdirAll(filepath.Join(home, "profiles", "web"), 0o700); err != nil {
		t.Fatal(err)
	}

	source, err := resolveImportSource(chosen, managed)
	if err != nil {
		t.Fatal(err)
	}
	wantHome := canonicalImportPath(home)
	if source.Home != wantHome || !reflect.DeepEqual(source.Profiles, []string{"web"}) {
		t.Fatalf("resolved source = %#v, want Home %q and [web]", source, wantHome)
	}
}

func TestResolveImportSourceRejectsNonDSHFolders(t *testing.T) {
	root := t.TempDir()
	managed := DataDirectoryInfo{ID: "dsh-work", Path: filepath.Join(root, "managed")}
	cases := []struct {
		name string
		path string
	}{
		{name: "relative", path: "relative"},
		{name: "missing", path: filepath.Join(root, "missing")},
		{name: "no profiles", path: root},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolveImportSource(tc.path, managed)
			assertFailureCode(t, err, lifecycle.ErrorProfileNotFound)
		})
	}
}

func TestResolveImportSourceRejectsPathsOverlappingManagedData(t *testing.T) {
	root := t.TempDir()
	managedPath := filepath.Join(root, "managed")
	cases := []struct {
		name string
		home string
	}{
		{name: "same", home: managedPath},
		{name: "inside", home: filepath.Join(managedPath, "profiles", "nested")},
		{name: "contains", home: root},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.MkdirAll(filepath.Join(tc.home, "profiles", "source"), 0o700); err != nil {
				t.Fatal(err)
			}
			managed := DataDirectoryInfo{ID: "dsh-work", Path: managedPath}
			_, err := resolveImportSource(tc.home, managed)
			assertFailureCode(t, err, lifecycle.ErrorProfileInvalid)
		})
	}
}

func TestResolveImportSourceAppliesLegacyUserDataRedirects(t *testing.T) {
	root := t.TempDir()
	managed := DataDirectoryInfo{ID: "dsh-work", Path: filepath.Join(root, "managed")}
	home := filepath.Join(root, "legacy", "environment")
	if err := os.MkdirAll(filepath.Join(home, "profiles", "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	userData := filepath.Join(root, "legacy", "user-data")
	redirects := []map[string]any{
		{"id": "session-persistence-jsonl", "config": map[string]string{"root": filepath.Join(userData, "sessions")}},
		{"id": "storage-json", "config": map[string]string{"root": filepath.Join(userData, "storages")}},
		{"id": "attachment-local", "config": map[string]string{"dshHome": userData}},
		{"id": "credentials", "config": map[string]string{"path": filepath.Join(userData, ".credentials.yaml")}},
	}
	data, err := json.Marshal(redirects)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "user-data.patch.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	source, err := resolveImportSource(filepath.Dir(home), managed)
	if err != nil {
		t.Fatal(err)
	}
	if source.Sessions != filepath.Join(userData, "sessions") ||
		source.Storages != filepath.Join(userData, "storages") ||
		source.Attachments != filepath.Join(userData, "attachments", "v1") ||
		source.Credentials != filepath.Join(userData, ".credentials.yaml") {
		t.Fatalf("redirected source paths = %#v", source)
	}
}

func TestResolveImportSourceIgnoresMalformedAndRelativeRedirects(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{name: "malformed", data: "[broken"},
		{name: "relative", data: `[{"id":"session-persistence-jsonl","config":{"root":"relative/sessions"}},{"id":"storage-json","config":{"root":"relative/storages"}},{"id":"attachment-local","config":{"dshHome":"relative/home"}},{"id":"credentials","config":{"path":"relative/.credentials.yaml"}}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			managed := DataDirectoryInfo{ID: "dsh-work", Path: filepath.Join(root, "managed")}
			home := filepath.Join(root, "home")
			if err := os.MkdirAll(filepath.Join(home, "profiles"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, "user-data.patch.json"), []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}
			source, err := resolveImportSource(home, managed)
			if err != nil {
				t.Fatal(err)
			}
			wantHome := canonicalImportPath(home)
			want := importSource{
				Home: wantHome, Profiles: []string{},
				Sessions:    filepath.Join(wantHome, "sessions"),
				Storages:    filepath.Join(wantHome, "storages"),
				Attachments: filepath.Join(wantHome, "attachments", "v1"),
				Credentials: filepath.Join(wantHome, ".credentials.yaml"),
			}
			if !reflect.DeepEqual(source, want) {
				t.Fatalf("source = %#v, want %#v", source, want)
			}
		})
	}
}
