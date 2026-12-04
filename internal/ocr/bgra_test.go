package ocr

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"reflect"
	"strings"
	"testing"

	"gotero/internal/i18n"
)

func TestBGRAStraightCopy(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 0, color.RGBA{})
	pix := bgraPixels(img, 2, 1)
	if len(pix) != 8 {
		t.Fatalf("len = %d, want 8", len(pix))
	}
	if got := [4]byte{pix[0], pix[1], pix[2], pix[3]}; got != [4]byte{0, 0, 255, 255} {
		t.Fatalf("red pixel = %v, want BGRA 0 0 255 255", got)
	}
	if got := [4]byte{pix[4], pix[5], pix[6], pix[7]}; got != [4]byte{255, 255, 255, 255} {
		t.Fatalf("transparent pixel = %v, want white", got)
	}
}

func TestBGRAHonoursBounds(t *testing.T) {
	img := image.NewRGBA(image.Rect(5, 7, 7, 8))
	img.Set(5, 7, color.RGBA{G: 255, A: 255})
	pix := bgraPixels(img, 2, 1)
	if got := [4]byte{pix[0], pix[1], pix[2], pix[3]}; got != [4]byte{0, 255, 0, 255} {
		t.Fatalf("pixel = %v, want green", got)
	}
}

func TestBGRADownscaleAverages(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 1))
	img.Set(0, 0, color.RGBA{A: 255})
	img.Set(1, 0, color.RGBA{A: 255})
	img.Set(2, 0, color.RGBA{R: 255, A: 255})
	img.Set(3, 0, color.RGBA{R: 255, A: 255})
	pix := bgraPixels(img, 2, 1)
	if len(pix) != 8 {
		t.Fatalf("len = %d, want 8", len(pix))
	}
	if pix[2] != 0 {
		t.Fatalf("first column red = %d, want 0", pix[2])
	}
	if pix[6] != 255 {
		t.Fatalf("second column red = %d, want 255", pix[6])
	}
}

func TestFitBitmapSize(t *testing.T) {
	cases := []struct {
		w, h, maxSide, minSide int
		wantW, wantH           int
	}{
		{1000, 500, 0, 0, 1000, 500},
		{4000, 2000, 1000, 0, 1000, 500},
		{2000, 4000, 1000, 0, 500, 1000},
		{10, 5, 0, 40, 80, 40},
		{10, 5, 0, 0, 10, 5},
		{20, 10, 100, 40, 80, 40},
		{100, 10, 50, 40, 50, 5},
	}
	for _, c := range cases {
		gotW, gotH := fitBitmapSize(c.w, c.h, c.maxSide, c.minSide)
		if gotW != c.wantW || gotH != c.wantH {
			t.Fatalf("fitBitmapSize(%d,%d,%d,%d) = %d,%d want %d,%d",
				c.w, c.h, c.maxSide, c.minSide, gotW, gotH, c.wantW, c.wantH)
		}
	}
}

func TestBitmapScaleToImage(t *testing.T) {
	s := newBitmapScale(image.Rect(10, 20, 110, 70), 50, 25)
	got := s.toImage(floatRect{X: 0, Y: 0, W: 50, H: 25})
	if want := image.Rect(10, 20, 110, 70); got != want {
		t.Fatalf("full rect = %v, want %v", got, want)
	}
	got = s.toImage(floatRect{X: 10, Y: 5, W: 10, H: 5})
	if want := image.Rect(30, 30, 50, 40); got != want {
		t.Fatalf("inner rect = %v, want %v", got, want)
	}
	s = newBitmapScale(image.Rect(0, 0, 2000, 1000), 1000, 500)
	got = s.toImage(floatRect{X: 100, Y: 100, W: 100, H: 50})
	if want := image.Rect(200, 200, 400, 300); got != want {
		t.Fatalf("scaled rect = %v, want %v", got, want)
	}
	if empty := (bitmapScale{}).toImage(floatRect{}); !empty.Empty() {
		t.Fatalf("zero scale = %v, want empty", empty)
	}
}

