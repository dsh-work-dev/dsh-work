package settings

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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
