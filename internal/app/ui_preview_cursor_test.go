package app

import (
	"image"
	"image/color"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type previewTrailPoint struct {
	x, y  float32
	frame int
}

type previewClickRing struct {
	x, y  float32
	frame int
}

type previewCursorState struct {
	x, y    float32
	visible bool
	down    bool
	tick    int
	trail   []previewTrailPoint
	rings   []previewClickRing
}

const (
	previewTrailFrames      = 42
	previewRingFrames       = 27
	previewAimFrames        = 5
	previewPressFrames      = 3
	previewAfterClickFrames = 21
	previewHoverFrames      = 27
	previewAfterKeyFrames   = 15
	previewAfterTypeFrames  = 18
	previewAfterWheelFrames = 21
	previewWheelNotch       = 90
	previewBeforeShotFrames = 8
	previewSceneLeadFrames  = 14
	previewSceneTailFrames  = 18
)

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

var previewPointerRed = color.NRGBA{R: 255, G: 59, B: 48, A: 255}

func previewRed(alpha float64) color.NRGBA {
	c := previewPointerRed
	c.A = uint8(math.Round(255 * math.Min(1, math.Max(0, alpha))))
	return c
}

func drawCursorTrail(img *image.RGBA, trail []previewTrailPoint, tick int) {
	for i := 1; i < len(trail); i++ {
		a, b := trail[i-1], trail[i]
		age := float64(tick-b.frame) / previewTrailFrames
		if age >= 1 {
			continue
		}
		alpha := 0.75 * (1 - age)
		half := (3.5*(1-age) + 1) / 2
		x0, x1 := math.Min(float64(a.x), float64(b.x)), math.Max(float64(a.x), float64(b.x))
		y0, y1 := math.Min(float64(a.y), float64(b.y)), math.Max(float64(a.y), float64(b.y))
		pad := half + 1
		for py := int(math.Floor(y0 - pad)); py <= int(math.Ceil(y1+pad)); py++ {
			for px := int(math.Floor(x0 - pad)); px <= int(math.Ceil(x1+pad)); px++ {
				d := distToSegment(float64(px), float64(py), float64(a.x), float64(a.y), float64(b.x), float64(b.y))
				if cov := half + 0.5 - d; cov > 0 {
					blendPixel(img, px, py, previewRed(alpha*math.Min(1, cov)))
				}
			}
		}
	}
}

func drawCursorDisc(img *image.RGBA, cx, cy float32, radius, alpha float64) {
	rMax := int(math.Ceil(radius + 1))
	ix, iy := int(math.Round(float64(cx))), int(math.Round(float64(cy)))
	for dy := -rMax; dy <= rMax; dy++ {
		for dx := -rMax; dx <= rMax; dx++ {
			if cov := radius + 0.5 - math.Hypot(float64(dx), float64(dy)); cov > 0 {
				blendPixel(img, ix+dx, iy+dy, previewRed(alpha*math.Min(1, cov)))
			}
		}
	}
}

func drawClickRing(img *image.RGBA, cx, cy float32, age int) {
	if age < 0 || age >= previewRingFrames {
		return
	}
	k := float64(age) / previewRingFrames
	radius := 8 + 26*math.Sqrt(k)
	rMax := int(math.Ceil(radius + 3))
	ix, iy := int(math.Round(float64(cx))), int(math.Round(float64(cy)))
	for dy := -rMax; dy <= rMax; dy++ {
		for dx := -rMax; dx <= rMax; dx++ {
			if cov := 2 - math.Abs(math.Hypot(float64(dx), float64(dy))-radius); cov > 0 {
				blendPixel(img, ix+dx, iy+dy, previewRed((1-k)*math.Min(1, cov)))
			}
		}
	}
	drawCursorDisc(img, cx, cy, 5, 0.9*(1-k))
}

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

	for py := -2; py <= 26; py++ {
		for px := -2; px <= 18; px++ {
			fx, fy := float64(px)-1.5, float64(py)-2.0
			if pointInPoly(fx, fy, pointerPoly) || distToPolyEdge(fx, fy, pointerPoly) <= 1.6 {
				blendPixel(img, ox+px, oy+py, color.NRGBA{R: 0, G: 0, B: 0, A: 56})
			}
		}
	}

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
	cs := &r.cursor
	if !cs.visible {
		return img
	}
	out := cloneRGBA(img)
	drawCursorTrail(out, cs.trail, cs.tick)
	for _, ring := range cs.rings {
		drawClickRing(out, ring.x, ring.y, cs.tick-ring.frame)
	}
	if cs.down {
		drawCursorDisc(out, cs.x, cs.y, 14, 0.35)
	}
	drawPointer(out, cs.x, cs.y)
	return out
}