func TestBuildLines(t *testing.T) {
	raw := []rawLine{
		{Text: "second", Words: []rawWord{
			{Text: "second", Bounds: image.Rect(0, 40, 60, 60)},
		}},
		{Text: "first line", Words: []rawWord{
			{Text: "first", Bounds: image.Rect(0, 0, 40, 20)},
			{Text: "line", Bounds: image.Rect(50, 0, 90, 20)},
			{Text: "  ", Bounds: image.Rect(90, 0, 99, 20)},
			{Text: "zero", Bounds: image.Rectangle{}},
		}},
		{Text: "", Words: []rawWord{}},
	}
	lines := buildLines(raw)
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2", len(lines))
	}
	if lines[0].Text != "first line" || lines[1].Text != "second" {
		t.Fatalf("order = %q, %q", lines[0].Text, lines[1].Text)
	}
	if want := image.Rect(0, 0, 90, 20); lines[0].Bounds != want {
		t.Fatalf("bounds = %v, want %v", lines[0].Bounds, want)
	}
	if len(lines[0].Words) != 2 {
		t.Fatalf("words = %d, want 2", len(lines[0].Words))
	}
	if lines[0].Confidence != 1 {
		t.Fatalf("confidence = %v, want 1", lines[0].Confidence)
	}
	if textScore(lines) != len("firstlinesecond") {
		t.Fatalf("score = %d", textScore(lines))
	}
}

func TestBuildLinesJoinsWords(t *testing.T) {
	lines := buildLines([]rawLine{{Words: []rawWord{
		{Text: "hello", Bounds: image.Rect(0, 0, 10, 10)},
		{Text: "world", Bounds: image.Rect(12, 0, 22, 10)},
	}}})
	if len(lines) != 1 || lines[0].Text != "hello world" {
		t.Fatalf("lines = %+v", lines)
	}
}

func TestLangMatches(t *testing.T) {
	cases := []struct {
		want, have string
		match      bool
	}{
		{"en-US", "en-US", true},
		{"en-US", "en-GB", true},
		{"en", "en-US", true},
		{"zh-Hans", "zh-Hans-CN", true},
		{"zh-Hans-CN", "zh-Hans", true},
		{"zh", "zh-Hans-CN", true},
		{"zh-Hans", "zh-Hant-TW", false},
		{"es-ES", "es-MX", true},
		{"es-ES", "en-US", false},
		{"ja-JP", "ja", true},
		{"", "en-US", false},
		{"en-US", "", false},
		{"ZH_hans", "zh-Hans-CN", true},
	}
	for _, c := range cases {
		if got := langMatches(c.want, c.have); got != c.match {
			t.Fatalf("langMatches(%q, %q) = %v, want %v", c.want, c.have, got, c.match)
		}
	}
}

func TestLangDisplayName(t *testing.T) {
	if got := langDisplayName("zh-Hans-CN"); !strings.Contains(got, "中文") {
		t.Fatalf("zh-Hans-CN = %q", got)
	}
	if got := langDisplayName("es-ES"); !strings.Contains(got, "西班牙语") {
		t.Fatalf("es-ES = %q", got)
	}
	if got := langDisplayName("xx-YY"); got != "xx-YY" {
		t.Fatalf("unknown = %q", got)
	}
}

func TestLanguageErrorMessage(t *testing.T) {
	err := &LanguageError{Requested: []string{"zh-Hans", "es-ES"}, Available: []string{"en-US"}}
	msg := err.Error()
	for _, want := range []string{"设置", "时间和语言", "光学字符识别", "中文", "西班牙语", "en-US"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message %q missing %q", msg, want)
		}
	}
	if msg := (&LanguageError{}).Error(); !strings.Contains(msg, "一个文字识别语言都没有装") {
		t.Fatalf("empty message = %q", msg)
	}
}

