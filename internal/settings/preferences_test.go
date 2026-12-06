package settings

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/local/dsh-work/internal/notifications"
)

func TestAppearancePersistsAndRejectsUnsupportedValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := manager.Snapshot(context.Background()); got.Appearance != (Appearance{Theme: DefaultTheme, Mode: AppearanceSystem}) || DefaultTheme != ThemeDSH {
		t.Fatalf("default appearance = %#v with default theme %q, want dsh + system", got.Appearance, DefaultTheme)
	}
	if _, err := manager.SetAppearance(context.Background(), Appearance{Theme: ThemeDSH, Mode: AppearanceDark}); err != nil {
		t.Fatalf("set DSH dark appearance: %v", err)
	}
	if _, err := manager.SetAppearance(context.Background(), Appearance{Theme: ThemeMonochrome, Mode: AppearanceDark}); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []Appearance{
		{Theme: "unknown", Mode: AppearanceDark},
		{Theme: ThemeMonochrome, Mode: "sepia"},
		{Theme: ThemeInk, Mode: AppearanceDark},
		{Theme: ThemeTerminal, Mode: AppearanceSystem},
	} {
		if _, err := manager.SetAppearance(context.Background(), invalid); err == nil {
			t.Fatalf("SetAppearance(%#v) succeeded", invalid)
		}
	}
	reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, _ := reloaded.Snapshot(context.Background())
	if values.Appearance != (Appearance{Theme: ThemeMonochrome, Mode: AppearanceDark}) {
		t.Fatalf("reloaded appearance = %#v", values.Appearance)
	}
}

func TestAppearanceImportRunsOnceForSettingsWithoutAppearance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"locale":"en"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.ImportAppearanceMode(context.Background(), AppearanceDark); err != nil {
		t.Fatal(err)
	}
	if err := manager.ImportAppearanceMode(context.Background(), AppearanceLight); err != nil {
		t.Fatal(err)
	}
	values, _ := manager.Snapshot(context.Background())
	if values.Appearance.Mode != AppearanceDark {
		t.Fatalf("imported mode = %q, want dark from the first import", values.Appearance.Mode)
	}
	reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := reloaded.ImportAppearanceMode(context.Background(), AppearanceLight); err != nil {
		t.Fatal(err)
	}
	values, _ = reloaded.Snapshot(context.Background())
	if values.Appearance.Mode != AppearanceDark {
		t.Fatalf("a later start imported again: mode = %q", values.Appearance.Mode)
	}
}

func TestAppearanceImportSkipsNewInstallsAndUserChoices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.ImportAppearanceMode(context.Background(), AppearanceDark); err != nil {
		t.Fatal(err)
	}
	if values, _ := manager.Snapshot(context.Background()); values.Appearance.Mode != AppearanceSystem {
		t.Fatalf("new install imported %q", values.Appearance.Mode)
	}
}

func TestAppearanceUnknownStoredThemeKeepsMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"appearance":{"theme":"future","mode":"light"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	values, _ := manager.Snapshot(context.Background())
	if values.Appearance != (Appearance{Theme: DefaultTheme, Mode: AppearanceLight}) {
		t.Fatalf("appearance = %#v", values.Appearance)
	}
}

func TestAppearanceStoredModeFollowsSingleModeTheme(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"appearance":{"theme":"terminal","mode":"light"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	values, _ := manager.Snapshot(context.Background())
	if values.Appearance != (Appearance{Theme: ThemeTerminal, Mode: AppearanceDark}) {
		t.Fatalf("appearance = %#v", values.Appearance)
	}
}

func TestAutomationPersistsOnlyIntentAndReadsLegacyDefaults(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "settings.json")
	m, e := New(Config{Path: path})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = m.SetAutomationEnabled(ctx, "browser", true); e != nil {
		t.Fatal(e)
	}
	if _, e = m.SetAutomationEnabled(ctx, "computer", true); e != nil {
		t.Fatal(e)
	}
	if _, e = m.SetDefaultBrowserEnabled(ctx, false); e != nil {
		t.Fatal(e)
	}
	loaded, e := New(Config{Path: path})
	if e != nil {
		t.Fatal(e)
	}
	v, _ := loaded.Snapshot(ctx)
	if !v.Automation.Browser.Enabled || !v.Automation.Computer.Enabled || v.Automation.Browser.Default.Enabled {
		t.Fatal(v.Automation)
	}
	data, _ := os.ReadFile(path)
	var raw map[string]any
	json.Unmarshal(data, &raw)
	a := raw["automation"].(map[string]any)
	if len(a) != 2 {
		t.Fatal("runtime data persisted")
	}
	delete(raw, "automation")
	data, _ = json.Marshal(raw)
	os.WriteFile(path, data, 0600)
	legacy, e := New(Config{Path: path})
	if e != nil {
		t.Fatal(e)
	}
	v, _ = legacy.Snapshot(ctx)
	if v.Automation != DefaultAutomation() {
		t.Fatal("legacy automation defaults", v.Automation)
	}
}