func (r *uiPreviewRecorder) cursorAnimating() bool {
	cs := &r.cursor
	if !cs.visible {
		return false
	}
	if cs.down || len(cs.rings) > 0 {
		return true
	}
	return len(cs.trail) > 1
}

func (r *uiPreviewRecorder) tickCursor() {
	cs := &r.cursor
	cs.tick++
	for len(cs.trail) > 0 && cs.tick-cs.trail[0].frame >= previewTrailFrames {
		cs.trail = cs.trail[1:]
	}
	for len(cs.rings) > 0 && cs.tick-cs.rings[0].frame >= previewRingFrames {
		cs.rings = cs.rings[1:]
	}
}

func (r *uiPreviewRecorder) captureFrame(tt *ui.Tester) []byte {
	r.t.Helper()
	r.drainUI()
	stepPreviewFrame(tt)
	img := tt.Image()
	if img == nil {
		r.t.Fatal("ui.Tester returned nil frame image")
	}
	b := img.Bounds()
	if b.Dx() != uiPreviewWidth || b.Dy() != uiPreviewHeight {
		r.t.Fatalf("unexpected frame size %dx%d, want %dx%d", b.Dx(), b.Dy(), uiPreviewWidth, uiPreviewHeight)
	}
	if previewColorCount(img) < 12 {
		r.t.Fatalf("frame %d looks blank (only %d sampled colors)", r.frameIdx+1, previewColorCount(img))
	}
	composited := r.compositeCursor(img)
	if composited == img {
		composited = cloneRGBA(img)
	}
	r.enqueueFrame(composited)
	r.tickCursor()
	return nil
}

func (r *uiPreviewRecorder) showCursor() {
	r.interactive = true
	if r.cursor.visible {
		return
	}
	r.cursor.x = float32(uiPreviewWidth) * 0.52
	r.cursor.y = float32(uiPreviewHeight) * 0.52
	r.cursor.visible = true
}

func (r *uiPreviewRecorder) moveCursor(tt *ui.Tester, x, y float32) {
	r.cursor.x, r.cursor.y = x, y
	r.cursor.trail = append(r.cursor.trail, previewTrailPoint{x: x, y: y, frame: r.cursor.tick})
	tt.MoveTo(ui.Point{X: x, Y: y})
}

func previewGlideFrames(dist float64) int {
	ms := math.Min(900, math.Max(250, dist*1.1))
	return max(8, int(math.Round(ms*uiPreviewFPS/1000)))
}

func (r *uiPreviewRecorder) glideTo(tt *ui.Tester, x, y float32, minFrames int) {
	r.t.Helper()
	r.showCursor()
	x0, y0 := r.cursor.x, r.cursor.y
	dist := math.Hypot(float64(x-x0), float64(y-y0))
	if dist < 1 {
		tt.MoveTo(ui.Point{X: x, Y: y})
		return
	}
	frames := max(previewGlideFrames(dist), minFrames)
	bendMax := math.Min(40, dist*0.08)
	for i := 1; i <= frames; i++ {
		t := float64(i) / float64(frames)
		e := easeInOutCubic(t)
		bend := math.Sin(math.Pi*t) * bendMax
		nx := float64(x0) + float64(x-x0)*e - float64(y-y0)/dist*bend
		ny := float64(y0) + float64(y-y0)*e + float64(x-x0)/dist*bend
		r.moveCursor(tt, float32(nx), float32(ny))
		r.captureFrame(tt)
	}
}

