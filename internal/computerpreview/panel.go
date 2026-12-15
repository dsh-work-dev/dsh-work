// Package computerpreview displays an authorized native window in a read-only
// panel owned by one workspace. It never requests an automation observation.
package computerpreview

import (
	"encoding/json"
	"io/fs"
	"math"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// State describes a single authorized window. X and Y are relative to its
// visible frame, in Windows physical pixels or Quartz points, not WebView CSS.
type State struct {
	WindowID    uint64
	PID         uint32
	X, Y        float64
	HasPoint    bool
	Locale, App string
	Zoom        float64
}

type pointerInfo struct {
	Width, Height float64
	Hotspot       struct{ X, Y float64 }
}

type labels struct{ title, observe, unavailable, allow, settings string }

func copyFor(locale string) labels {
	switch locale {
	case "zh-CN":
		return labels{"实时预览", "旁观", "实时预览不可用", "开启实时预览", "打开录屏设置"}
	case "ja-JP":
		return labels{"ライブプレビュー", "見守る", "プレビューを表示できません", "プレビューを有効にする", "画面収録設定を開く"}
	default:
		return labels{"Live preview", "Watch", "Preview unavailable", "Enable live preview", "Open recording settings"}
	}
}

// Panel is confined to the workspace UI thread. Close before destroying its
// owner. The app owns the task; neither hiding nor dismissing cancels it.
type Panel struct {
	owner  *application.WebviewWindow
	action func(string)
	state  State
	icon   pointerInfo
	native platform
	closed bool
}

func New(_ *application.App, owner *application.WebviewWindow, assets fs.FS, action func(string)) *Panel {
	p := &Panel{owner: owner, action: action}
	if assets != nil {
		if data, err := fs.ReadFile(assets, "frontend/dist/branding/agent-pointer.json"); err == nil {
			var icon pointerInfo
			if json.Unmarshal(data, &icon) == nil && icon.Width > 0 && icon.Height > 0 {
				p.icon = icon
			}
		}
	}
	return p
}

func (p *Panel) Update(s State) {
	if p.closed || p.owner == nil {
		return
	}
	if s.WindowID == 0 || s.PID == 0 {
		p.Hide()
		return
	}
	if s.Zoom <= 0 {
		s.Zoom = p.owner.GetZoom()
	}
	if math.IsNaN(s.Zoom) || math.IsInf(s.Zoom, 0) || s.Zoom <= 0 {
		s.Zoom = 1
	}
	if math.IsNaN(s.X) || math.IsNaN(s.Y) || math.IsInf(s.X, 0) || math.IsInf(s.Y, 0) {
		s.HasPoint = false
	}
	if s.App == "" {
		s.App = copyFor(s.Locale).title
	}
	if p.state.WindowID != s.WindowID || p.state.PID != s.PID {
		p.Hide()
	}
	p.state = s
	p.update()
}

func (p *Panel) Hide() {
	if !p.closed {
		p.state = State{}
		p.hide()
	}
}

func (p *Panel) Close() {
	if !p.closed {
		p.Hide()
		p.closed = true
		p.close()
	}
}
