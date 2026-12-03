package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/citations"
	"gotero/internal/connector"
	"gotero/internal/importer"
	"gotero/internal/jrank"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/internal/termbase"
	"gotero/internal/vocab"
	"gotero/internal/webcapture"
)

func uxShotScale() float32 {
	if raw := strings.TrimSpace(os.Getenv("GOTERO_UX_SHOTS_SCALE")); raw != "" {
		if v, err := strconv.ParseFloat(raw, 32); err == nil && v >= 1 && v <= 4 {
			return float32(v)
		}
	}
	return 2
}

func uxNewTester(view func(c *ui.Context), width, height int) *ui.Tester {
	tt := ui.NewTester(view, width, height)
	tt.SetScale(uxShotScale())
	return tt
}

func uxShotsOutDir(t *testing.T) string {
	t.Helper()
	dir := strings.TrimSpace(os.Getenv("GOTERO_UX_SHOTS_DIR"))
	if dir == "" {
		dir = filepath.Join("..", "..", "screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func uxColorCount(img *image.RGBA) int {
	seen := make(map[uint32]struct{}, 64)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 6 {
		for x := b.Min.X; x < b.Max.X; x += 6 {
			p := img.RGBAAt(x, y)
			seen[uint32(p.R)<<16|uint32(p.G)<<8|uint32(p.B)] = struct{}{}
			if len(seen) >= 24 {
				return len(seen)
			}
		}
	}
	return len(seen)
}

func uxWriteShot(t *testing.T, tt *ui.Tester, dir, name string) {
	t.Helper()
	tt.Frame()
	img := tt.Image()
	if img == nil {
		t.Fatalf("no frame rendered for %s", name)
	}
	if n := uxColorCount(img); n < 12 {
		t.Fatalf("%s looks blank (only %d sampled colors)", name, n)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if buf.Len() < 2000 {
		t.Fatalf("%s PNG suspiciously tiny (%d bytes)", name, buf.Len())
	}
	outPath := filepath.Join(dir, name)
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func uxWaitReaderPage(t *testing.T, r *nativeReader, tt *ui.Tester, page int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if r.layout != nil && r.bmps[r.pageRequest(page).Key()] != nil {
			settle(tt, 3)
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("reader page %d did not finish rendering", page)
}

func uxFixtureApp(t *testing.T) (*App, map[string]int64, int64) {
	t.Helper()
	a, _ := freshApp(t)
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := a.st.PutObject(ctx, lib, typ, &sync.Object{
			Key:     key,
			Version: 5,
			Synced:  true,
			Data:    data,
		}); err != nil {
			t.Fatal(err)
		}
	}

	put(sync.TypeCollection, "UXCOLNLP", map[string]any{"name": "自然语言处理", "parentCollection": false})
	put(sync.TypeCollection, "UXCOLMED", map[string]any{"name": "医学影像分析", "parentCollection": false})
	put(sync.TypeCollection, "UXCOLSOC", map[string]any{"name": "计算社会科学", "parentCollection": false})
	put(sync.TypeCollection, "UXCOLREV", map[string]any{"name": "精读与综述", "parentCollection": false})

	items := []struct {
		key, itemType, title, pub, date, doi, abs, extra string
		creators                                         []any
		collections                                      []any
		tags                                             []any
	}{
		{
			key:         "UXITEM01",
			itemType:    "journalArticle",
			title:       "Attention Is All You Need",
			pub:         "Nature Machine Intelligence",
			date:        "2023",
			doi:         "10.1038/s42256-023-00101-x",
			abs:         "The dominant sequence transduction models rely on recurrent or convolutional architectures. We propose the Transformer, built solely on self-attention mechanisms for long-range context modeling.",
			extra:       "citation-key: vaswani2023attention\nrate: 5\nremark: 必读基线模型，公式 (1)-(3) 重点核对",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "Vaswani", "firstName": "Ashish"}, map[string]any{"creatorType": "author", "lastName": "Shazeer", "firstName": "Noam"}},
			collections: []any{"UXCOLNLP", "UXCOLREV"},
			tags:        []any{map[string]any{"tag": "/精读"}, map[string]any{"tag": "#模型/Transformer"}, map[string]any{"tag": "方法/基线"}},
		},
		{
			key:         "UXITEM02",
			itemType:    "journalArticle",
			title:       "医学影像多尺度残差网络综述",
			pub:         "计算机学报",
			date:        "2024",
			doi:         "10.11897/SP.J.1016.2024.00128",
			abs:         "系统梳理面向 CT 与 MRI 医学影像的多尺度残差编码器结构、小样本分割泛化策略与临床辅助诊断落地实践。",
			extra:       "citation-key: zhang2024yixue\nrate: 5\nremark: 综述结构清晰，第 3.2 节实验对比可直接引用",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "张", "firstName": "明"}, map[string]any{"creatorType": "author", "lastName": "李", "firstName": "华"}},
			collections: []any{"UXCOLMED", "UXCOLREV"},
			tags:        []any{map[string]any{"tag": "/已读"}, map[string]any{"tag": "#领域/医学影像"}, map[string]any{"tag": "综述"}},
		},
		{
			key:         "UXITEM03",
			itemType:    "journalArticle",
			title:       "Retrieval-Augmented Generation for Knowledge-Intensive NLP",
			pub:         "IEEE Transactions on Pattern Analysis and Machine Intelligence",
			date:        "2022",
			doi:         "10.1109/TPAMI.2022.3496517",
			abs:         "We explore a general-purpose fine-tuning recipe for retrieval-augmented generation combining parametric memory and non-parametric dense retrieval.",
			extra:       "citation-key: lewis2022rag\nrate: 4\nremark: 外挂知识库检索架构参考",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "Lewis", "firstName": "Patrick"}},
			collections: []any{"UXCOLNLP"},
			tags:        []any{map[string]any{"tag": "/在读"}, map[string]any{"tag": "#模型/RAG"}, map[string]any{"tag": "方法/检索"}},
		},
		{
			key:         "UXITEM04",
			itemType:    "journalArticle",
			title:       "中文学术文献双语翻译与术语对齐方法研究",
			pub:         "中文信息学报",
			date:        "2025",
			doi:         "10.3969/j.issn.1003-0077.2025.02.001",
			abs:         "面向双语科研阅读场景，提出基于领域术语库约束与段落上下文缓存的实时划词翻译策略，显著提升专有名词一致性。",
			extra:       "citation-key: chen2025term\nrate: 4\nremark: 术语一致性约束思路值得借鉴",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "陈", "firstName": "雪"}, map[string]any{"creatorType": "author", "lastName": "王", "firstName": "强"}},
			collections: []any{"UXCOLNLP", "UXCOLREV"},
			tags:        []any{map[string]any{"tag": "/在读"}, map[string]any{"tag": "#领域/机器翻译"}, map[string]any{"tag": "术语库"}},
		},
		{
			key:         "UXITEM05",
			itemType:    "journalArticle",
			title:       "数字人文视角下的近代文献计量与知识网络重构",
			pub:         "中国社会科学",
			date:        "2024",
			doi:         "10.1000/cass.2024.08.003",
			abs:         "基于大规模学术引文网络与共词共引图谱，分析跨学科知识扩散路径与核心学者群落演化机制。",
			extra:       "citation-key: liu2024hum\nrate: 3\nremark: 可用于社会科学章节文献回顾",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "刘", "firstName": "思远"}},
			collections: []any{"UXCOLSOC"},
			tags:        []any{map[string]any{"tag": "/未读"}, map[string]any{"tag": "#方法/计量分析"}},
		},
		{
			key:         "UXITEM06",
			itemType:    "journalArticle",
			title:       "Large Language Models as Zero-Shot Reasoners",
			pub:         "NeurIPS",
			date:        "2022",
			doi:         "10.5555/3600270.3601883",
			abs:         "We demonstrate that large language models are strong zero-shot reasoners by prompting step-by-step chains of thought without task-specific exemplars.",
			extra:       "citation-key: kojima2022cot\nrate: 4\nremark: Prompt 消融实验表格见第 6 页",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "Kojima", "firstName": "Takeshi"}},
			collections: []any{"UXCOLNLP"},
			tags:        []any{map[string]any{"tag": "/已读"}, map[string]any{"tag": "#模型/LLM"}},
		},
	}

	for _, it := range items {
		put(sync.TypeItem, it.key, map[string]any{
			"itemType":         it.itemType,
			"title":            it.title,
			"publicationTitle": it.pub,
			"date":             it.date,
			"DOI":              it.doi,
			"abstractNote":     it.abs,
			"extra":            it.extra,
			"creators":         it.creators,
			"collections":      it.collections,
			"tags":             it.tags,
			"dateAdded":        "2026-11-10 09:30:00",
			"dateModified":     "2026-12-01 16:45:00",
		})
	}

	ids := make(map[string]int64, len(items))
	for _, it := range items {
		ids[it.key] = savedItemID(t, a, it.key)
	}

	// Seed tag colors for status tags and hierarchical topic tags.
	if err := a.st.SetTagColors([]store.TagColor{
		{Name: "/未读", Color: "#999999"},
		{Name: "/在读", Color: "#FF8C19"},
		{Name: "/已读", Color: "#5FB236"},
		{Name: "/精读", Color: "#576DD9"},
		{Name: "#模型/Transformer", Color: "#A28AE5"},
		{Name: "#领域/医学影像", Color: "#2EA8E5"},
	}); err != nil {
		t.Fatal(err)
	}

	// Seed relations and notes for Knowledge Graph & Notes Hub.
	_ = a.st.AddRelated(ids["UXITEM01"], ids["UXITEM03"])
	_ = a.st.AddRelated(ids["UXITEM01"], ids["UXITEM06"])
	_ = a.st.AddRelated(ids["UXITEM03"], ids["UXITEM04"])
	_ = a.st.AddRelated(ids["UXITEM02"], ids["UXITEM05"])

	put(sync.TypeItem, "UXNOTE01", map[string]any{
		"itemType":   "note",
		"parentItem": "UXITEM01",
		"note":       `<div data-schema-version="9"><h1>核心公式与实验复现要点</h1><p>Scaled Dot-Product Attention 除以 sqrt(d_k) 防止梯度消失；对比 <a href="gotero://item/UXITEM03">RAG 检索增强</a> 架构，可扩展上下文窗口。</p></div>`,
	})
	put(sync.TypeItem, "UXNOTE02", map[string]any{
		"itemType":   "note",
		"parentItem": "UXITEM02",
		"note":       `<div data-schema-version="9"><h1>医疗图像分割消融观察</h1><p>多尺度跳跃连接在低对比度 CT 病灶边界上提升 Dice 指标 3.4%，建议作为第 4 章基线。</p></div>`,
	})

	// Seed PDF attachment + highlights + reading progress + reading heat.
	pdfBytes, err := os.ReadFile(filepath.Join("..", "reader", "testdata", "en.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	attKey := "UXATT001"
	attDir := filepath.Join(a.dir, "storage", attKey)
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "Attention_Is_All_You_Need.pdf"), pdfBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	put(sync.TypeItem, attKey, map[string]any{
		"itemType":    "attachment",
		"parentItem":  "UXITEM01",
		"linkMode":    "imported_file",
		"title":       "Attention Is All You Need.pdf",
		"contentType": "application/pdf",
		"filename":    "Attention_Is_All_You_Need.pdf",
	})
	attID := savedItemID(t, a, attKey)

	// Attach second PDF to UXITEM02 as well.
	zhPDF, err := os.ReadFile(filepath.Join("..", "reader", "testdata", "zh.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	attKey2 := "UXATT002"
	attDir2 := filepath.Join(a.dir, "storage", attKey2)
	if err := os.MkdirAll(attDir2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir2, "医学影像综述.pdf"), zhPDF, 0o644); err != nil {
		t.Fatal(err)
	}
	put(sync.TypeItem, attKey2, map[string]any{
		"itemType":    "attachment",
		"parentItem":  "UXITEM02",
		"linkMode":    "imported_file",
		"title":       "医学影像多尺度残差网络综述.pdf",
		"contentType": "application/pdf",
		"filename":    "医学影像综述.pdf",
	})
	attID2 := savedItemID(t, a, attKey2)

	// Highlights on UXATT001.
	addAnnotationItem(t, a, attKey, "Self-attention connects all positions with a constant number of sequentially executed operations.", "#ffd400", 1, "1")
	addAnnotationItem(t, a, attKey, "Multi-head attention allows the model to jointly attend to information from different representation subspaces.", "#2ea8e5", 1, "2")
	addAnnotationItem(t, a, attKey2, "多尺度残差结构有效缓解深层网络梯度退化问题。", "#5fb236", 1, "3")

	// Seed Reading Progress and Reading Heat.
	a.st.SaveReadProgress(attKey, store.ReadKindPDF, 11, 15)
	a.st.SaveReadProgress(attKey2, store.ReadKindPDF, 14, 14)
	for p := 1; p <= 15; p++ {
		secs := 45
		if p == 4 || p == 5 {
			secs = 320
		} else if p >= 12 {
			secs = 15
		}
		_ = a.st.AddReadTime(store.ReadTimeWrite{Item: attID, Kind: store.ReadTimeKindPDF, Unit: p, Total: 15, Day: "2026-12-01", Secs: secs})
	}
	for p := 1; p <= 14; p++ {
		_ = a.st.AddReadTime(store.ReadTimeWrite{Item: attID2, Kind: store.ReadTimeKindPDF, Unit: p, Total: 14, Day: "2026-11-29", Secs: 90})
	}

	// Seed Journal Rank cache (no network calls).
	a.jrank = jrank.NewService(&rankStubCache{rows: []store.JournalRankRow{
		rankRow("Nature Machine Intelligence", `{"o":{"sciUp":"计算机科学1区","sciUpTop":"Top","sci":"Q1","sciif":"18.8"}}`),
		rankRow("计算机学报", `{"o":{"pku":"1","cssci":"CSSCI","eii":"EI","ami":"权威"}}`),
		rankRow("IEEE Transactions on Pattern Analysis and Machine Intelligence", `{"o":{"sciUp":"计算机科学1区","sciUpTop":"Top","sci":"Q1","sciif":"20.8"}}`),
		rankRow("中文信息学报", `{"o":{"pku":"1","cssci":"CSSCI","ami":"核心"}}`),
		rankRow("中国社会科学", `{"o":{"pku":"1","cssci":"CSSCI","ami":"顶级"}}`),
		rankRow("NeurIPS", `{"o":{"ccf":"A","sci":"Q1"}}`),
	}}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetKey("demo-easyscholar-key-stored-locally")
	a.jrankSel = jrank.ParseSelection("")

	// Seed Cited Count cache (no network calls).
	now := time.Now()
	a.cited = citations.NewService(&citedCache{rows: []store.CitedCountRow{
		citedCacheRow("doi:10.1038/s42256-023-00101-x", 12845, now),
		citedCacheRow("doi:10.11897/sp.j.1016.2024.00128", 342, now),
		citedCacheRow("doi:10.1109/tpami.2022.3496517", 4890, now),
		citedCacheRow("doi:10.3969/j.issn.1003-0077.2025.02.001", 28, now),
		citedCacheRow("doi:10.1000/cass.2024.08.003", 164, now),
		citedCacheRow("doi:10.5555/3600270.3601883", 3120, now),
	}}, &citedStub{}, nil)
	t.Cleanup(a.cited.Close)

	// Enable Ethereal Style + Journal Rank + Cited + Progress columns.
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
	a.layout.collections = true
	a.layout.tags = true
	a.layout.item = true
	a.load()
	a.sideW = 195
	_ = a.st.SetPref(prefSplitPct, "72")
	splitPct = 72
	return a, ids, attID
}

func TestUXScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_UX_SHOTS") == "" {
		t.Skip("set GOTERO_UX_SHOTS=1 to write screenshots")
	}
	outDir := uxShotsOutDir(t)

	// Restore global test hooks after run.
	autobibState.mu.Lock()
	oldAutobibTargets := append([]autobib.Target(nil), autobibState.targets...)
	oldAutobibStates := autobibState.states
	oldAutobibLoaded := autobibState.loaded
	autobibState.mu.Unlock()
	t.Cleanup(func() {
		autobibState.mu.Lock()
		autobibState.targets = oldAutobibTargets
		autobibState.states = oldAutobibStates
		autobibState.loaded = oldAutobibLoaded
		autobibState.loading = false
		autobibState.mu.Unlock()
	})

	// ------------------------------------------------------------------
	// 1. 主文库浅色 / 深色 / Ethereal Style 状态选择器
	// ------------------------------------------------------------------
	a, ids, attID := uxFixtureApp(t)
	mainTT := uxNewTester(a.rootView, 1400, 800)
	settle(mainTT, 4)
	if err := mainTT.Click("Attention Is All You Need"); err != nil {
		t.Fatal(err)
	}
	settle(mainTT, 3)
	uxWriteShot(t, mainTT, outDir, "01-library-light.png")

	mainTT.SetDark(true)
	if err := mainTT.Click("医学影像多尺度残差网络综述"); err != nil {
		t.Fatal(err)
	}
	settle(mainTT, 3)
	uxWriteShot(t, mainTT, outDir, "02-library-dark.png")
	mainTT.SetDark(false)
	settle(mainTT, 2)

	a.ess.statusFor = ids["UXITEM03"]
	a.ess.statusOpen = true
	settle(mainTT, 2)
	uxWriteShot(t, mainTT, outDir, "03-library-status-picker.png")
	a.ess.statusOpen = false

	// ------------------------------------------------------------------
	// 2. 挑论文：期刊分区设置页 & 被引次数设置页
	// ------------------------------------------------------------------
	a.set.jrank.input = "es_demo_secret_key_8f92a"
	a.set.jrank.loaded = true
	a.set.jrank.msg = "能用，试着查了 Nature，没问题"
	a.set.jrank.kind = jrankMsgOK
	a.set.pane = paneRank
	setTT := uxNewTester(a.settingsView, 920, 680)
	settle(setTT, 2)
	uxWriteShot(t, setTT, outDir, "04-jrank-settings.png")

	a.set.pane = paneCited
	settle(setTT, 2)
	uxWriteShot(t, setTT, outDir, "05-cited-settings.png")

	// ------------------------------------------------------------------
	// 3. 读和译：原生 PDF 阅读器（浅色 / 棕褐 / 深色扫描件+OCR条 / OCR弹窗 / 划词翻译）
	// ------------------------------------------------------------------
	a.openTab(attID)
	if !waitActivePage(mainTT, a, 20*time.Second) {
		t.Fatalf("reader first page did not render, status=%q", a.status)
	}
	r := a.activeReader()
	if r == nil {
		t.Fatal("activeReader nil")
	}
	r.sideOpen = true
	uxWaitReaderPage(t, r, mainTT, 0)
	uxWriteShot(t, mainTT, outDir, "06-reader-pdf-light.png")

	r.chooseTheme("sepia", false)
	uxWaitReaderPage(t, r, mainTT, 0)
	uxWriteShot(t, mainTT, outDir, "07-reader-pdf-sepia.png")
	a.closeAllTabs()

	// Scanned PDF in dark theme + OCR prompt strip + OCR modal dialog.
	oldOCRAvail := ocrAvailableFn
	ocrAvailableFn = func() bool { return true }
	t.Cleanup(func() { ocrAvailableFn = oldOCRAvail })

	scanPath := ocrTempPDF(t, "scanned.pdf")
	scanBook := addBook(t, a, "经典力学导论（扫描影印版）", "朗道", "1976")
	scanAtt := addRelativeAttachment(t, a, scanBook, "application/pdf", scanPath)
	scanKey, err := a.st.ItemKey(scanAtt)
	if err != nil {
		t.Fatal(err)
	}
	scanReader := ocrTestReader(t, a, scanAtt, scanKey, scanPath)
	scanReader.chooseTheme("dark", true)
	scanTT := uxNewTester(scanReader.view, 1200, 760)
	scanTT.SetDark(true)
	uxWaitReaderPage(t, scanReader, scanTT, 0)
	uxWriteShot(t, scanTT, outDir, "08-reader-pdf-dark-scan.png")
	scanTT.SetDark(false)

	scanReader.chooseTheme("original", true)
	a.openOCRDialog([]int64{scanAtt})
	a.ocrDlg.all = false
	a.ocrDlg.rangeText = "1"
	ocrTT := uxNewTester(func(c *ui.Context) {
		scanReader.view(c)
		a.ocrDialog(c)
	}, 960, 640)
	uxWaitReaderPage(t, scanReader, ocrTT, 0)
	uxWriteShot(t, ocrTT, outDir, "09-reader-ocr-dialog.png")
	a.ocrDlg.open = false
	a.closeAllTabs()

	// Translate popup card in PDF reader.
	trReader := trShotPDFReader(t)
	trTT := uxNewTester(trReader.view, 1200, 760)
	settle(trTT, 10)
	trShotSelectPDF(t, trTT, trReader)
	trShotCard(t, trTT, trReader)
	uxWriteShot(t, trTT, outDir, "10-reader-translate-card.png")

	// Translate settings, Termbase settings, Vocab list, Annot colors.
	a.set.pane = paneTranslate
	setTT2 := uxNewTester(a.settingsView, 920, 720)
	settle(setTT2, 2)
	uxWriteShot(t, setTT2, outDir, "11-translate-settings.png")

	for _, term := range []termbase.Term{
		{Src: "self-attention", Dst: "自注意力机制", Pair: "en→zh", Note: "Transformer 核心模块"},
		{Src: "retrieval-augmented generation", Dst: "检索增强生成", Pair: "en→zh", Note: "缩写 RAG"},
		{Src: "ablation study", Dst: "消融实验", Pair: "en→zh", Note: "实验章节固定译法"},
		{Src: "fine-tuning", Dst: "微调", Pair: "en→zh"},
		{Src: "zero-shot reasoning", Dst: "零样本推理", Pair: "en→zh"},
	} {
		_, _ = a.st.AddTerm(term)
	}
	a.reloadTerms()
	a.set.pane = paneTerms
	settle(setTT2, 2)
	uxWriteShot(t, setTT2, outDir, "12-termbase-settings.png")

	vItem := a.vocabItemForAttachment("UXATT001", 1)
	now := time.Now()
	for _, ve := range []vocab.Entry{
		{Term: "transduction", Context: "The dominant sequence transduction models are based on complex recurrent networks.", Translation: "转导；序列转换", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:1", PosLabel: "第 1 页", Added: vocab.Stamp(now), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 2},
		{Term: "subspace", Context: "Attend to information from different representation subspaces at different positions.", Translation: "子空间", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:4", PosLabel: "第 4 页", Added: vocab.Stamp(now.Add(-time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryNew, Step: -1},
		{Term: "parallelizable", Context: "Recurrent models preclude parallelization within training examples.", Translation: "可并行化的", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:2", PosLabel: "第 2 页", Added: vocab.Stamp(now.Add(-2 * time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryKnown, Step: 4},
		{Term: "autoregressive", Context: "Previously generated symbols as additional input when generating the next.", Translation: "自回归的", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:3", PosLabel: "第 3 页", Added: vocab.Stamp(now.Add(-3 * time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 1},
	} {
		_, _ = a.st.AddVocab(ve)
	}
	a.vocabReload()
	vocabTT := uxNewTester(a.vocabView, 1040, 680)
	settle(vocabTT, 2)
	uxWriteShot(t, vocabTT, outDir, "13-vocab-list.png")

	// 12-color annotation settings (seeded to 10 meaningful academic colors).
	palette := append([]reader.AnnotColor(nil), reader.DefaultAnnotColors...)
	palette = append(palette,
		reader.AnnotColor{Value: "#00a6a6", Name: "数据与实验"},
		reader.AnnotColor{Value: "#7a5cff", Name: "核心公式"},
	)
	_ = a.saveAnnotColors(palette)
	a.set.colors.load(palette)
	a.set.colors.usageOn = false
	annotTT := uxNewTester(func(c *ui.Context) {
		ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
			a.set.pane = paneReader
			a.settingsNav(c)
			ui.Scroll(c).Fill().Padding(20).Gap(12).Children(func() {
				a.settingsAnnotColors(c)
			})
		})
	}, 920, 740)
	settle(annotTT, 2)
	uxWriteShot(t, annotTT, outDir, "14-annot-colors-settings.png")

	// ------------------------------------------------------------------
	// 4. 整理与写作：自动导出 .bib / 笔记与批注中心 / 关系图谱 / 快捷标签 / 命令面板 / 标识符添加
	// ------------------------------------------------------------------
	autobibState.mu.Lock()
	autobibState.loaded = true
	autobibState.targets = []autobib.Target{
		{ID: "ab-thesis", Path: "/Users/researcher/Documents/Thesis/chapters/refs.bib", Format: autobib.FormatBibTeX, ScopeName: "自然语言处理"},
		{ID: "ab-all", Path: "/Users/researcher/Documents/Papers/gotero-library.bib", Format: autobib.FormatBibLaTeX, ScopeName: "我的文库"},
	}
	autobibState.states = map[string]autobibTargetState{
		"ab-thesis": {done: true, count: 186, at: time.Date(2026, 12, 3, 10, 42, 0, 0, time.Local)},
		"ab-all":    {done: true, count: 642, at: time.Date(2026, 12, 3, 11, 15, 0, 0, time.Local)},
	}
	autobibState.mu.Unlock()
	a.set.pane = paneExport
	settle(setTT, 2)
	uxWriteShot(t, setTT, outDir, "15-autobib-settings.png")

	a.hub.scope = hubScopeOptions[0]
	a.hub.kind = hubKindOptions[0]
	a.hub.since = hubSinceOptions[0]
	a.hubReload()
	hubTT := uxNewTester(a.notesHubView, 1020, 680)
	settle(hubTT, 3)
	uxWriteShot(t, hubTT, outDir, "16-notes-hub.png")

	a.openGraph(ids["UXITEM01"])
	settle(mainTT, 3)
	uxWriteShot(t, mainTT, outDir, "17-knowledge-graph.png")
	a.closeGraph()
	settle(mainTT, 2)

	// Quick tag picker dialog over main library.
	tagTT := uxNewTester(a.rootView, 1400, 800)
	settle(tagTT, 2)
	if err := tagTT.Click("Attention Is All You Need"); err != nil {
		t.Fatal(err)
	}
	settle(tagTT, 2)
	tagTT.Key(ui.Cmd|ui.Shift, ui.KeyB)
	settle(tagTT, 2)
	tagTT.Type("方法")
	settle(tagTT, 2)
	uxWriteShot(t, tagTT, outDir, "18-tags-quick.png")
	a.srch.tp.qt = quickTagState{}
	settle(tagTT, 2)

	// Command palette overlay.
	a.cmdQuery = ""
	a.cmdSel = 0
	a.inputFocused = false
	a.cmdList.Selected = nil
	cmdTT := uxNewTester(func(c *ui.Context) {
		a.rootView(c)
		ui.Overlay(c, func() {
			ui.Column(c.Key("ux-cmd-backdrop")).Absolute().Left(0).Top(0).Size(1400, 800).Center().Background(ui.RGBA(15, 23, 42, 0.28)).Children(func() {
				ui.Column(c.Key("ux-cmd-card")).Size(560, 380).Radius(10).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.25)).Children(func() {
					a.cmdView(c)
				})
			})
		})
	}, 1400, 800)
	settle(cmdTT, 2)
	uxWriteShot(t, cmdTT, outDir, "19-command-palette.png")

	// Add by identifier (DOI / ISBN / arXiv) popover.
	lookTT := uxNewTester(a.rootView, 1400, 800)
	a.look.open = true
	a.look.text = "10.1038/s41586-024-07487-w\narXiv:2402.17764"
	a.look.msgTitle = ""
	a.look.msg = ""
	settle(lookTT, 2)
	if lookTT.HasText("输入标签，或从下面挑一个") {
		t.Fatal("quick tag picker still open in lookup screenshot")
	}
	uxWriteShot(t, lookTT, outDir, "20-lookup-identifier.png")
	a.look.open = false
	a.look.text = ""
	settle(mainTT, 1)

	// ------------------------------------------------------------------
	// 5. 无痛迁移与去官方依赖（核心亮点）
	// ------------------------------------------------------------------
	migApp := migrationApp(t)
	addBook(t, migApp, "现有工作文库示例", "张明", "2025")
	migApp.mig.sel = "/Users/researcher/Zotero"
	migApp.mig.probe = importer.Summary{Items: 1428, Attachments: 964, Notes: 312, Annotations: 2190, Collections: 38, StorageSize: 3860 * 1024 * 1024}
	migApp.mig.setProfileSummary(importer.ProfileSummary{
		ProfileDir: "/Users/researcher/Library/Application Support/Zotero/Profiles/default",
		MappedPrefs: []importer.RelayedPref{
			{SourceKey: "extensions.zotero.ZoteroPDFTranslate.secret", TargetKey: "langtr.key.deepl.key", Value: "hidden", Label: "DeepL 翻译密钥", Secret: true},
			{SourceKey: "extensions.zotero.greener.easyscholarKey", TargetKey: "jrank.easyscholarKey", Value: "hidden", Label: "期刊分区（easyScholar）密钥", Secret: true},
			{SourceKey: "extensions.zotero.attachmentRenameFormatString", TargetKey: "attachmentRenameTemplate", Value: "{{ authors }} - {{ year }} - {{ title }}", Label: "附件重命名模板"},
		},
		Extensions: []importer.ProfileExtension{
			{ID: "zotero-reading-list@test.example", Name: "Reading List", FilePath: "/tmp/rl.xpi", PrefCount: 3},
			{ID: "zotmoov@test.example", Name: "ZotMoov", FilePath: "/tmp/zm.xpi", PrefCount: 2},
			{ID: "better-bibtex@test.example", Name: "Better BibTeX for Zotero", FilePath: "/tmp/bbt.xpi", Builtin: true, BuiltinReason: "已内置"},
		},
	})
	migApp.dir = "/Users/researcher/Gotero"
	migApp.mig.totalItems = 1428
	migApp.mig.step = migStepConfirm
	migTT := uxNewTester(migApp.migrateView, 680, 520)
	settle(migTT, 2)
	uxWriteShot(t, migTT, outDir, "21-migrate-wizard.png")

	// Pure WebDAV full sync settings.
	_ = a.st.SetPref(prefWebDAVEnabled, "1")
	_ = a.st.SetPref(prefWebDAVURL, "https://dav.jianguoyun.com/dav/Gotero/")
	_ = a.st.SetPref(prefWebDAVUsername, "researcher@example.com")
	_ = a.st.SetPref(prefWebDAVPassword, "app-password-demo")
	_ = a.st.SetPref(prefWebDAVInitializedURL, "https://dav.jianguoyun.com/dav/Gotero/")
	_ = a.st.SetPref(prefWebDAVAuto, "1")
	_ = a.st.SetPref(prefWebDAVLastSyncAt, "2026-12-03 13:20:18")
	_ = a.st.SetPref(prefWebDAVLastSummary, "上传 18 · 下载 6 · 跳过 142 · 附件 12 个（坚果云 WebDAV）")
	a.set.pane = paneSync
	syncTT := uxNewTester(a.settingsView, 920, 740)
	settle(syncTT, 2)
	uxWriteShot(t, syncTT, outDir, "22-webdav-sync.png")

	// Browser capture extension ("Gotero 抓取") settings + 4-digit pairing dialog.
	pairedRaw, err := json.Marshal([]persistedCaptureClient{
		{
			TokenHash:  "hash-chrome-01",
			ClientID:   "ext-chrome-ux",
			ClientName: "Gotero 抓取（实验室桌面）",
			Browser:    "Chrome",
			CreatedAt:  time.Now().Add(-72 * time.Hour),
			LastUsedAt: time.Now().Add(-8 * time.Minute),
		},
		{
			TokenHash:  "hash-firefox-02",
			ClientID:   "ext-firefox-ux",
			ClientName: "Gotero 抓取（笔记本）",
			Browser:    "Firefox",
			CreatedAt:  time.Now().Add(-24 * time.Hour),
			LastUsedAt: time.Now().Add(-2 * time.Hour),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = a.st.SetPref(prefCapturePairedClients, string(pairedRaw))
	a.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	a.set.pane = paneCapture
	settle(syncTT, 2)
	uxWriteShot(t, syncTT, outDir, "23-browser-capture-ext.png")

	capSt := a.captureState()
	capSt.mu.Lock()
	capSt.activePair = &connector.PairingChallenge{
		PairID:    "pair-ux-demo",
		Code:      "4829",
		Name:      "Gotero 抓取扩展",
		Browser:   "Chrome",
		ExpiresAt: time.Now().Add(2*time.Minute + 45*time.Second),
	}
	capSt.mu.Unlock()
	pairTT := uxNewTester(a.capturePairDialogView, 480, 340)
	settle(pairTT, 2)
	uxWriteShot(t, pairTT, outDir, "24-capture-pair-dialog.png")

	// ------------------------------------------------------------------
	// 6. 社区插件与 AI：.xpi 插件管理 / 本机 MCP / 外观设置 / 关于与自动更新
	// ------------------------------------------------------------------
	xpiApp := xpiTestApp(t)
	xpiReadingList := writeAppXPI(t, "reading-list@example.com", "Reading List", `function startup() { Zotero.ItemTreeManager.registerColumn({ dataKey: "rl", label: "阅读清单" }); Zotero.MenuManager.registerMenu({ menuID: "rl-menu", label: "加入阅读清单" }); }`)
	xpiZoplicate := writeAppXPI(t, "zoplicate@example.com", "Zoplicate", `function startup() { Zotero.PreferencePanes.register({ pluginID: "zoplicate@example.com", label: "Zoplicate 查重" }); }`)
	xpiActions := writeAppXPI(t, "actions-tags@example.com", "Actions & Tags", `function startup() { Zotero.MenuManager.registerMenu({ menuID: "at-menu", label: "批量执行动作" }); Zotero.PreferencePanes.register({ pluginID: "actions-tags@example.com", label: "Actions & Tags" }); }`)
	for _, p := range []string{xpiReadingList, xpiZoplicate, xpiActions} {
		if _, err := xpiApp.xpi.Install(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	xpiApp.plugSel = "xpi:reading-list@example.com"
	plugTT := uxNewTester(xpiApp.pluginsView, 820, 560)
	settle(plugTT, 2)
	uxWriteShot(t, plugTT, outDir, "25-xpi-plugins.png")

	_ = a.st.SetPref(prefMCPEnabled, "true")
	mcpTT := uxNewTester(func(c *ui.Context) {
		ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
			a.set.pane = paneAdvanced
			a.settingsNav(c)
			ui.Scroll(c).Fill().Padding(20).Gap(12).Children(func() {
				a.settingsMCP(c)
			})
		})
	}, 920, 640)
	settle(mcpTT, 2)
	uxWriteShot(t, mcpTT, outDir, "26-mcp-settings.png")

	a.set.accent = "#2563eb"
	a.set.accentOwn = true
	a.set.pane = paneAppearance
	appTT := uxNewTester(a.settingsView, 920, 680)
	settle(appTT, 2)
	uxWriteShot(t, appTT, outDir, "27-appearance-settings.png")

	// About & Auto-Updater window showing available update state.
	updApp := testApp(t)
	updBackend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.1.1",
				Notes:   "• 优化扫描件深色反色清晰度与多栏批注渲染\n• 新增 WebDAV 增量同步状态摘要与冲突找回",
			}, nil
		},
	}
	updApp.setUpdaterBackend(updBackend)
	if err := updApp.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	aboutTT := uxNewTester(updApp.aboutView, 520, 440)
	settle(aboutTT, 2)
	uxWriteShot(t, aboutTT, outDir, "28-about-updater.png")
	_ = fmt.Sprintf("generated 28 UX screenshots in %s", outDir)
}