func TestInvalidAutomationValuesDoNotDiscardOtherPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte(`{"version":2,"locale":"ja-JP","automation":{"browser":{"enabled":"invalid"},"computer":{"enabled":true}}}`), 0600)
	m, err := New(Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := m.Snapshot(context.Background())
	if v.Locale != LocaleJapanese || v.Automation.Browser.Enabled || !v.Automation.Browser.Default.Enabled || !v.Automation.Computer.Enabled {
		t.Fatal("invalid capability field discarded valid preferences", v)
	}
}

func TestSettingsDefaultToDesktopNotificationPreferences(t *testing.T) {
	manager, err := New(Config{Path: filepath.Join(t.TempDir(), "settings.json")})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if values.Notifications != notifications.DefaultPreferences() {
		t.Fatalf("default notifications = %#v, want %#v", values.Notifications, notifications.DefaultPreferences())
	}
}

func TestSettingsPersistNotificationPreference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.SetNotificationPreference(context.Background(), notifications.PreferenceCompleted, false)
	if err != nil {
		t.Fatalf("SetNotificationPreference() error = %v", err)
	}
	if values.Notifications.Completed {
		t.Fatal("completed preference = true, want false")
	}

	reloaded, err := New(Config{Path: path})
	if err != nil {
		t.Fatalf("reload New() error = %v", err)
	}
	reloadedValues, err := reloaded.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("reload Snapshot() error = %v", err)
	}
	if reloadedValues.Notifications.Completed {
		t.Fatal("reloaded completed preference = true, want false")
	}
}

func TestSettingsInvalidNotificationObjectFallsBackWithoutDiscardingOtherValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	data := map[string]any{
		"version":     stateVersion,
		"closeToTray": false,
		"locale":      LocaleJapanese,
		"notifications": map[string]any{
			"enabled": "not-a-bool",
		},
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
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
	if values.Locale != LocaleJapanese {
		t.Fatalf("recoverable settings = %#v, want locale=%q", values, LocaleJapanese)
	}
	if values.Notifications != notifications.DefaultPreferences() {
		t.Fatalf("invalid notifications = %#v, want defaults %#v", values.Notifications, notifications.DefaultPreferences())
	}
}

func TestSettingsDefaultUpdateChannelIsStable(t *testing.T) {
	manager, err := New(Config{Path: filepath.Join(t.TempDir(), "settings.json")})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if values.UpdateChannel != UpdateChannelStable {
		t.Fatalf("update channel = %q, want %q", values.UpdateChannel, UpdateChannelStable)
	}
}

// A settings file written before the channel existed must decode as stable
// instead of failing the load or adopting an empty channel.
func TestSettingsWithoutUpdateChannelDecodeAsStable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	legacy := `{"version":2,"locale":"en","automaticRuntimeRollback":true,"workspaceWindow":{"x":0,"y":0,"width":1200,"height":800}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if values.UpdateChannel != UpdateChannelStable {
		t.Fatalf("update channel = %q, want %q", values.UpdateChannel, UpdateChannelStable)
	}
	if values.Locale != LocaleEnglish {
		t.Fatalf("locale = %q, want %q", values.Locale, LocaleEnglish)
	}
}

// An unsupported persisted value is replaced by the default rather than
// discarding the rest of the settings.
func TestSettingsUnsupportedUpdateChannelFallsBackWithoutDiscardingOtherValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	stored := `{"version":2,"locale":"ja-JP","automaticRuntimeRollback":false,"updateChannel":"canary"}`
	if err := os.WriteFile(path, []byte(stored), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if values.UpdateChannel != UpdateChannelStable {
		t.Fatalf("update channel = %q, want %q", values.UpdateChannel, UpdateChannelStable)
	}
	if values.Locale != LocaleJapanese || values.AutomaticRuntimeRollback {
		t.Fatalf("settings = %#v, want the other values preserved", values)
	}
}

func TestSettingsPersistUpdateChannel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	manager, err := New(Config{Path: path, Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, channel := range []UpdateChannel{UpdateChannelNightly, UpdateChannelBeta, UpdateChannelStable} {
		values, err := manager.SetUpdateChannel(context.Background(), channel)
		if err != nil {
			t.Fatalf("SetUpdateChannel(%q) error = %v", channel, err)
		}
		if values.UpdateChannel != channel {
			t.Fatalf("returned channel = %q, want %q", values.UpdateChannel, channel)
		}
		reloaded, err := New(Config{Path: path, Replacer: renameReplacer{}})
		if err != nil {
			t.Fatal(err)
		}
		persisted, err := reloaded.Snapshot(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if persisted.UpdateChannel != channel {
			t.Fatalf("persisted channel = %q, want %q", persisted.UpdateChannel, channel)
		}
	}
}

func TestSettingsRejectUnsupportedUpdateChannel(t *testing.T) {
	manager, err := New(Config{Path: filepath.Join(t.TempDir(), "settings.json"), Replacer: renameReplacer{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetUpdateChannel(context.Background(), UpdateChannel("canary")); err == nil {
		t.Fatal("SetUpdateChannel accepted an unsupported channel")
	}
	values, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if values.UpdateChannel != UpdateChannelStable {
		t.Fatalf("update channel = %q, want the previous value %q", values.UpdateChannel, UpdateChannelStable)
	}
}
