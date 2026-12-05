package nativeui

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/local/dsh-work/internal/pet"
	"github.com/local/dsh-work/internal/settings"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type geometryWindow struct {
	application.Window
	x, y                 int
	width, height        int
	maximised, minimised bool
	callbacks            map[events.WindowEventType]func(*application.WindowEvent)
}

func (w *geometryWindow) Size() (int, int)     { return w.width, w.height }
func (w *geometryWindow) Position() (int, int) { return w.x, w.y }
func (w *geometryWindow) IsMaximised() bool    { return w.maximised }
func (w *geometryWindow) IsMinimised() bool    { return w.minimised }
func (w *geometryWindow) IsFullscreen() bool   { return false }
func (w *geometryWindow) OnWindowEvent(event events.WindowEventType, callback func(*application.WindowEvent)) func() {
	w.callbacks[event] = callback
	return func() {}
}
func (w *geometryWindow) RegisterHook(event events.WindowEventType, callback func(*application.WindowEvent)) func() {
	return w.OnWindowEvent(event, callback)
}

func TestWindowSizeSurvivesCloseAndReload(t *testing.T) {
	config := settings.Config{Path: filepath.Join(t.TempDir(), "settings.json")}
	manager, err := settings.New(config)
	if err != nil {
		t.Fatal(err)
	}
	options := application.WebviewWindowOptions{Name: "workspace", Width: 1180, Height: 760, MinWidth: 720, MinHeight: 480}
	w := &geometryWindow{x: -1280, y: 45, width: 1360, height: 920, callbacks: map[events.WindowEventType]func(*application.WindowEvent){}}
	flush := RememberWindowGeometry(w, options, manager)
	defer flush()
	w.callbacks[events.Common.WindowDidResize](nil)
	// Maximising and minimising must preserve the last ordinary dimensions.
	w.width, w.height, w.maximised = 1920, 1080, true
	w.callbacks[events.Common.WindowMaximise](nil)
	w.width, w.height, w.minimised = 0, 0, true
	w.callbacks[events.Common.WindowDidResize](nil)
	w.callbacks[events.Common.WindowClosing](nil)
	reloaded, err := settings.New(config)
	if err != nil {
		t.Fatal(err)
	}
	restored := RestoreWindowGeometry(options, reloaded, func() []*application.Screen {
		return []*application.Screen{{WorkArea: application.Rect{X: -1280, Y: 0, Width: 3000, Height: 1200}}}
	})
	if restored.Width != 1360 || restored.Height != 920 || restored.StartState != application.WindowStateMaximised {
		t.Fatalf("restored window: %+v", restored)
	}
	if restored.InitialPosition != application.WindowXY || restored.X != -1280 || restored.Y != 45 {
		t.Fatalf("restored position: initial=%v x=%d y=%d", restored.InitialPosition, restored.X, restored.Y)
	}
}

func TestWindowPositionAtOriginSurvivesMoveAndReload(t *testing.T) {
	config := settings.Config{Path: filepath.Join(t.TempDir(), "settings.json")}
	manager, err := settings.New(config)
	if err != nil {
		t.Fatal(err)
	}
	options := application.WebviewWindowOptions{Name: "workspace", Width: 1180, Height: 760, MinWidth: 720, MinHeight: 480}
	w := &geometryWindow{x: 240, y: 80, width: 1180, height: 760, callbacks: map[events.WindowEventType]func(*application.WindowEvent){}}
	flush := RememberWindowGeometry(w, options, manager)
	defer flush()
	w.x, w.y = 0, 0
	w.callbacks[events.Common.WindowDidMove](nil)
	w.callbacks[events.Common.WindowClosing](nil)
	reloaded, err := settings.New(config)
	if err != nil {
		t.Fatal(err)
	}
	values, err := reloaded.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := values.WorkspaceWindow; got.X != 0 || got.Y != 0 || !got.Positioned {
		t.Fatalf("saved position = %+v, want positioned at (0, 0)", got)
	}
	restored := RestoreWindowGeometry(options, reloaded, func() []*application.Screen {
		return []*application.Screen{{WorkArea: application.Rect{X: 0, Y: 0, Width: 1920, Height: 1080}}}
	})
	if restored.InitialPosition != application.WindowXY || restored.X != 0 || restored.Y != 0 {
		t.Fatalf("restored origin: initial=%v x=%d y=%d", restored.InitialPosition, restored.X, restored.Y)
	}
}

func TestLegacyWindowGeometryKeepsCenteredStartup(t *testing.T) {
	config := settings.Config{Path: filepath.Join(t.TempDir(), "settings.json")}
	manager, err := settings.New(config)
	if err != nil {
		t.Fatal(err)
	}
	options := application.WebviewWindowOptions{Name: "workspace", Width: 1180, Height: 760, InitialPosition: application.WindowCentered}
	restored := RestoreWindowGeometry(options, manager, nil)
	if restored.InitialPosition != application.WindowCentered {
		t.Fatalf("legacy settings changed initial position to %v", restored.InitialPosition)
	}
}

