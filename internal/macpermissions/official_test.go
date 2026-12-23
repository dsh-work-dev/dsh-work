package macpermissions

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fixtureRuntime(t *testing.T, publish bool) (runtimePath, executable, requestLog string) {
	t.Helper()
	root := t.TempDir()
	arch := "darwin-arm64"
	if runtime.GOARCH == "amd64" {
		arch = "darwin-x64"
	}
	bin := filepath.Join(root, "node_modules", "@deepseek-ai", "dsh-cua-macos", "native", "bin", arch)
	runtimePath = filepath.Join(root, "node_modules", ".bin", "dsh")
	if err := os.MkdirAll(filepath.Dir(runtimePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtimePath, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !publish {
		return runtimePath, "", ""
	}
	executable = filepath.Join(bin, "digest", "DSH Computer Use.app", "Contents", "MacOS", "dsh-cua-native")
	if err := os.MkdirAll(filepath.Dir(executable), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "current.json"), []byte(`{"bundle":"digest"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	requestLog = filepath.Join(root, "requests.log")
	script := "#!/bin/sh\n" +
		"while IFS= read -r line; do\n" +
		"  printf '%s\\n' \"$line\" >> " + requestLog + "\n" +
		"  id=$(printf '%s' \"$line\" | sed -n 's/.*\"id\":\"\\([^\"]*\\)\".*/\\1/p')\n" +
		"  case \"$line\" in\n" +
		"    *permissionStatus*) printf '{\"id\":\"%s\",\"result\":{\"accessibility\":true,\"screenRecording\":false,\"launchApplication\":{\"name\":\"DSH Computer Use.app\",\"path\":\"/Applications/DSH Computer Use.app\"}}}\\n' \"$id\" ;;\n" +
		"    *requestPermission*) printf '{\"id\":\"%s\",\"result\":{\"accessibility\":true,\"screenRecording\":true,\"launchApplication\":{\"name\":\"DSH Computer Use.app\",\"path\":\"/Applications/DSH Computer Use.app\"}}}\\n' \"$id\" ;;\n" +
		"  esac\n" +
		"done\n"
	if err := os.WriteFile(executable, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return runtimePath, executable, requestLog
}

func TestOfficialGuideSpeaksTheHelperPermissionProtocol(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture helper is a POSIX shell script")
	}
	runtimePath, executable, requestLog := fixtureRuntime(t, true)
	resolved, err := helperExecutable(runtimePath)
	if err != nil || resolved != executable {
		t.Fatalf("helper executable = %q (%v), want %q", resolved, err, executable)
	}
	guide, err := startOfficialGuide(resolved)
	if err != nil {
		t.Fatal(err)
	}
	defer guide.close()

	status, err := guide.status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !status.Supported || status.Engine != EngineOfficial || !status.Accessibility || status.ScreenRecording {
		t.Fatalf("status = %#v", status)
	}
	if status.Application.Name != "DSH Computer Use.app" || status.Application.Path == "" {
		t.Fatalf("application = %#v", status.Application)
	}

	requested, err := guide.request(context.Background(), ScreenRecording, Copy{
		Instruction: "Drag {application} to the list", BackLabel: "Back", FinderLabel: "Show in Finder",
		UnavailableMessage: "Application unavailable", SettingsMessage: "Open System Settings", PollIntervalMS: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !requested.ScreenRecording {
		t.Fatalf("requested status = %#v", requested)
	}
	frames, err := os.ReadFile(requestLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"method":"permissionStatus"`, `"method":"requestPermission"`, `"permission":"screenRecording"`, `"pollIntervalMs":1000`, `"instruction":"Drag {application} to the list"`} {
		if !strings.Contains(string(frames), want) {
			t.Fatalf("helper frames %q missing %s", frames, want)
		}
	}
}

func TestOfficialGuideNeedsAPublishedHelperGeneration(t *testing.T) {
	runtimePath, _, _ := fixtureRuntime(t, false)
	if _, err := helperExecutable(runtimePath); unavailableCode(err) != UnavailableHelper {
		t.Fatalf("helper executable error = %v, want %s", err, UnavailableHelper)
	}
	service := New(func() string { return EngineOfficial }, func(context.Context) (string, error) { return runtimePath, nil })
	status, err := service.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Supported || status.Unavailable != UnavailableHelper || status.Engine != EngineOfficial {
		t.Fatalf("status = %#v", status)
	}
}