func TestLanguageErrorI18nEnglish(t *testing.T) {
	prev := i18n.Requested()
	i18n.SetLocale(i18n.EnUS)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	if got := LangDisplayName("zh-Hans-CN"); got != "Chinese (Simplified) (zh-Hans-CN)" {
		t.Fatalf("en zh-Hans-CN = %q", got)
	}
	if got := LangDisplayName("es-ES"); got != "Spanish (es-ES)" {
		t.Fatalf("en es-ES = %q", got)
	}
	err := &LanguageError{Requested: []string{"zh-Hans", "es-ES"}, Available: []string{"en-US"}}
	msg := err.Error()
	for _, want := range []string{"Required OCR language pack", "Chinese (Simplified) (zh-Hans)", "Spanish (es-ES)", "Optical Character Recognition", "English (en-US)"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("en message %q missing %q", msg, want)
		}
	}
	if empty := (&LanguageError{}).Error(); !strings.Contains(empty, "No OCR language packs") {
		t.Fatalf("en empty message = %q", empty)
	}
}

func TestParseLanguages(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"auto", nil},
		{"AUTO", nil},
		{"zh_Hans, en-US, zh-hans", []string{"zh-Hans", "en-US"}},
		{"es-ES, , auto, ja-JP", []string{"es-ES", "ja-JP"}},
	}
	for _, tc := range cases {
		if got := ParseLanguages(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("ParseLanguages(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestGUID(t *testing.T) {
	g := guidOf("5bffa85a-3384-3540-9940-699120d428a8")
	want := guid{Data1: 0x5bffa85a, Data2: 0x3384, Data3: 0x3540, Data4: [8]byte{0x99, 0x40, 0x69, 0x91, 0x20, 0xd4, 0x28, 0xa8}}
	if g != want {
		t.Fatalf("guid = %+v, want %+v", g, want)
	}
	if guidOf("nope") != (guid{}) {
		t.Fatal("bad guid should be zero")
	}
	for name, g := range map[string]guid{
		"ocrEngineStatics":       iidOcrEngineStatics,
		"languageFactory":        iidLanguageFactory,
		"softwareBitmapFactory":  iidSoftwareBitmapFactory,
		"memoryBufferByteAccess": iidMemoryBufferByteAccess,
		"closable":               iidClosable,
	} {
		if g == (guid{}) {
			t.Fatalf("%s guid is empty", name)
		}
	}
}

func TestStickyQualityOK(t *testing.T) {
	clean := []Line{{Text: "Attention Is All You Need by Ashish Vaswani and Noam Shazeer et al."}}
	if !stickyQualityOK(clean, 50) {
		t.Fatal("clean English prose should pass sticky quality gate")
	}
	gibberish := []Line{{Text: "*l*kl*/TlJJ: **J*----//##!!@@**()[]{}:::;;++==~~^^%%$$"}}
	if stickyQualityOK(gibberish, 50) {
		t.Fatal("punctuation gibberish must fail sticky quality gate")
	}
	tooShort := []Line{{Text: "Page 1"}}
	if stickyQualityOK(tooShort, 0) {
		t.Fatal("short page should fall through to full language scoring")
	}
	belowMedian := []Line{{Text: "Only a few words compared to dense baseline pages here"}}
	if stickyQualityOK(belowMedian, 400) {
		t.Fatal("score far below document median must fall through to full language scoring")
	}
}

func TestCheckEncodedImageBoundsRejectsOversized(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatal(err)
	}
	w, h, err := CheckEncodedImageBounds(buf.Bytes(), 25_000)
	if err != nil || w != 200 || h != 100 {
		t.Fatalf("within limit: %dx%d err=%v", w, h, err)
	}
	if _, _, err := CheckEncodedImageBounds(buf.Bytes(), 10_000); err == nil {
		t.Fatal("expected error for image exceeding maxPixels")
	}
}
