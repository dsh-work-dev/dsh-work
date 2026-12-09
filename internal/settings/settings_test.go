package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/lifecycle"
)

func TestSettingsDefaults(t *testing.T) {
	manager, err := New(Config{Path: filepath.Join(t.TempDir(), "settings.json")})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if !values.AutomaticRuntimeRollback || values.Version != stateVersion || values.Locale != DefaultLocale {
		t.Fatalf("default values = %#v, want version %d, locale=%q", values, stateVersion, DefaultLocale)
	}
	if values.BackgroundNoticeAcknowledged {
		t.Fatal("background notice must default to unacknowledged")
	}
}

func TestBackgroundNoticeAcknowledgementPersistsWithoutSchemaChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"locale":"zh-CN"}`), 0600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	initial, err := manager.Snapshot(context.Background())
	if err != nil || initial.BackgroundNoticeAcknowledged {
		t.Fatalf("initial=%+v err=%v", initial, err)
	}
	var published []Values
	manager.OnChange(func(values Values) { published = append(published, values) })
	saved, err := manager.AcknowledgeBackgroundNotice(context.Background())
	if err != nil || !saved.BackgroundNoticeAcknowledged || saved.Version != initial.Version || len(published) != 1 || !published[0].BackgroundNoticeAcknowledged {
		t.Fatalf("saved=%+v published=%+v err=%v", saved, published, err)
	}
	reloaded, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	values, err := reloaded.Snapshot(context.Background())
	if err != nil || !values.BackgroundNoticeAcknowledged {
		t.Fatalf("reloaded=%+v err=%v", values, err)
	}
}

func TestQuickStartCompletedPersistsAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	initial, err := manager.Snapshot(context.Background())
	if err != nil || initial.QuickStartCompleted {
		t.Fatalf("initial QuickStartCompleted = %v, err = %v", initial.QuickStartCompleted, err)
	}
	saved, err := manager.SetQuickStartCompleted(context.Background(), true)
	if err != nil || !saved.QuickStartCompleted {
		t.Fatalf("SetQuickStartCompleted(true) = %v, err = %v", saved.QuickStartCompleted, err)
	}
	reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err := reloaded.Snapshot(context.Background())
	if err != nil || !values.QuickStartCompleted {
		t.Fatalf("reloaded QuickStartCompleted = %v, err = %v", values.QuickStartCompleted, err)
	}
}

func TestSettingsVersionOneMigratesAutomaticRuntimeRollbackToEnabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"closeToTray":false,"locale":"ja-JP"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if values.Version != 2 || !values.AutomaticRuntimeRollback || values.Locale != LocaleJapanese {
		t.Fatalf("migrated settings = %#v", values)
	}
}

func TestSettingsPersistAutomaticRuntimeRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err := manager.SetAutomaticRuntimeRollback(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if values.AutomaticRuntimeRollback {
		t.Fatal("automatic rollback remained enabled")
	}
	reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err = reloaded.Snapshot(context.Background())
	if err != nil || values.AutomaticRuntimeRollback {
		t.Fatalf("reloaded settings = %#v error=%v", values, err)
	}
}

func TestSettingsPersistLinkOpenTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil || values.LinkOpenTarget != LinkOpenExternal {
		t.Fatalf("initial linkOpenTarget = %q, error = %v", values.LinkOpenTarget, err)
	}
	if _, err := manager.SetLinkOpenTarget(context.Background(), "invalid"); err == nil {
		t.Fatal("expected invalid linkOpenTarget to fail")
	}
	values, err = manager.SetLinkOpenTarget(context.Background(), LinkOpenEmbedded)
	if err != nil || values.LinkOpenTarget != LinkOpenEmbedded {
		t.Fatalf("updated linkOpenTarget = %q, error = %v", values.LinkOpenTarget, err)
	}
	reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err = reloaded.Snapshot(context.Background())
	if err != nil || values.LinkOpenTarget != LinkOpenEmbedded {
		t.Fatalf("reloaded linkOpenTarget = %q, error = %v", values.LinkOpenTarget, err)
	}
}

func TestSettingsPersistVerboseLogging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil || values.VerboseLogging {
		t.Fatalf("initial verbose logging = %v, error = %v", values.VerboseLogging, err)
	}
	values, err = manager.SetVerboseLogging(context.Background(), true)
	if err != nil || !values.VerboseLogging {
		t.Fatalf("SetVerboseLogging(true) = %v, error = %v", values.VerboseLogging, err)
	}
	reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err = reloaded.Snapshot(context.Background())
	if err != nil || !values.VerboseLogging {
		t.Fatalf("reloaded verbose logging = %v, error = %v", values.VerboseLogging, err)
	}
	if err := os.WriteFile(path, []byte(`{"version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	values, err = legacy.Snapshot(context.Background())
	if err != nil || values.VerboseLogging {
		t.Fatalf("version 2 without verboseLogging = %v, error = %v", values.VerboseLogging, err)
	}
}

