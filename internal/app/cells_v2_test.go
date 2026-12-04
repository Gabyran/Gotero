package app

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
	"gotero/internal/jrank"
	"gotero/internal/store"
)

func absDiffU8(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func colorClose(got color.RGBA, want ui.Color, tol int) bool {
	return absDiffU8(got.R, want.R) <= tol &&
		absDiffU8(got.G, want.G) <= tol &&
		absDiffU8(got.B, want.B) <= tol
}

func blendOverRGBA(bg, fg ui.Color) ui.Color {
	a := float64(fg.A) / 255.0
	return ui.Color{
		R: uint8(math.Round(float64(bg.R)*(1-a) + float64(fg.R)*a)),
		G: uint8(math.Round(float64(bg.G)*(1-a) + float64(fg.G)*a)),
		B: uint8(math.Round(float64(bg.B)*(1-a) + float64(fg.B)*a)),
		A: 255,
	}
}

func sampleImg(img *image.RGBA, x, y float32) color.RGBA {
	b := img.Bounds()
	px := int(math.Round(float64(x)))
	py := int(math.Round(float64(y)))
	if px < b.Min.X {
		px = b.Min.X
	}
	if px >= b.Max.X {
		px = b.Max.X - 1
	}
	if py < b.Min.Y {
		py = b.Min.Y
	}
	if py >= b.Max.Y {
		py = b.Max.Y - 1
	}
	return img.RGBAAt(px, py)
}

func hasPixelMatching(img *image.RGBA, r ui.Rect, pred func(color.RGBA) bool) bool {
	b := img.Bounds()
	x0 := max(b.Min.X, int(math.Floor(float64(r.X))))
	y0 := max(b.Min.Y, int(math.Floor(float64(r.Y))))
	x1 := min(b.Max.X-1, int(math.Ceil(float64(r.X+r.W))))
	y1 := min(b.Max.Y-1, int(math.Ceil(float64(r.Y+r.H))))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if pred(img.RGBAAt(x, y)) {
				return true
			}
		}
	}
	return false
}

