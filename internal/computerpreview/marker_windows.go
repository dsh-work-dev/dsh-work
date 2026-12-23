package computerpreview

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"unsafe"

	"github.com/local/dsh-work/internal/animator"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/image/draw"
)

// The composited thumbnail contains only the source HWND, not the separate
// desktop animation. Map its tip into the actual cropped content rectangle.
type marker struct {
	bitmap *image.RGBA
	last   image.Rectangle
}

func (n *platform) hideMarker() {
	if n.cursor != 0 && !n.drawn.last.Empty() {
		w32.ShowWindow(n.cursor, w32.SW_HIDE)
	}
	n.drawn.last = image.Rectangle{}
}

func (n *platform) markerFor(s State, icon pointerInfo) {
	if !n.live || !n.mapped || !s.HasPoint || s.X < 0 || s.Y < 0 || s.X >= float64(n.shape.X) || s.Y >= float64(n.shape.Y) || icon.Width <= 0 {
		n.hideMarker()
		return
	}
	tip := image.Pt(int(math.Round(s.X*float64(n.content.Dx())/float64(n.shape.X))), int(math.Round(s.Y*float64(n.content.Dy())/float64(n.shape.Y))))
	at := n.content.Min.Add(tip).Sub(image.Pt(n.px(icon.Hotspot.X), n.px(icon.Hotspot.Y)))
	size := image.Pt(n.px(icon.Width), n.px(icon.Height))
	target := image.Rectangle{Min: at, Max: at.Add(size)}.Intersect(n.content)
	if target.Empty() {
		n.hideMarker()
		return
	}
	if n.drawn.bitmap == nil || n.drawn.bitmap.Bounds().Size() != size {
		src, err := png.Decode(bytes.NewReader(animator.PointerPNG()))
		if err != nil {
			n.hideMarker()
			return
		}
		img := image.NewRGBA(image.Rectangle{Max: size})
		draw.CatmullRom.Scale(img, img.Bounds(), src, src.Bounds(), draw.Src, nil)
		// Top-down DIBs require BGRA with premultiplied alpha.
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
		}
		n.drawn.bitmap = img
	}
	if n.cursor == 0 {
		n.cursor = popup(n.hwnd, w32.WS_EX_LAYERED|w32.WS_EX_TRANSPARENT)
	}
	if n.cursor == 0 {
		return
	}
	if paintMarker(n.cursor, n.drawn.bitmap, target, target.Min.Sub(at)) {
		w32.ShowWindow(n.cursor, w32.SW_SHOWNOACTIVATE)
		n.drawn.last = target
	} else {
		n.hideMarker()
	}
}

func paintMarker(hwnd w32.HWND, img *image.RGBA, box image.Rectangle, offset image.Point) bool {
	dc := w32.CreateCompatibleDC(0)
	if dc == 0 {
		return false
	}
	defer w32.DeleteDC(dc)
	var bi w32.BITMAPINFO
	bi.BmiHeader = w32.BITMAPINFOHEADER{BiSize: uint32(unsafe.Sizeof(bi.BmiHeader)), BiWidth: int32(img.Bounds().Dx()), BiHeight: -int32(img.Bounds().Dy()), BiPlanes: 1, BiBitCount: 32}
	var bits unsafe.Pointer
	bmp := w32.CreateDIBSection(dc, &bi, 0, &bits, 0, 0)
	if bmp == 0 {
		return false
	}
	defer w32.DeleteObject(w32.HGDIOBJ(bmp))
	copy(unsafe.Slice((*byte)(bits), len(img.Pix)), img.Pix)
	prev := w32.SelectObject(dc, w32.HGDIOBJ(bmp))
	defer w32.SelectObject(dc, prev)
	pos := w32.POINT{X: int32(box.Min.X), Y: int32(box.Min.Y)}
	size := w32.SIZE{CX: int32(box.Dx()), CY: int32(box.Dy())}
	src := w32.POINT{X: int32(offset.X), Y: int32(offset.Y)}
	blend := w32.BLENDFUNCTION{SourceConstantAlpha: 255, AlphaFormat: w32.AC_SRC_ALPHA}
	return w32.UpdateLayeredWindow(hwnd, 0, &pos, &size, dc, &src, 0, &blend, w32.ULW_ALPHA)
}
