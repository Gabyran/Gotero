package app

import (
	"image"
	"image/color"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type previewCursorState struct {
	x, y       float32
	visible    bool
	rippleX    float32
	rippleY    float32
	rippleStep int // 0 = inactive, 1..rippleMax = animating
}

const previewRippleMax = 10

// parsePreviewScopes parses comma-separated scopes from GOTERO_PREVIEW_SCOPES.
// Empty or "all" enables every scope.
func parsePreviewScopes(raw string) map[string]bool {
	all := map[string]bool{
		"library": true,
		"reader":  true,
		"sync":    true,
		"capture": true,
		"command": true,
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "all") {
		return all
	}
	out := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			continue
		}
		if p == "all" {
			return all
		}
		if all[p] {
			out[p] = true
		}
	}
	if len(out) == 0 {
		return all
	}
	return out
}

// withPreviewCaption wraps a mygo view with a floating bottom caption bar.
func withPreviewCaption(inner func(), caption *ui.Signal[string]) func() {
	return func() {
		inner()
		if caption == nil {
			return
		}
		ui.Show(func() bool { return strings.TrimSpace(caption.Get()) != "" }, func() {
			ui.Overlay(func() {
				ui.Row().Key("preview-caption-wrap").Style(
					s.Position(s.Absolute), s.Left(0), s.Top(uiPreviewHeight-54),
					s.Width(uiPreviewWidth), s.Height(40), s.Justify(s.Center), s.Align(s.Center),
				).Children(func() {
					ui.Box().Key("preview-caption-pill").Style(
						s.Padding(7, 16), s.Radius(999),
						s.Background(s.RGBA(15, 23, 42, 0.86)),
						s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.16)),
						s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Color: s.RGBA(0, 0, 0, 0.30)}),
					).Children(func() {
						ui.Text(caption.Get).Style(s.FontSize(13), s.TextColor(s.Hex("#f8fafc")))
					})
				})
			})
		})
	}
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func blendPixel(img *image.RGBA, x, y int, c color.NRGBA) {
	if c.A == 0 {
		return
	}
	b := img.Bounds()
	if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
		return
	}
	off := img.PixOffset(x, y)
	sa := uint32(c.A)
	inv := 255 - sa
	img.Pix[off+0] = uint8((uint32(c.R)*sa + uint32(img.Pix[off+0])*inv + 127) / 255)
	img.Pix[off+1] = uint8((uint32(c.G)*sa + uint32(img.Pix[off+1])*inv + 127) / 255)
	img.Pix[off+2] = uint8((uint32(c.B)*sa + uint32(img.Pix[off+2])*inv + 127) / 255)
	img.Pix[off+3] = 255
}

func drawClickRipple(img *image.RGBA, cx, cy float32, step int) {
	if step <= 0 || step > previewRippleMax {
		return
	}
	progress := float64(step) / float64(previewRippleMax)
	radius := 6.0 + progress*22.0
	ringAlpha := uint8(math.Round((1.0 - progress) * 210.0))
	fillAlpha := uint8(math.Round((1.0 - progress) * 55.0))
	rMax := int(math.Ceil(radius + 3))
	ix, iy := int(math.Round(float64(cx))), int(math.Round(float64(cy)))
	for dy := -rMax; dy <= rMax; dy++ {
		for dx := -rMax; dx <= rMax; dx++ {
			d := math.Hypot(float64(dx), float64(dy))
			if d <= radius-1.5 {
				blendPixel(img, ix+dx, iy+dy, color.NRGBA{R: 37, G: 99, B: 235, A: fillAlpha})
			} else if math.Abs(d-radius) <= 1.75 {
				edge := 1.0 - math.Abs(d-radius)/1.75
				a := uint8(math.Round(float64(ringAlpha) * edge))
				blendPixel(img, ix+dx, iy+dy, color.NRGBA{R: 37, G: 99, B: 235, A: a})
			}
		}
	}
}

// macOS-style vector pointer polygon (tip at 0,0)
var pointerPoly = [][2]float64{
	{0, 0},
	{0, 19.5},
	{4.6, 15.3},
	{7.9, 22.0},
	{10.6, 20.6},
	{7.4, 14.0},
	{13.4, 14.0},
}