func newCellsV2Fixture(t *testing.T) (*libFixture, *ui.Theme) {
	t.Helper()
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false

	now := time.Now()
	a.jrank = jrank.NewService(&rankStubCache{rows: []store.JournalRankRow{
		rankRow("TopJournal", `{"o":{"sciUp":"1区","sciUpTop":"Top","sci":"Q1"}}`),
		rankRow("WarnJournal", `{"o":{"sciwarn":"预警","sci":"Q3"}}`),
	}}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetKey("stub")
	a.jrankSel = jrank.ParseSelection("")

	a.cited = citations.NewService(&citedCache{rows: []store.CitedCountRow{
		citedCacheRow("doi:10.1000/top", 12345, now),
	}}, &citedStub{}, nil)
	t.Cleanup(a.cited.Close)

	for i, c := range []struct{ name, color string }{
		{"/精读", "#8b6fd6"},
		{"/已读", "#2f7a4b"},
	} {
		if err := a.st.SetTagColor(c.name, c.color, i); err != nil {
			t.Fatal(err)
		}
	}

	first := f.item["ITEMAAAA"]
	second := f.item["ITEMBBBB"]
	third := f.item["ITEMCCCC"]

	if err := a.st.EditItem(first, func(d map[string]any) error {
		d["itemType"] = "journalArticle"
		d["publicationTitle"] = "TopJournal"
		d["DOI"] = "10.1000/top"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.EditItem(second, func(d map[string]any) error {
		d["itemType"] = "journalArticle"
		d["publicationTitle"] = "WarnJournal"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Remove title/date from third item so it stays unqueried/empty for cited ("—").
	if err := a.st.SetField(third, "date", ""); err != nil {
		t.Fatal(err)
	}

	essSetTags(t, a, first, "/精读")
	a.setItemRating([]int64{first}, 3)

	att100 := progressAttachment(t, a, second, "ATT10000", "application/pdf")
	a.progressRecord("ATTAAAAA", store.ReadKindPDF, 73, 100)
	a.progressRecord("ATT10000", store.ReadKindPDF, 100, 100)
	heatSeedPages(t, a, f.item["ATTAAAAA"], 10, 20, func(page int) int { return 30 * page })
	_ = att100

	a.colOn = map[string]bool{
		"title":       true,
		"creators":    true,
		progressKind:  true,
		essStatusKind: true,
		essRatingKind: true,
		"journalRank": true,
		"citedCount":  true,
		"att":         true,
	}
	a.saveColumns()
	a.tblCols = a.visibleColumns()
	a.reload()

	var th ui.Theme
	f.tt = ui.NewTester(func(c *ui.Context) {
		a.view(c)
		th = *a.styledTheme(c.Theme())
	}, 1280, 720)
	f.tt.Frame()
	return f, &th
}

func TestCellsV2SelectionColorsAndNoAccentText(t *testing.T) {
	f, th := newCellsV2Fixture(t)
	a := f.a

	if err := f.tt.Click("Arco de la niebla"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()

	wantFocused := th.Accent.Alpha(0.12)
	if a.rows.List.SelectionColor != wantFocused {
		t.Fatalf("focused SelectionColor = %+v, want %+v", a.rows.List.SelectionColor, wantFocused)
	}
	if a.rows.List.SelectionTextColor != ui.Transparent {
		t.Fatalf("SelectionTextColor = %+v, want Transparent", a.rows.List.SelectionTextColor)
	}

	// Verify the rendered row background matches Accent@12% over Background,
	// and title text uses ink (Text), NOT AccentText (white).
	titleRect, ok := f.tt.Find("Arco de la niebla")
	if !ok {
		t.Fatalf("missing selected title in %v", f.tt.Texts())
	}
	creatorRect, ok := f.tt.Find("Casal")
	if !ok {
		t.Fatalf("missing selected creator in %v", f.tt.Texts())
	}
	img := f.tt.Image()
	rowBgSample := sampleImg(img, creatorRect.X+creatorRect.W+16, creatorRect.Y+creatorRect.H/2)
	wantFocusedPixel := blendOverRGBA(th.Background, wantFocused)
	if !colorClose(rowBgSample, wantFocusedPixel, 8) {
		t.Fatalf("selected row bg pixel = %+v, want ~%+v", rowBgSample, wantFocusedPixel)
	}
	// Title text must NOT be rendered in AccentText.
	hasWhiteText := hasPixelMatching(img, titleRect, func(p color.RGBA) bool {
		return colorClose(p, th.AccentText, 12)
	})
	if hasWhiteText {
		t.Fatalf("selected title still painted in AccentText (%+v)", th.AccentText)
	}
	hasInkText := hasPixelMatching(img, titleRect, func(p color.RGBA) bool {
		return colorClose(p, th.Text, 35)
	})
	if !hasInkText {
		t.Fatalf("selected title missing Text ink pixels (%+v)", th.Text)
	}

	// Blur the table by focusing the quick search input.
	if err := f.tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()

	wantBlurred := th.Text.Alpha(0.06)
	if a.rows.List.SelectionColor != wantBlurred {
		t.Fatalf("unfocused SelectionColor = %+v, want %+v", a.rows.List.SelectionColor, wantBlurred)
	}
	imgBlurred := f.tt.Image()
	rowBgBlurred := sampleImg(imgBlurred, creatorRect.X+creatorRect.W+16, creatorRect.Y+creatorRect.H/2)
	wantBlurredPixel := blendOverRGBA(th.Background, wantBlurred)
	if !colorClose(rowBgBlurred, wantBlurredPixel, 8) {
		t.Fatalf("unfocused row bg pixel = %+v, want ~%+v", rowBgBlurred, wantBlurredPixel)
	}
}

func TestCellsV2ProgressDoneAndCitedAndWarnedRank(t *testing.T) {
	f, th := newCellsV2Fixture(t)

	// 1. Progress 100% keeps Success green bar even when row is selected (no AccentText inversion).
	if err := f.tt.Click("Bajo la niebla"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if !f.tt.HasText("100%") {
		t.Fatalf("100%% progress should render 100%%, texts=%v", f.tt.Texts())
	}
	doneRect, ok := f.tt.Find("100%")
	if !ok {
		t.Fatal("missing 100% rect")
	}
	img := f.tt.Image()
	hasSuccess := hasPixelMatching(img, ui.Rect{
		X: doneRect.X - 64,
		Y: doneRect.Y - 2,
		W: 64,
		H: doneRect.H + 4,
	}, func(p color.RGBA) bool {
		return colorClose(p, th.Success, 35)
	})
	if !hasSuccess {
		t.Fatalf("100%% progress bar on selected row missing Success color (%+v)", th.Success)
	}

	// 2. Cited count 12345 displays "12,345", header displays "被引", empty cited displays "—".
	if !f.tt.HasText("被引") {
		t.Fatalf("header missing 被引, texts=%v", f.tt.Texts())
	}
	if !f.tt.HasText("12,345") {
		t.Fatalf("cited cell missing 12,345, texts=%v", f.tt.Texts())
	}
	if f.tt.HasText("12345 次") || f.tt.HasText("12,345 次") {
		t.Fatalf("cited cell should not contain 次, texts=%v", f.tt.Texts())
	}
	if !f.tt.HasText("—") {
		t.Fatalf("empty cited cell missing —, texts=%v", f.tt.Texts())
	}

	// 3. Warned journal takes Danger border branch (not solid Danger fill).
	warnRect, ok := f.tt.Find("预警")
	if !ok {
		t.Fatalf("warned journal missing 预警 pill, texts=%v", f.tt.Texts())
	}
	// Border around pill should contain Danger-colored pixels, while the gap between
	// pill edge and background stays light (no solid Danger fill).
	pillArea := ui.Rect{
		X: warnRect.X - 20,
		Y: warnRect.Y - 4,
		W: warnRect.W + 28,
		H: warnRect.H + 8,
	}
	hasDangerBorder := hasPixelMatching(img, pillArea, func(p color.RGBA) bool {
		return colorClose(p, th.Danger, 50)
	})
	if !hasDangerBorder {
		t.Fatalf("warned pill missing Danger border/text pixels (%+v)", th.Danger)
	}
	// Check background inside pill padding just left of triangle is close to row Background (not filled with Danger).
	insidePillPad := sampleImg(img, warnRect.X-16, warnRect.Y+warnRect.H/2)
	if colorClose(insidePillPad, th.Danger, 40) {
		t.Fatalf("warned pill should be outlined, not solid Danger filled; got %+v", insidePillPad)
	}
}

func TestCellsV2StatusAndRatingHover(t *testing.T) {
	f, th := newCellsV2Fixture(t)

	// Without hovering the empty status cell on row 3 ("Cantos de la orilla"),
	// "+ 状态" must NOT appear (count of "状态" text nodes is 2 from header label+text).
	countStatusTexts := func() int {
		n := 0
		for _, s := range f.tt.Texts() {
			if s == "状态" {
				n++
			}
		}
		return n
	}
	baseStatusCount := countStatusTexts()

	headerStatus, ok := f.tt.Find("状态")
	if !ok {
		t.Fatalf("missing 状态 header")
	}
	title3, ok := f.tt.Find("Cantos de la orilla")
	if !ok {
		t.Fatalf("missing third row")
	}
	// Move pointer over the empty status cell on row 3.
	f.tt.Move(headerStatus.X+headerStatus.W/2, title3.Y+title3.H/2)
	f.tt.Frame()
	if got := countStatusTexts(); got != baseStatusCount+1 {
		t.Fatalf("hovering empty status cell should show + 状态 (count %d -> %d), texts=%v", baseStatusCount, got, f.tt.Texts())
	}

	// Hover rating cell on row 1 ("Arco de la niebla", rating=3) -> empty stars appear & hovered star previews in Warning.
	if f.tt.HasText("☆") {
		t.Fatalf("unhovered rating cell should not draw empty stars ☆")
	}
	star1, ok := f.tt.Find("★")
	if !ok {
		t.Fatalf("missing initial filled star ★")
	}
	// Hover over the 4th star position in row 1's rating cell.
	f.tt.Move(star1.X+41, star1.Y+star1.H/2)
	f.tt.Frame()
	if !f.tt.HasText("☆") {
		t.Fatalf("hovered rating cell should show empty star ☆, star1=%+v texts=%v", star1, f.tt.Texts())
	}
	img := f.tt.Image()
	ratingArea := ui.Rect{X: star1.X - 2, Y: star1.Y - 2, W: 76, H: star1.H + 4}
	hasWarningStar := hasPixelMatching(img, ratingArea, func(p color.RGBA) bool {
		return colorClose(p, th.Warning, 40)
	})
	if !hasWarningStar {
		t.Fatalf("hovered rating cell should preview star in Warning color (%+v)", th.Warning)
	}
}
