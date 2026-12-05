package desktopapp

import (
	"encoding/json"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestPermissionPresentationReadinessDoesNotSurviveRequestOrHide(t *testing.T) {
	p := &browserPermissionWindow{}
	p.setRequestID("first")
	if p.markRendered("first") {
		t.Fatal("hidden window acquired ready content")
	}
	p.shown = true
	if !p.markRendered("first") || p.markRendered("first") {
		t.Fatal("current content readiness was not recorded once")
	}
	p.setRequestID("next")
	if p.renderedID != "" || p.markRendered("first") || !p.markRendered("next") {
		t.Fatal("late old request report changed replacement readiness")
	}
	p.setRequestID("")
	p.shown = false
	if p.renderedID != "" || p.markRendered("next") {
		t.Fatal("hidden/closed request retained ready content")
	}
}

func TestIsWorkspaceOpenURL(t *testing.T) {
	for _, raw := range []string{"dsh-work://open", "dsh://open"} {
		if !isWorkspaceOpenURL(raw) {
			t.Errorf("isWorkspaceOpenURL(%q) = false, want true", raw)
		}
	}
	for _, raw := range []string{
		"https://open",
		"dsh-work://settings",
		"dsh-work://user@open",
		"dsh-work://open:80",
		"dsh-work://open/path",
		"dsh-work://open?token=secret",
		"dsh-work://open#fragment",
	} {
		if isWorkspaceOpenURL(raw) {
			t.Errorf("isWorkspaceOpenURL(%q) = true, want false", raw)
		}
	}
}

func TestWebviewPermissionsBySurface(t *testing.T) {
	for _, tc := range []struct {
		name           string
		wantMicrophone application.Permission
	}{
		{name: "workspace", wantMicrophone: application.PermissionAllow},
		{name: "settings", wantMicrophone: application.PermissionDeny},
	} {
		t.Run(tc.name, func(t *testing.T) {
			permissions := webviewPermissions(tc.name)
			if got := permissions[application.PermissionMicrophone]; got != tc.wantMicrophone {
				t.Errorf("microphone = %v, want %v", got, tc.wantMicrophone)
			}
			for _, cap := range []application.PermissionType{
				application.PermissionCamera,
				application.PermissionGeolocation,
				application.PermissionNotifications,
				application.PermissionClipboardRead,
			} {
				if got := permissions[cap]; got != application.PermissionDeny {
					t.Errorf("permission %v = %v, want deny", cap, got)
				}
			}
		})
	}
}

func TestOneShotCommandPayloadsSurviveWailsValidation(t *testing.T) {
	processor := application.NewWailsEventProcessor(func(*application.CustomEvent) {})
	for name, raw := range map[string]string{
		"notification-failure": `true`,
		"background-stopping":  `true`,
		"dsh-open-session":     `{"id":"7","sessionId":"child","parentSessionId":"parent"}`,
		"dsh-answer-approval":  `{"instance":"page-1","sessionId":"session-1","key":"approval:1","outcome":"allowed-once"}`,
	} {
		t.Run(name, func(t *testing.T) {
			data, known, err := commandData(name, json.RawMessage(raw))
			if err != nil || !known {
				t.Fatalf("commandData = %#v, known=%v, err=%v", data, known, err)
			}
			if err := processor.Emit(&application.CustomEvent{Name: name, Data: data}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