func TestRestoreWindowPositionRequiresVisibleTitlebarArea(t *testing.T) {
	config := settings.Config{Path: filepath.Join(t.TempDir(), "settings.json")}
	manager, err := settings.New(config)
	if err != nil {
		t.Fatal(err)
	}
	options := application.WebviewWindowOptions{
		Name: "workspace", Width: 1180, Height: 760, MinWidth: 720, MinHeight: 480,
		InitialPosition: application.WindowCentered,
	}
	tests := []struct {
		name         string
		geometry     settings.WindowGeometry
		screen       application.Rect
		wantInit     application.WindowStartPosition
		wantX, wantY int
	}{
		{
			name:     "inside screen",
			geometry: settings.WindowGeometry{X: 100, Y: 80, Positioned: true, Width: 1250, Height: 820},
			screen:   application.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
			wantInit: application.WindowXY, wantX: 100, wantY: 80,
		},
		{
			name:     "partly outside with sufficient visible titlebar",
			geometry: settings.WindowGeometry{X: -1080, Y: 0, Positioned: true, Width: 1250, Height: 820},
			screen:   application.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
			wantInit: application.WindowXY, wantX: -1080, wantY: 0,
		},
		{
			name:     "fully outside",
			geometry: settings.WindowGeometry{X: -5000, Y: -5000, Positioned: true, Width: 1250, Height: 820},
			screen:   application.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
			wantInit: application.WindowCentered, wantX: 0, wantY: 0,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := manager.SetWindowGeometry(t.Context(), "workspace", test.geometry); err != nil {
				t.Fatal(err)
			}
			got := RestoreWindowGeometry(options, manager, func() []*application.Screen {
				return []*application.Screen{{WorkArea: test.screen}}
			})
			if got.InitialPosition != test.wantInit || got.X != test.wantX || got.Y != test.wantY {
				t.Fatalf("restored position = %v (%d,%d), want %v (%d,%d)", got.InitialPosition, got.X, got.Y, test.wantInit, test.wantX, test.wantY)
			}
			if got.Width != 1250 || got.Height != 820 {
				t.Fatalf("restored dimensions = %dx%d, want 1250x820", got.Width, got.Height)
			}
		})
	}
}

func TestRestoreWindowPositionRejectsWideButShallowIntersection(t *testing.T) {
	screens := []*application.Screen{{WorkArea: application.Rect{X: 0, Y: 39, Width: 4000, Height: 1}}}
	if intersectsVisibleTitlebar(0, 0, 4000, screens) {
		t.Fatal("4000×1 titlebar intersection was treated as visible")
	}
}

func TestPetScreenWorkAreaMatchesWindowCoordinates(t *testing.T) {
	screen := &application.Screen{
		ScaleFactor:      2,
		WorkArea:         application.Rect{X: -1500, Y: 24, Width: 1440, Height: 876},
		PhysicalWorkArea: application.Rect{X: -2880, Y: -150, Width: 2880, Height: 1752},
	}
	want := pet.WorkArea{X: -1500, Y: 24, Width: 1440, Height: 876}
	if runtime.GOOS == "darwin" {
		want = pet.WorkArea{X: -1440, Y: -75, Width: 1440, Height: 876}
	}
	if got := PetScreenWorkArea(screen); got != want {
		t.Fatalf("Pet screen work area = %+v, want %+v", got, want)
	}
}

func TestPetWindowOptionsUseTransparentWindowAndSliderResize(t *testing.T) {
	options := PetWindowOptions()
	if options.AlwaysOnTop {
		t.Fatal("pet must not be always on top by default")
	}
	if options.BackgroundType != application.BackgroundTypeTransparent {
		t.Fatalf("BackgroundType = %v, want transparent", options.BackgroundType)
	}
	if options.BackgroundColour != application.NewRGBA(0, 0, 0, 0) {
		t.Fatalf("BackgroundColour = %+v, want fully transparent", options.BackgroundColour)
	}
	if options.Mac.Backdrop != application.MacBackdropTransparent {
		t.Fatalf("Mac.Backdrop = %v, want transparent", options.Mac.Backdrop)
	}
	if !options.DisableResize {
		t.Fatal("DisableResize must be true so the size slider is the only resize control")
	}
	if options.IgnoreMouseEvents {
		t.Fatal("the overlay must receive hover input for its drag handle")
	}
}

func TestDirectoryPickerStartsAtExistingParent(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "settings.json")
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, file, filepath.Join(root, "new location", "user-data")} {
		if got := existingDirectory(path); got != root {
			t.Fatalf("initial directory for %q = %q, want %q", path, got, root)
		}
	}
	for _, path := range []string{"", "relative/path"} {
		if got := existingDirectory(path); got != "" {
			t.Fatalf("relative path %q resolved to %q", path, got)
		}
	}
}

func TestWriteSessionExportAtomically(t *testing.T) {
	directory := t.TempDir()
	destination := filepath.Join(directory, "session.zip")
	if err := os.WriteFile(destination, []byte("existing archive"), 0600); err != nil {
		t.Fatal(err)
	}
	writeFailure := errors.New("stream interrupted")
	if err := writeSessionExportAtomically(destination, func(writer io.Writer) error {
		_, _ = io.WriteString(writer, "partial archive")
		return writeFailure
	}); !errors.Is(err, writeFailure) {
		t.Fatalf("failed stream error = %v", err)
	}
	if contents, err := os.ReadFile(destination); err != nil || string(contents) != "existing archive" {
		t.Fatalf("failed stream changed destination: contents=%q err=%v", contents, err)
	}

	if err := writeSessionExportAtomically(destination, func(writer io.Writer) error {
		_, err := io.WriteString(writer, "complete archive")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(destination); err != nil || string(contents) != "complete archive" {
		t.Fatalf("completed stream contents=%q err=%v", contents, err)
	}
	leftovers, err := filepath.Glob(filepath.Join(directory, ".dsh-session-export-*.tmp"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("temporary exports remain: %v, err=%v", leftovers, err)
	}
}