func (r *uiPreviewRecorder) pressHere(tt *ui.Tester, act func()) []byte {
	r.t.Helper()
	r.hold(tt, previewAimFrames)
	r.cursor.down = true
	r.cursor.rings = append(r.cursor.rings, previewClickRing{x: r.cursor.x, y: r.cursor.y, frame: r.cursor.tick})
	r.hold(tt, previewPressFrames)
	act()
	if r.afterAct != nil {
		r.afterAct(tt)
	}
	r.cursor.down = false
	return r.hold(tt, previewAfterClickFrames)
}

func (r *uiPreviewRecorder) glideAndClickAt(tt *ui.Tester, cx, cy float32, moveFrames int) []byte {
	r.t.Helper()
	r.glideTo(tt, cx, cy, moveFrames)
	return r.pressHere(tt, func() { tt.ClickAt(ui.Point{X: cx, Y: cy}) })
}

func (r *uiPreviewRecorder) glideAndPressAt(tt *ui.Tester, cx, cy float32, button string, double bool) []byte {
	r.t.Helper()
	r.glideTo(tt, cx, cy, 0)
	return r.pressHere(tt, func() {
		switch {
		case button == "right":
			tt.RightClickAt(ui.Point{X: cx, Y: cy})
		case double:
			tt.ClickCount(ui.Point{X: cx, Y: cy}, 2)
		default:
			tt.ClickAt(ui.Point{X: cx, Y: cy})
		}
	})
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
		if err := tt.Click(label); err != nil {
			r.t.Fatalf("glideAndClick(%q): %v", label, err)
		}
		return r.captureFrame(tt)
	}
	r.glideTo(tt, rect.X+rect.W/2, rect.Y+rect.H/2, moveFrames)
	return r.pressHere(tt, func() {
		if err := tt.Click(label); err != nil {
			r.t.Fatalf("glideAndClick(%q): %v", label, err)
		}
	})
}

func (r *uiPreviewRecorder) dragBetween(tt *ui.Tester, x0, y0, x1, y1 float32) []byte {
	r.t.Helper()
	r.glideTo(tt, x0, y0, 0)
	r.hold(tt, previewAimFrames)
	r.cursor.down = true
	r.cursor.rings = append(r.cursor.rings, previewClickRing{x: x0, y: y0, frame: r.cursor.tick})
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	r.hold(tt, previewPressFrames)
	frames := max(12, previewGlideFrames(math.Hypot(float64(x1-x0), float64(y1-y0)))+6)
	for i := 1; i <= frames; i++ {
		e := float32(easeInOutCubic(float64(i) / float64(frames)))
		r.moveCursor(tt, x0+(x1-x0)*e, y0+(y1-y0)*e)
		r.captureFrame(tt)
	}
	r.hold(tt, previewAimFrames)
	tt.Release(ui.Point{X: x1, Y: y1})
	r.cursor.down = false
	return r.hold(tt, previewAfterClickFrames)
}

func (r *uiPreviewRecorder) wheelBy(tt *ui.Tester, cx, cy, dx, dy float32) []byte {
	r.t.Helper()
	r.interactive = true
	var last []byte
	for math.Abs(float64(dx)) >= 1 || math.Abs(float64(dy)) >= 1 {
		nx := float32(math.Copysign(math.Min(math.Abs(float64(dx)), previewWheelNotch), float64(dx)))
		ny := float32(math.Copysign(math.Min(math.Abs(float64(dy)), previewWheelNotch), float64(dy)))
		tt.Wheel(ui.Point{X: cx, Y: cy}, nx, ny, false, 0)
		dx -= nx
		dy -= ny
		last = r.captureFrame(tt)
	}
	return last
}

func (r *uiPreviewRecorder) typeText(tt *ui.Tester, text string) []byte {
	r.t.Helper()
	r.interactive = true
	per := 2
	if len([]rune(text)) > 40 {
		per = 1
	}
	for _, ch := range text {
		tt.Type(string(ch))
		r.hold(tt, per)
	}
	return r.hold(tt, previewAfterTypeFrames)
}
