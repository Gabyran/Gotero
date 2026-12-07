//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

var trShotLines = []string{
	"Capítulo primero",
	"La traducción es un arte difícil: hay que escuchar el",
	"ritmo de la frase original y volver a decirlo sin",
	"perder el aliento. No basta con conocer dos lenguas;",
	"hace falta oído, memoria y una cierta terquedad.",
	"",
	"El Quijote, de Cervantes, es una novela que sigue",
	"hablando de nosotros. Sus personajes dudan, se",
	"equivocan y vuelven a empezar, como el traductor",
	"frente a una página en blanco.",
	"",
	"Hay traducciones que envejecen y otras que",
	"envejecen a sus lectores. La buena traducción no",
	"pide permiso: entra en la lengua de llegada y la",
	"obliga a moverse un poco.",
	"",
	"Por eso conviene leer en voz alta lo que uno",
	"escribe. El oído detecta lo que el ojo disimula.",
}

func trShotPDFReader(t *testing.T) *nativeReader {
	t.Helper()
	data := buildSpanishPDF(t, trShotLines)
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATTTRPDF1",
		Title:       "El arte de la traducción.pdf",
		Store:       st,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
		Author:      "Gabi",
	})
	t.Cleanup(r.close)
	r.opts.Translate = func(ctx context.Context, text string, next bool) (trResult, error) {
		time.Sleep(15 * time.Millisecond)
		return trResult{Text: "翻译是一门艰难的艺术：要听清原文的节奏，再把它说出来而不失气势。", Detected: "es", Service: "微软翻译"}, nil
	}
	return r
}

func trShotSelectPDF(t *testing.T, tt *ui.Tester, r *nativeReader) {
	t.Helper()
	page, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(page.Chars) == 0 {
		t.Fatalf("no text: %v", err)
	}
	line := page.Chars[0].Line
	for i := 1; i < len(page.Chars); i++ {
		if page.Chars[i].Line > line {
			break
		}
	}
	var rect pdfapi.Rect
	var secondLine = -1
	for _, ch := range page.Chars {
		if ch.Line == line {
			rect = rect.Union(ch.Rect)
		} else if secondLine < 0 {
			secondLine = ch.Line
		}
	}
	for _, ch := range page.Chars {
		if ch.Line == secondLine {
			rect = rect.Union(ch.Rect)
		}
	}
	pane := r.panes[0]
	box := pane.layout.Pages[0]
	dr := pane.layout.DisplayRect(box, rect)
	y0 := pane.canvasY + box.Y - pane.scroll + dr.Y0 + 4
	y1 := pane.canvasY + box.Y - pane.scroll + dr.Y1 - 4
	x0 := pane.canvasX + box.X - pane.scrollX + dr.X0 + 2
	x1 := x0 + dr.W() - 6
	tt.Press(x0, y0)
	settle(tt, 1)
	for _, f := range []float32{0.4, 0.7, 1} {
		tt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
	}
	settle(tt, 2)
	tt.Release(x1, y1)
	settle(tt, 3)
}

func trShotCard(t *testing.T, tt *ui.Tester, r *nativeReader) {
	t.Helper()
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if st, ok := r.tr.snap(); ok && !st.Loading && st.Dst != "" {
			tt.Frame()
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the card never finished loading")
}

func trWriteShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	writeShot(t, tt, filepath.Join(dir, name))
}

func TestTranslateScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_TR_SHOTS") == "" {
		t.Skip("set GOTERO_TR_SHOTS=1 to write screenshots")
	}

	r := trShotPDFReader(t)
	tt := ui.NewTester(r.view, 1180, 820)
	settle(tt, 10)
	trShotSelectPDF(t, tt, r)
	trShotCard(t, tt, r)
	card := "翻译是一门艰难的艺术：要听清原文的节奏，再把它说出来而不失气势。"
	if !tt.HasText(card) {
		t.Fatalf("pdf card missing: %v", tt.Texts())
	}
	if rect, ok := tt.Find(card); !ok || rect.H < 10 {
		t.Fatalf("pdf card text at %+v", rect)
	} else {
		t.Logf("pdf card text at %+v window %dx%d", rect, 1180, 820)
	}
	trWriteShot(t, tt, "tr-popup-pdf.png")

	tt.SetDark(true)
	tt.Frame()
	trWriteShot(t, tt, "tr-popup-pdf-dark.png")
	tt.SetDark(false)
	tt.Frame()

	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "La traducción", body: "<p>La traducción es un arte difícil: hay que escuchar el ritmo de la frase original y volver a decirlo sin perder el aliento.</p><p>El Quijote, de Cervantes, es una novela que sigue hablando de nosotros.</p>"},
	})
	fr := flowReaderOpts(t, data, "application/epub+zip", nil, func(o *flowOptions) {
		o.Translate = func(ctx context.Context, text string, next bool) (trResult, error) {
			time.Sleep(15 * time.Millisecond)
			return trResult{Text: "翻译是一门艰难的艺术：要听清原文的节奏，再把它说出来而不失气势。", Detected: "es", Service: "微软翻译"}, nil
		}
	})
	ft := ui.NewTester(fr.view, 1000, 760)
	flowSettle(ft, 10)
	selectAllOfRow(ft, fr, 2)
	flowSettle(ft, 3)
	if err := ft.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		ft.Frame()
		if st, ok := fr.tr.snap(); ok && !st.Loading && st.Dst != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !ft.HasText("翻译是一门艰难的艺术：要听清原文的节奏，再把它说出来而不失气势。") {
		t.Fatalf("epub card missing: %v", ft.Texts())
	}
	if rect, ok := ft.Find("翻译是一门艰难的艺术：要听清原文的节奏，再把它说出来而不失气势。"); ok {
		t.Logf("epub card text at %+v", rect)
	}
	trWriteShot(t, ft, "tr-popup-epub.png")

	a := testApp(t)
	id := a.all[0].ID
	if err := a.st.SetField(id, "title", "El arte de la traducción"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetField(id, "abstractNote", "Un ensayo sobre el oficio de traducir: la escucha, el ritmo y la fidelidad al sentido."); err != nil {
		t.Fatal(err)
	}
	if err := a.saveItemExtra(id, extraTitleTr, "翻译的艺术"); err != nil {
		t.Fatal(err)
	}
	if err := a.saveItemExtra(id, extraAbsTr, "一篇关于翻译这门手艺的随笔：倾听、节奏，以及对意义的忠实。"); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(id)
	at := ui.NewTester(a.view, 1240, 900)
	at.Frame()
	if err := at.Click("El arte de la traducción"); err != nil {
		t.Fatal(err)
	}
	at.Frame()
	if !at.HasText("翻译的艺术") || !at.HasText("一篇关于翻译这门手艺的随笔") {
		t.Fatalf("item pane translations missing: %v", at.Texts())
	}
	titleRect, ok1 := at.Find("El arte de la traducción")
	titleTr, ok2 := at.Find("翻译的艺术")
	absRect, ok3 := at.Find("摘要")
	absTr, ok4 := at.Find("一篇关于翻译这门手艺的随笔：倾听、节奏，以及对意义的忠实。")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatalf("rects %v %v %v %v", ok1, ok2, ok3, ok4)
	}
	if titleTr.Y <= titleRect.Y || titleTr.Y-titleRect.Y > 200 {
		t.Fatalf("title translation at %+v, title at %+v", titleTr, titleRect)
	}
	if absTr.Y <= absRect.Y || absTr.Y-absRect.Y > 300 {
		t.Fatalf("abstract translation at %+v, abstract at %+v", absTr, absRect)
	}
	trWriteShot(t, at, "tr-item-pane.png")

	at.SetDark(true)
	at.Frame()
	trWriteShot(t, at, "tr-dark.png")
	at.SetDark(false)

	a.set.pane = paneTranslate
	st := ui.NewTester(a.settingsView, 760, 560)
	st.Frame()
	trWriteShot(t, st, "tr-settings.png")

	if r, ok := st.Find("选中文字后自动翻译"); !ok || r.W < 20 {
		t.Fatalf("auto-translate switch row not visible in the screenshot: %+v", r)
	}
	for _, name := range []string{"tr-popup-pdf.png", "tr-popup-epub.png", "tr-item-pane.png", "tr-settings.png", "tr-dark.png"} {
		p := filepath.Join("..", "..", "screenshots", name)
		if fi, err := os.Stat(p); err != nil || fi.Size() < 1000 {
			t.Fatalf("screenshot %s missing or tiny: %v %v", name, fi, err)
		}
	}
	if !strings.Contains(strings.Join(tt.Texts(), " "), "翻译") {
		t.Fatal("pdf card text missing")
	}
}

func TestTranslateSettingsBoardScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_TR_SHOTS") == "" {
		t.Skip("set GOTERO_TR_SHOTS=1 to write screenshots")
	}
	a := testApp(t)
	a.set.pane = paneTranslate
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.SetScale(2)
	tt.Frame()
	trWriteShot(t, tt, "wp8-translate-light.png")

	tt.SetDark(true)
	tt.Frame()
	trWriteShot(t, tt, "wp8-translate-dark.png")

	tt.SetDark(false)
	if err := a.st.SetPref(prefTrSvc, "deepl"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(trPrefKey("deepl", "key"), "demo-key-123456:fx"); err != nil {
		t.Fatal(err)
	}
	a.langtr.loaded = false
	a.langtr.msgFor = "deepl"
	a.langtr.msg = "连上了，译文：你好，最近怎么样？"
	a.langtr.msgKind = trMsgOK
	tt.Frame()
	trWriteShot(t, tt, "wp8-translate-deepl-light.png")

	tt.SetDark(true)
	tt.Frame()
	trWriteShot(t, tt, "wp8-translate-deepl-dark.png")
}

func TestTranslateMagpieAndPositionScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_TR_SHOTS") == "" {
		t.Skip("set GOTERO_TR_SHOTS=1 to write screenshots")
	}

	// 1. Flow reader dark mode (same layout as user's screenshot: multi-line Spanish paragraph + next paragraph).
	data := buildFlowEPUB(t, []flowTestChapter{
		{
			title: "Canto XXII",
			body: "<p>cuerpos desinflados.</p>" +
				"<p>Ya el cabrero Melantio, mesturero follón que acarreara lanzas y yelmos para los pretendientes, pateaba solgado de una viga con el cuerpo torcido, gritando sin esperanza, pues muy pronto sus miembros iban a ser despedazados por el héroe, que dio luego a los perros sus narices y orejas, los enrojecidos testículos y el falo tembloroso.</p>" +
				"<p>Leodes, el arúspice, se abrazó a las rodillas de Odiseo suplicando perdón, pues sus suertes falseadas bien cabían en la ruina, pero el héroe le cortó la cabeza de un solo tajo y mientras aún hablaba rodó por el polvo.</p>",
		},
	})
	fr := flowReaderOpts(t, data, "application/epub+zip", nil, func(o *flowOptions) {
		o.Translate = func(ctx context.Context, text string, next bool) (trResult, error) {
			return trResult{
				Text:     "牧羊人墨兰提俄斯这个曾替求婚者搬运长矛与头盔的奸猾恶棍，此时正被吊在屋梁上，扭着身子徒劳挣扎，毫无希望地惨叫着。",
				Detected: "es",
				Service:  "magpie",
			}, nil
		}
	})
	fr.sideOpen = false
	ft := ui.NewTester(fr.view, 960, 620)
	ft.SetScale(2)
	ft.SetDark(true)
	flowSettle(ft, 10)
	selectAllOfRow(ft, fr, 3)
	flowSettle(ft, 4)
	if err := ft.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	trWaitText(t, ft, "牧羊人墨兰提俄斯")
	flowSettle(ft, 4)
	trWriteShot(t, ft, "shot-flow-dark-card.png")

	// 2. Native PDF reader popup + translation card.
	pr := trShotPDFReader(t)
	pt := ui.NewTester(pr.view, 1100, 720)
	pt.SetScale(2)
	settle(pt, 10)
	trShotSelectPDF(t, pt, pr)
	trShotCard(t, pt, pr)
	settle(pt, 3)
	trWriteShot(t, pt, "shot-pdf-card.png")

	// 3. Settings -> 翻译 -> AI 模型 (configured with magpie & CC Switch).
	a := testApp(t)
	a.set.pane = paneTranslate
	_ = a.st.SetPref(prefTrSvc, "ai")
	_ = a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{
		{ID: "magpie", Name: "magpie", BaseURL: "http://127.0.0.1:3425/v1", Key: "magpie", Protocol: aichat.ProtocolChat, Models: []string{"auto/deepseek-v4.1-flash", "claude/claude-sonnet-4.6"}},
		{ID: "ccswitch-claude-a", Name: "鱼鱼连线 · Claude", BaseURL: "https://app.yylx.io", Key: "k", Protocol: aichat.ProtocolAnthropic, Models: []string{"claude-sonnet-4.6"}},
	}))
	_ = a.st.SetPref(prefTrAIModel, "magpie/auto/deepseek-v4.1-flash")
	st := ui.NewTester(a.settingsView, 780, 600)
	st.SetScale(2)
	st.Frame()
	trWriteShot(t, st, "shot-settings-translate-ai.png")

	// 4. Settings -> 翻译 -> AI 模型 (no models yet).
	a2 := testApp(t)
	a2.set.pane = paneTranslate
	_ = a2.st.SetPref(prefTrSvc, "ai")
	st2 := ui.NewTester(a2.settingsView, 780, 600)
	st2.SetScale(2)
	st2.Frame()
	trWriteShot(t, st2, "shot-settings-translate-ai-empty.png")

	// 5. Settings -> 翻译 -> OpenAI 兼容接口.
	a3 := testApp(t)
	a3.set.pane = paneTranslate
	_ = a3.st.SetPref(prefTrSvc, "openai")
	st3 := ui.NewTester(a3.settingsView, 780, 600)
	st3.SetScale(2)
	st3.Frame()
	trWriteShot(t, st3, "shot-settings-translate-openai.png")

	// 6. Settings -> 双语对照 (for consistency comparison).
	a.set.pane = paneBilingual
	stBi := ui.NewTester(a.settingsView, 780, 600)
	stBi.SetScale(2)
	stBi.Frame()
	trWriteShot(t, stBi, "shot-settings-bilingual.png")
}
