//go:build !darwin

package desktopapp

import (
	"github.com/local/dsh-work/internal/settings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type applicationMenuCallbacks struct {
	openSettings func(section string)
	showWindow   func()
	emitAction   func(action string)
	openURL      func(url string)
}

func installApplicationMenu(*application.App, settings.Locale, applicationMenuCallbacks) {}