func TestSettingsPetDefaultsStartHiddenWithoutASelection(t *testing.T) {
	manager, err := New(Config{Path: filepath.Join(t.TempDir(), "settings.json")})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if values.Pet.SchemaVersion != petPreferenceVersion || values.Pet.SelectedKey != nil || values.Pet.VisibilityIntent != PetVisibilityHidden {
		t.Fatalf("default Pet preference = %#v, want schema %d, no selection and hidden", values.Pet, petPreferenceVersion)
	}
}

func TestSettingsPetPreferenceNormalizesAndPreservesUnavailableSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	data := []byte(`{"version":1,"closeToTray":true,"locale":"zh-CN","pet":{"schemaVersion":99,"selectedKey":"codex:pets:missing","visibilityIntent":"visible","position":{"anchorX":-2,"anchorY":3,"width":0,"height":99999,"scale":0}}}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if values.Pet.SelectedKey == nil || *values.Pet.SelectedKey != "codex:pets:missing" || values.Pet.VisibilityIntent != PetVisibilityVisible {
		t.Fatalf("normalized unavailable selection = %#v, want key and visible intent preserved", values.Pet)
	}
	defaults := DefaultPetPosition()
	if values.Pet.SchemaVersion != petPreferenceVersion || values.Pet.Position != defaults {
		t.Fatalf("normalized position/schema = %#v, want %#v and schema %d", values.Pet.Position, defaults, petPreferenceVersion)
	}
}

func TestSettingsMigratesLegacyPetScaleBaseline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	data := []byte(`{"version":1,"pet":{"schemaVersion":1,"position":{"anchorX":0.4,"anchorY":0.6,"width":192,"height":208,"scale":2}}}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	position := values.Pet.Position
	if values.Pet.SchemaVersion != petPreferenceVersion || position.Width != 96 || position.Height != 104 || position.AnchorX != 0.4 || position.AnchorY != 0.6 || position.Scale != 2 {
		t.Fatalf("migrated Pet preference = %#v, want version %d and 96x104 at the same anchor", values.Pet, petPreferenceVersion)
	}
}

func TestSettingsPetPreferenceRejectsPathLikeSelectionAndForcesHidden(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"pet":{"selectedKey":"C:\\outside","visibilityIntent":"visible"}}`), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if values.Pet.SelectedKey != nil || values.Pet.VisibilityIntent != PetVisibilityHidden {
		t.Fatalf("unsafe selection = %#v, want nil/hidden", values.Pet)
	}
}

func TestPet75PercentBaselineMigratesOnceToHalfSize(t *testing.T) {
	for _, percent := range []int{50, 100, 200} {
		preference := DefaultPetPreference()
		preference.SchemaVersion = 2
		preference.Position.Width = 144 * percent / 100
		preference.Position.Height = 156 * percent / 100
		preference.AlwaysOnTop = true
		migrated := normalizePetPreference(preference)
		if migrated.Position.Width != 96*percent/100 || migrated.Position.Height != 104*percent/100 || !migrated.AlwaysOnTop {
			t.Fatalf("migration at %d%%: %+v", percent, migrated)
		}
		if again := normalizePetPreference(migrated); again != migrated {
			t.Fatalf("migration applied twice: %+v", again)
		}
	}
}

func TestSettingsPetPreferencePersistsAsOneVersionedValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	selected := "codex:pets:chosen"
	preference := DefaultPetPreference()
	preference.SelectedKey = &selected
	preference.VisibilityIntent = PetVisibilityVisible
	preference.Position.MonitorID = "display-2"
	if _, err := manager.SetPetPreference(context.Background(), preference); err != nil {
		t.Fatalf("SetPetPreference() error = %v", err)
	}
	reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatalf("reload New() error = %v", err)
	}
	values, err := reloaded.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("reload Snapshot() error = %v", err)
	}
	if values.Pet.SelectedKey == nil || *values.Pet.SelectedKey != selected || values.Pet.VisibilityIntent != PetVisibilityVisible || values.Pet.Position.MonitorID != "display-2" {
		t.Fatalf("reloaded Pet preference = %#v", values.Pet)
	}
}

func TestSettingsPersistLocale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.SetLocale(context.Background(), LocaleJapanese)
	if err != nil {
		t.Fatalf("SetLocale() error = %v", err)
	}
	if values.Locale != LocaleJapanese {
		t.Fatalf("locale = %q, want %q", values.Locale, LocaleJapanese)
	}

	reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatalf("reload New() error = %v", err)
	}
	reloadedValues, err := reloaded.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("reload Snapshot() error = %v", err)
	}
	if reloadedValues.Locale != LocaleJapanese {
		t.Fatalf("reloaded locale = %q, want %q", reloadedValues.Locale, LocaleJapanese)
	}
}

func TestSettingsFallbackToDefaultLocale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"closeToTray":true,"locale":"fr-FR"}`), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if values.Locale != DefaultLocale {
		t.Fatalf("locale = %q, want default %q", values.Locale, DefaultLocale)
	}
}

