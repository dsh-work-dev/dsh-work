//go:build darwin

package desktopapp

import (
	"github.com/local/dsh-work/internal/nativeui"
	"github.com/local/dsh-work/internal/settings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	docsURL            = "https://github.com/dsh-work-dev/dsh-work/tree/main/docs"
	feedbackDesktopURL = "https://github.com/dsh-work-dev/dsh-work/issues"
	feedbackDSHURL     = "https://github.com/deepseek-ai/deepseek-harness/issues"
)

type applicationMenuCallbacks struct {
	openSettings func(section string)
	showWindow   func()
	emitAction   func(action string)
	openURL      func(url string)
}

func installApplicationMenu(desktop *application.App, locale settings.Locale, callbacks applicationMenuCallbacks) {
	if desktop == nil {
		return
	}
	labels := nativeui.LabelsFor(locale)
	menu := desktop.Menu.New()

	appMenu := menu.AddSubmenu(appName)
	appMenu.Add(labels.About).OnClick(func(*application.Context) {
		callbacks.openSettings("about")
	})
	appMenu.Add(labels.CheckUpdates).OnClick(func(*application.Context) {
		callbacks.showWindow()
		callbacks.emitAction("check-updates")
	})
	appMenu.AddSeparator()
	appMenu.Add(labels.Settings + "…").SetAccelerator("CmdOrCtrl+,").OnClick(func(*application.Context) {
		callbacks.openSettings("themes")
	})
	appMenu.Add(labels.QuickStart).OnClick(func(*application.Context) {
		callbacks.showWindow()
		callbacks.emitAction("open-quickstart")
	})
	appMenu.AddSeparator()
	appMenu.Add(labels.RestartDSH).OnClick(func(*application.Context) {
		callbacks.showWindow()
		callbacks.emitAction("restart")
	})
	appMenu.AddSeparator()
	appMenu.AddRole(application.ServicesMenu)
	appMenu.AddSeparator()
	appMenu.AddRole(application.Hide)
	appMenu.AddRole(application.HideOthers)
	appMenu.AddRole(application.UnHide)
	appMenu.AddSeparator()
	appMenu.Add(labels.Quit).SetAccelerator("CmdOrCtrl+Q").OnClick(func(*application.Context) {
		callbacks.emitAction("quit")
	})

	menu.AddRole(application.EditMenu)

	viewMenu := menu.AddSubmenu(labels.View)
	viewMenu.Add(labels.Reload).SetAccelerator("CmdOrCtrl+R").OnClick(func(*application.Context) {
		callbacks.emitAction("refresh")
	})
	viewMenu.AddSeparator()
	viewMenu.Add(labels.ZoomIn).SetAccelerator("CmdOrCtrl+=").OnClick(func(*application.Context) {
		callbacks.emitAction("zoom-in")
	})
	viewMenu.Add(labels.ZoomOut).SetAccelerator("CmdOrCtrl+-").OnClick(func(*application.Context) {
		callbacks.emitAction("zoom-out")
	})
	viewMenu.Add(labels.ActualSize).SetAccelerator("CmdOrCtrl+0").OnClick(func(*application.Context) {
		callbacks.emitAction("zoom-reset")
	})
	viewMenu.AddSeparator()
	viewMenu.Add(labels.Fullscreen).SetAccelerator("Ctrl+Cmd+F").OnClick(func(*application.Context) {
		callbacks.emitAction("fullscreen")
	})

	menu.AddRole(application.WindowMenu)

	helpMenu := menu.AddSubmenu(labels.Help)
	helpMenu.Add(labels.Docs).OnClick(func(*application.Context) {
		callbacks.openURL(docsURL)
	})
	helpMenu.Add(labels.QuickStart).OnClick(func(*application.Context) {
		callbacks.showWindow()
		callbacks.emitAction("open-quickstart")
	})
	helpMenu.AddSeparator()
	helpMenu.Add(labels.Diagnostics).OnClick(func(*application.Context) {
		callbacks.openSettings("diagnostics")
	})
	helpMenu.Add(labels.CopyDiagnostics).OnClick(func(*application.Context) {
		callbacks.showWindow()
		callbacks.emitAction("copy-diagnostics")
	})
	helpMenu.Add(labels.DevTools).OnClick(func(*application.Context) {
		callbacks.emitAction("devtools")
	})
	helpMenu.AddSeparator()
	helpMenu.Add(labels.ReportDesktopIssue).OnClick(func(*application.Context) {
		callbacks.openURL(feedbackDesktopURL)
	})
	helpMenu.Add(labels.ReportDSHIssue).OnClick(func(*application.Context) {
		callbacks.openURL(feedbackDSHURL)
	})

	desktop.Menu.SetApplicationMenu(menu)
}
