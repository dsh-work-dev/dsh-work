// Package computerpreview displays an authorized native window in a read-only
// panel owned by one workspace. It never requests an automation observation.
package computerpreview

import (
	"encoding/json"
	"io/fs"
	"math"
	"time"

	"github.com/local/dsh-work/internal/animator"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// State describes a single authorized window. X and Y are relative to its
// visible frame, in Windows physical pixels or Quartz points, not WebView CSS.
type State struct {
	WindowID    uint64
	PID         uint32
	X, Y        float64
	HasPoint    bool
	Motion      *animator.Cursor
	pressed     bool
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
	frame  *time.Timer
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
	p.sampleMotion()
	p.update()
}

// DWM and ScreenCaptureKit cannot host the web app's React overlay. Sample
// its native PointerCue locally: no per-frame IPC, input or extra captures.
func (p *Panel) sampleMotion() {
	s := &p.state
	m := s.Motion
	if m == nil || !s.HasPoint {
		return
	}
	elapsed := max(0, float64(time.Now().UnixMilli())-m.StartedAt)
	s.X, s.Y, s.pressed = m.ToX, m.ToY, false
	if m.ReducedMotion {
		return
	}
	// Match dsh-cua-animations' travel, contact and drag phases. Reopening
	// a preview joins an in-progress slide rather than replaying the click.
	t := elapsed - m.TravelMs
	switch {
	case t < 0:
		s.X, s.Y = glide(m.FromX, m.FromY, m.X, m.Y, elapsed/m.TravelMs)
	case m.ToX != m.X || m.ToY != m.Y:
		progress := (t - 275) / max(60, m.DragMs)
		if progress >= 1 {
			return
		}
		s.X, s.Y = glide(m.X, m.Y, m.ToX, m.ToY, max(0, progress))
		s.pressed = true
	case m.Clicks > 0:
		if m.Clicks > 1 && t >= 75+m.HoldMs {
			t -= 135 + m.HoldMs
		}
		if t >= 75+m.HoldMs {
			return
		}
		s.pressed = t >= 0
	default:
		return
	}
	if p.frame == nil {
		p.frame = time.AfterFunc(time.Second/60, func() {
			application.InvokeAsync(func() {
				p.frame = nil
				if p.closed || p.state.Motion == nil {
					return
				}
				p.sampleMotion()
				p.moveMarker()
			})
		})
	}
}

// The animator's cubic-bezier(.2, 0, .2, 1), evaluated at wall-clock progress.
func glide(x, y, toX, toY, progress float64) (float64, float64) {
	lo, hi := 0., 1.
	for range 12 {
		u := (lo + hi) / 2
		if .6*u*(1-u)+u*u*u < progress {
			lo = u
		} else {
			hi = u
		}
	}
	f := lo * lo * (3 - 2*lo)
	return x + (toX-x)*f, y + (toY-y)*f
}

func (p *Panel) Hide() {
	if !p.closed {
		if p.frame != nil && p.frame.Stop() {
			p.frame = nil
		}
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