func pointInPoly(px, py float64, poly [][2]float64) bool {
	inside := false
	j := len(poly) - 1
	for i := 0; i < len(poly); i++ {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi+1e-9)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

func distToSegment(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	if dx == 0 && dy == 0 {
		return math.Hypot(px-x1, py-y1)
	}
	t := ((px-x1)*dx + (py-y1)*dy) / (dx*dx + dy*dy)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

func distToPolyEdge(px, py float64, poly [][2]float64) float64 {
	best := 1e9
	for i := 0; i < len(poly); i++ {
		j := (i + 1) % len(poly)
		d := distToSegment(px, py, poly[i][0], poly[i][1], poly[j][0], poly[j][1])
		if d < best {
			best = d
		}
	}
	return best
}

func drawPointer(img *image.RGBA, x, y float32) {
	ox, oy := int(math.Round(float64(x))), int(math.Round(float64(y)))
	// Soft drop shadow
	for py := -2; py <= 26; py++ {
		for px := -2; px <= 18; px++ {
			fx, fy := float64(px)-1.5, float64(py)-2.0
			if pointInPoly(fx, fy, pointerPoly) || distToPolyEdge(fx, fy, pointerPoly) <= 1.6 {
				blendPixel(img, ox+px, oy+py, color.NRGBA{R: 0, G: 0, B: 0, A: 56})
			}
		}
	}
	// White crisp border + dark pointer fill
	for py := -2; py <= 25; py++ {
		for px := -2; px <= 17; px++ {
			fx, fy := float64(px), float64(py)
			inside := pointInPoly(fx, fy, pointerPoly)
			dEdge := distToPolyEdge(fx, fy, pointerPoly)
			if inside {
				if dEdge <= 1.0 {
					blendPixel(img, ox+px, oy+py, color.NRGBA{R: 255, G: 255, B: 255, A: 245})
				} else {
					blendPixel(img, ox+px, oy+py, color.NRGBA{R: 24, G: 24, B: 27, A: 255})
				}
			} else if dEdge <= 1.35 {
				a := uint8(math.Round((1.0 - dEdge/1.35) * 245.0))
				blendPixel(img, ox+px, oy+py, color.NRGBA{R: 255, G: 255, B: 255, A: a})
			}
		}
	}
}

func easeInOutCubic(t float64) float64 {
	if t < 0.5 {
		return 4 * t * t * t
	}
	p := -2*t + 2
	return 1 - (p*p*p)/2
}

func (r *uiPreviewRecorder) compositeCursor(img *image.RGBA) *image.RGBA {
	if !r.cursor.visible && r.cursor.rippleStep == 0 {
		return img
	}
	out := cloneRGBA(img)
	if r.cursor.rippleStep > 0 {
		drawClickRipple(out, r.cursor.rippleX, r.cursor.rippleY, r.cursor.rippleStep)
	}
	if r.cursor.visible {
		drawPointer(out, r.cursor.x, r.cursor.y)
	}
	return out
}

func (r *uiPreviewRecorder) captureFrame(tt *ui.Tester) []byte {
	r.t.Helper()
	raw := r.encodeFrame(tt)
	r.writeFrameBytes(raw)
	if r.cursor.rippleStep > 0 {
		r.cursor.rippleStep++
		if r.cursor.rippleStep > previewRippleMax {
			r.cursor.rippleStep = 0
		}
	}
	return raw
}

func (r *uiPreviewRecorder) glideTo(tt *ui.Tester, x, y float32, frames int) {
	r.t.Helper()
	if !r.cursor.visible {
		r.cursor.x = float32(uiPreviewWidth) * 0.52
		r.cursor.y = float32(uiPreviewHeight) * 0.52
		r.cursor.visible = true
	}
	if frames < 1 {
		frames = 1
	}
	x0, y0 := r.cursor.x, r.cursor.y
	for i := 1; i <= frames; i++ {
		e := float32(easeInOutCubic(float64(i) / float64(frames)))
		r.cursor.x = x0 + (x-x0)*e
		r.cursor.y = y0 + (y-y0)*e
		tt.MoveTo(ui.Point{X: r.cursor.x, Y: r.cursor.y})
		r.captureFrame(tt)
	}
}

func (r *uiPreviewRecorder) glideAndClickAt(tt *ui.Tester, cx, cy float32, moveFrames int) []byte {
	r.t.Helper()
	r.glideTo(tt, cx, cy, moveFrames)
	r.captureFrame(tt)
	r.captureFrame(tt)
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	r.cursor.rippleX = cx
	r.cursor.rippleY = cy
	r.cursor.rippleStep = 1
	var last []byte
	for i := 0; i < 6; i++ {
		last = r.captureFrame(tt)
	}
	return last
}

func (r *uiPreviewRecorder) glideAndClick(tt *ui.Tester, label string, moveFrames int) []byte {
	r.t.Helper()
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RolePopUpButton, label); ok {
		b := info.Bounds
		return r.glideAndClickAt(tt, b.X+b.W/2, b.Y+b.H/2, moveFrames)
	}
	rect, ok := tt.Find(label)
	if !ok {
		// Fall back to direct Click so the test reports the exact missing text.
		if err := tt.Click(label); err != nil {
			r.t.Fatalf("glideAndClick(%q): %v", label, err)
		}
		return r.captureFrame(tt)
	}
	cx := rect.X + rect.W/2
	cy := rect.Y + rect.H/2
	r.glideTo(tt, cx, cy, moveFrames)
	// Hover pause before click
	r.captureFrame(tt)
	r.captureFrame(tt)
	// Trigger click + ripple
	if err := tt.Click(label); err != nil {
		r.t.Fatalf("glideAndClick(%q): %v", label, err)
	}
	r.cursor.rippleX = cx
	r.cursor.rippleY = cy
	r.cursor.rippleStep = 1
	var last []byte
	for i := 0; i < 6; i++ {
		last = r.captureFrame(tt)
	}
	return last
}