type renameReplacer struct{}

func (renameReplacer) Replace(source, destination string) error {
	if err := os.Remove(destination); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(source, destination)
}

func TestSettingsRejectUnsupportedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":99,"closeToTray":true}`), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	_, err := New(Config{Path: path})
	if err == nil {
		t.Fatal("New() error = nil, want unsupported-state error")
	}
	var failureValue lifecycle.Failure
	if !asFailure(err, &failureValue) || failureValue.Code != lifecycle.ErrorSettingsStateInvalid {
		t.Fatalf("New() error = %v, want %s", err, lifecycle.ErrorSettingsStateInvalid)
	}
}

func asFailure(err error, target *lifecycle.Failure) bool {
	value, ok := err.(lifecycle.Failure)
	if !ok {
		return false
	}
	*target = value
	return true
}

func TestSettingsPersistWorkspaceZoom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []float64{0.5, 0, 6} {
		if err := manager.SetWorkspaceZoom(context.Background(), invalid); err == nil {
			t.Fatalf("accepted zoom %v", invalid)
		}
	}
	if err := manager.SetWorkspaceZoom(context.Background(), 1.25); err != nil {
		t.Fatal(err)
	}
	reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err := reloaded.Snapshot(context.Background())
	if err != nil || values.WorkspaceZoom != 1.25 {
		t.Fatalf("reloaded zoom = %v error=%v", values.WorkspaceZoom, err)
	}
}

func TestSettingsPersistWorkspaceWindowPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	want := WindowGeometry{X: 0, Y: 0, Positioned: true, Width: 1180, Height: 760}
	if err := manager.SetWindowGeometry(context.Background(), "workspace", want); err != nil {
		t.Fatal(err)
	}
	reloaded, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	values, err := reloaded.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if values.WorkspaceWindow != want {
		t.Fatalf("reloaded geometry = %+v, want %+v", values.WorkspaceWindow, want)
	}
}

func TestInvalidBrowserBindingsPreserveSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"locale":"ja-JP","automation":{"browser":{"enabled":true}},"browserProfiles":{"schemaVersion":99,"selected":"wrong"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	v, err := m.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v.Locale != LocaleJapanese || !v.Automation.Browser.Enabled || v.BrowserProfiles != nil {
		t.Fatal("corrupt bindings discarded unrelated settings", v)
	}
	if _, err := m.SetBrowserProfiles(context.Background(), BrowserProfiles{SchemaVersion: 1}); err != nil {
		t.Fatal(err)
	}
	loaded, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	v, err = loaded.Snapshot(context.Background())
	if err != nil || v.BrowserProfiles != nil || v.Locale != LocaleJapanese || !v.Automation.Browser.Enabled {
		t.Fatal("empty binding cleanup changed legacy settings", v, err)
	}
}

func TestOnChangeReceivesCommittedValuesAfterSettingsLockIsReleased(t *testing.T) {
	manager, err := New(Config{Path: filepath.Join(t.TempDir(), "settings.json")})
	if err != nil {
		t.Fatal(err)
	}
	updates := make(chan Values, 2)
	manager.OnChange(func(values Values) {
		snapshotDone := make(chan Values, 1)
		go func() {
			snapshot, _ := manager.Snapshot(context.Background())
			snapshotDone <- snapshot
		}()
		select {
		case snapshot := <-snapshotDone:
			if snapshot.Locale != values.Locale {
				return
			}
		case <-time.After(time.Second):
			return
		}
		updates <- values
	})

	values, err := manager.SetLocale(context.Background(), LocaleEnglish)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case published := <-updates:
		if published.Locale != LocaleEnglish || values.Locale != published.Locale {
			t.Fatalf("published values = %+v, setter values = %+v", published, values)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("OnChange did not publish the committed preference")
	}
}
