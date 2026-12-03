//go:build windows

package ocr

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

const testText = "GOTERO OCR TEST 2026"

func upscaleGray(src *image.Gray, factor int) *image.RGBA {
	sb := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, sb.Dx()*factor, sb.Dy()*factor))
	for y := 0; y < dst.Rect.Dy(); y++ {
		sy := (float64(y)+0.5)/float64(factor) - 0.5
		for x := 0; x < dst.Rect.Dx(); x++ {
			sx := (float64(x)+0.5)/float64(factor) - 0.5
			v := sampleGray(src, sx, sy)
			dst.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	return dst
}

func sampleGray(src *image.Gray, x, y float64) uint8 {
	sb := src.Bounds()
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x > float64(sb.Dx()-1) {
		x = float64(sb.Dx() - 1)
	}
	if y > float64(sb.Dy()-1) {
		y = float64(sb.Dy() - 1)
	}
	x0, y0 := int(x), int(y)
	x1, y1 := x0+1, y0+1
	if x1 >= sb.Dx() {
		x1 = sb.Dx() - 1
	}
	if y1 >= sb.Dy() {
		y1 = sb.Dy() - 1
	}
	fx, fy := x-float64(x0), y-float64(y0)
	p00 := float64(src.GrayAt(sb.Min.X+x0, sb.Min.Y+y0).Y)
	p10 := float64(src.GrayAt(sb.Min.X+x1, sb.Min.Y+y0).Y)
	p01 := float64(src.GrayAt(sb.Min.X+x0, sb.Min.Y+y1).Y)
	p11 := float64(src.GrayAt(sb.Min.X+x1, sb.Min.Y+y1).Y)
	top := p00*(1-fx) + p10*fx
	bottom := p01*(1-fx) + p11*fx
	return uint8(top*(1-fy) + bottom*fy)
}

func drawText(t *testing.T, text string, factor int) (*image.RGBA, image.Rectangle) {
	t.Helper()
	face := basicfont.Face7x13
	adv := font.MeasureString(face, text).Ceil()
	metrics := face.Metrics()
	height := (metrics.Ascent + metrics.Descent).Ceil()
	small := image.NewGray(image.Rect(0, 0, adv+4, height+4))
	draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
	d := &font.Drawer{
		Dst:  small,
		Src:  image.Black,
		Face: face,
		Dot:  fixed.P(2, 2+metrics.Ascent.Ceil()),
	}
	d.DrawString(text)
	img := upscaleGray(small, factor)
	drawn := image.Rect(2*factor, 2*factor, (2+adv)*factor, (2+height)*factor)
	return img, drawn
}

func TestRecognizeDrawnText(t *testing.T) {
	if !Available() {
		t.Skip("Windows OCR is not available")
	}
	if len(engineLangs) == 0 {
		t.Skip("no OCR language is installed")
	}
	img, drawn := drawText(t, testText, 8)
	lines, err := Recognize(context.Background(), img, nil)
	if err != nil {
		t.Fatalf("recognize: %v", err)
	}
	if len(lines) == 0 {
		t.Fatal("no text recognized")
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text)
		b.WriteString(" ")
	}
	text := b.String()
	t.Logf("recognized %q", text)
	upper := strings.ToUpper(text)
	for _, want := range []string{"GOTERO", "OCR", "TEST", "2026"} {
		if !strings.Contains(upper, want) {
			t.Fatalf("%q not found in %q", want, text)
		}
	}
	area := drawn.Inset(-24)
	found := false
	for _, l := range lines {
		if l.Bounds.Empty() {
			t.Fatalf("line %q has empty bounds", l.Text)
		}
		for _, w := range l.Words {
			if !w.Bounds.In(area) {
				t.Fatalf("word %q at %v is not inside the drawn area %v", w.Text, w.Bounds, area)
			}
			if strings.EqualFold(w.Text, "GOTERO") {
				found = true
			}
		}
	}
	if !found {
		for _, l := range lines {
			t.Logf("line %q %v", l.Text, l.Bounds)
			for _, w := range l.Words {
				t.Logf("  word %q %v", w.Text, w.Bounds)
			}
		}
		t.Fatal("word GOTERO not reported as a word")
	}
}

func TestRecognizeExplicitLanguage(t *testing.T) {
	if !Available() {
		t.Skip("Windows OCR is not available")
	}
	lang := ""
	for _, tag := range engineLangs {
		if langMatches("en-US", tag) {
			lang = tag
			break
		}
	}
	if lang == "" {
		t.Skip("no english OCR language is installed")
	}
	img, _ := drawText(t, "GOTERO 2026", 8)
	lines, err := Recognize(context.Background(), img, []string{lang})
	if err != nil {
		t.Fatalf("recognize with %q: %v", lang, err)
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text)
	}
	t.Logf("recognized %q with %s", b.String(), lang)
	if !strings.Contains(strings.ToUpper(b.String()), "GOTERO") {
		t.Fatalf("recognized %q", b.String())
	}
}

func TestRecognizeMissingLanguage(t *testing.T) {
	if !Available() {
		t.Skip("Windows OCR is not available")
	}
	img, _ := drawText(t, "GOTERO", 8)
	_, err := Recognize(context.Background(), img, []string{"zz-ZZ"})
	var langErr *LanguageError
	if !errors.As(err, &langErr) {
		t.Fatalf("err = %v, want LanguageError", err)
	}
	msg := err.Error()
	for _, want := range []string{"设置", "时间和语言", "光学字符识别"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message %q missing %q", msg, want)
		}
	}
}

func TestRecognizeCanceled(t *testing.T) {
	if !Available() {
		t.Skip("Windows OCR is not available")
	}
	img, _ := drawText(t, testText, 8)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Recognize(ctx, img, nil); err == nil {
		t.Fatal("expected error for canceled context")
	}
}
