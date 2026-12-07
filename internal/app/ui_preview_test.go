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
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/extbundle"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/sync"
	"gotero/internal/webcapture"
)

const (
	uiPreviewWidth  = 1280
	uiPreviewHeight = 800
	uiPreviewFPS    = 30
)

type uiPreviewManifest struct {
	Title       string           `json:"title,omitempty"`
	Director    string           `json:"director,omitempty"`
	Width       int              `json:"width"`
	Height      int              `json:"height"`
	FPS         int              `json:"fps"`
	TotalFrames int              `json:"total_frames"`
	Scopes      []string         `json:"scopes,omitempty"`
	Scenes      []uiPreviewScene `json:"scenes"`
}

type uiPreviewScene struct {
	ID          string `json:"id"`
	Scope       string `json:"scope,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
	StartFrame  int    `json:"start_frame"`
	EndFrame    int    `json:"end_frame"`
	Still       string `json:"still"`
}

type uiPreviewRecorder struct {
	t         *testing.T
	dir       string
	stillsDir string
	frameIdx  int
	planTitle string
	director  string
	scopes    []string
	scenes    []uiPreviewScene
	cursor    previewCursorState
	caption   *ui.Signal[string]
}

func newUIPreviewRecorder(t *testing.T, dir string, scopeMap map[string]bool) *uiPreviewRecorder {
	t.Helper()
	stillsDir := filepath.Join(dir, "stills")
	if err := os.MkdirAll(stillsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	scopes := make([]string, 0, len(scopeMap))
	for k, ok := range scopeMap {
		if ok {
			scopes = append(scopes, k)
		}
	}
	sort.Strings(scopes)
	return &uiPreviewRecorder{
		t:         t,
		dir:       dir,
		stillsDir: stillsDir,
		scopes:    scopes,
		caption:   ui.NewSignal(""),
	}
}

func (r *uiPreviewRecorder) setCaption(text string) {
	r.caption.Set(text)
}

func (r *uiPreviewRecorder) encodeFrame(tt *ui.Tester) []byte {
	r.t.Helper()
	tt.Frame()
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
	var buf bytes.Buffer
	if err := png.Encode(&buf, composited); err != nil {
		r.t.Fatal(err)
	}
	return buf.Bytes()
}

func (r *uiPreviewRecorder) writeFrameBytes(raw []byte) {
	r.t.Helper()
	r.frameIdx++
	path := filepath.Join(r.dir, fmt.Sprintf("frame-%04d.png", r.frameIdx))
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *uiPreviewRecorder) hold(tt *ui.Tester, frames int) []byte {
	r.t.Helper()
	var last []byte
	for i := 0; i < frames; i++ {
		if r.cursor.rippleStep > 0 || i == 0 {
			last = r.captureFrame(tt)
		} else {
			r.writeFrameBytes(last)
		}
	}
	return last
}

func (r *uiPreviewRecorder) saveStillBytes(name string, raw []byte) {
	r.t.Helper()
	path := filepath.Join(r.stillsDir, name)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *uiPreviewRecorder) scene(scope, id, name, desc, still string, fn func() []byte) {
	r.t.Helper()
	start := r.frameIdx + 1
	r.setCaption(name)
	lastRaw := fn()
	end := r.frameIdx
	if still != "" && len(lastRaw) > 0 {
		r.saveStillBytes(still, lastRaw)
	}
	r.scenes = append(r.scenes, uiPreviewScene{
		ID:          id,
		Scope:       scope,
		Name:        name,
		Description: desc,
		StartFrame:  start,
		EndFrame:    end,
		Still:       filepath.ToSlash(filepath.Join("stills", still)),
	})
}

func (r *uiPreviewRecorder) writeManifest() {
	r.t.Helper()
	manifest := uiPreviewManifest{
		Title:       r.planTitle,
		Director:    r.director,
		Width:       uiPreviewWidth,
		Height:      uiPreviewHeight,
		FPS:         uiPreviewFPS,
		TotalFrames: r.frameIdx,
		Scopes:      r.scopes,
		Scenes:      r.scenes,
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "manifest.json"), append(raw, '\n'), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func previewColorCount(img *image.RGBA) int {
	seen := make(map[uint32]struct{}, 64)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 8 {
		for x := b.Min.X; x < b.Max.X; x += 8 {
			p := img.RGBAAt(x, y)
			seen[uint32(p.R)<<16|uint32(p.G)<<8|uint32(p.B)] = struct{}{}
			if len(seen) >= 24 {
				return len(seen)
			}
		}
	}
	return len(seen)
}

func waitPreviewReaderPage(t *testing.T, r *nativeReader, tt *ui.Tester, page int) {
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
	t.Fatalf("reader page %d did not finish rendering in time", page)
}

func previewFixtureApp(t *testing.T) (*App, int64) {
	t.Helper()
	a, _ := freshApp(t)
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := a.st.PutObject(ctx, lib, typ, &sync.Object{
			Key:     key,
			Version: 3,
			Synced:  true,
			Data:    data,
		}); err != nil {
			t.Fatal(err)
		}
	}

	put(sync.TypeCollection, "COLLNLP1", map[string]any{"name": "自然语言处理", "parentCollection": false})
	put(sync.TypeCollection, "COLLML01", map[string]any{"name": "机器学习", "parentCollection": false})
	put(sync.TypeCollection, "COLLCV01", map[string]any{"name": "计算机视觉", "parentCollection": false})
	put(sync.TypeCollection, "COLLREV1", map[string]any{"name": "综述与方法论", "parentCollection": false})

	items := []struct {
		key, itemType, title, pub, date, doi, abs string
		creators                                  []any
		collections                               []any
		tags                                      []any
	}{
		{
			key:         "PRVITEM1",
			itemType:    "conferencePaper",
			title:       "Attention Is All You Need",
			pub:         "Advances in Neural Information Processing Systems (NeurIPS)",
			date:        "2017",
			doi:         "10.5555/3295222.3295349",
			abs:         "The dominant sequence transduction models are based on complex recurrent or convolutional neural networks. We propose a new simple network architecture, the Transformer, based solely on attention mechanisms.",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "Vaswani", "firstName": "Ashish"}, map[string]any{"creatorType": "author", "lastName": "Shazeer", "firstName": "Noam"}},
			collections: []any{"COLLNLP1", "COLLML01"},
			tags:        []any{map[string]any{"tag": "Transformer"}, map[string]any{"tag": "NLP"}, map[string]any{"tag": "核心文献"}},
		},
		{
			key:         "PRVITEM2",
			itemType:    "journalArticle",
			title:       "医学影像残差网络综述",
			pub:         "计算机学报",
			date:        "2024",
			doi:         "10.11897/SP.J.1016.2024.00128",
			abs:         "系统梳理了面向 CT 与 MRI 医学影像的多尺度残差编码器结构、小样本分割泛化策略与临床辅助诊断落地实践。",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "张", "firstName": "明"}, map[string]any{"creatorType": "author", "lastName": "李", "firstName": "华"}},
			collections: []any{"COLLCV01", "COLLREV1"},
			tags:        []any{map[string]any{"tag": "医学影像"}, map[string]any{"tag": "综述"}},
		},
		{
			key:         "PRVITEM3",
			itemType:    "conferencePaper",
			title:       "Retrieval-Augmented Generation for Knowledge-Intensive NLP Tasks",
			pub:         "Advances in Neural Information Processing Systems (NeurIPS)",
			date:        "2020",
			doi:         "10.5555/3495724.3496517",
			abs:         "We explore a general-purpose fine-tuning recipe for retrieval-augmented generation (RAG) combining pre-trained parametric and non-parametric memory for language generation.",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "Lewis", "firstName": "Patrick"}},
			collections: []any{"COLLNLP1", "COLLML01"},
			tags:        []any{map[string]any{"tag": "RAG"}, map[string]any{"tag": "知识检索"}},
		},
		{
			key:         "PRVITEM4",
			itemType:    "conferencePaper",
			title:       "Large Language Models as Zero-Shot Reasoners",
			pub:         "Advances in Neural Information Processing Systems (NeurIPS)",
			date:        "2022",
			doi:         "10.5555/3600270.3601883",
			abs:         "We show that large language models are decent zero-shot reasoners by simply adding 'Let's think step by step' before each answer.",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "Kojima", "firstName": "Takeshi"}},
			collections: []any{"COLLML01"},
			tags:        []any{map[string]any{"tag": "LLM"}, map[string]any{"tag": "推理"}},
		},
		{
			key:         "PRVITEM5",
			itemType:    "journalArticle",
			title:       "中文学术文献自动翻译与术语对齐综述",
			pub:         "中文信息学报",
			date:        "2025",
			doi:         "10.3969/j.issn.1003-0077.2025.02.001",
			abs:         "探讨双语学术文献阅读器中的实时划词翻译、领域术语库约束与跨页句法上下文保持方法。",
			creators:    []any{map[string]any{"creatorType": "author", "lastName": "陈", "firstName": "雪"}, map[string]any{"creatorType": "author", "lastName": "王", "firstName": "强"}},
			collections: []any{"COLLNLP1", "COLLREV1"},
			tags:        []any{map[string]any{"tag": "机器翻译"}, map[string]any{"tag": "术语库"}},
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
			"creators":         it.creators,
			"collections":      it.collections,
			"tags":             it.tags,
			"dateAdded":        "2026-01-15 10:00:00",
			"dateModified":     "2026-01-20 14:30:00",
		})
	}

	put(sync.TypeItem, "PRVNOTE1", map[string]any{
		"itemType":   "note",
		"parentItem": "PRVITEM1",
		"note":       "<p>阅读要点：Multi-Head Self-Attention 替代 RNN/CNN，显著提升长程依赖建模与训练并行度。</p>",
	})

	pdfBytes, err := os.ReadFile(filepath.Join("..", "reader", "testdata", "en.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	attKey := "PRVATT01"
	attDir := filepath.Join(a.dir, "storage", attKey)
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "paper.pdf"), pdfBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	put(sync.TypeItem, attKey, map[string]any{
		"itemType":    "attachment",
		"parentItem":  "PRVITEM1",
		"linkMode":    "imported_file",
		"title":       "Attention Is All You Need.pdf",
		"contentType": "application/pdf",
		"filename":    "paper.pdf",
	})

	a.layout.collections = true
	a.layout.tags = true
	a.layout.item = true
	a.load()
	return a, savedItemID(t, a, attKey)
}

func TestUIPreviewRecording(t *testing.T) {
	outDir := strings.TrimSpace(os.Getenv("GOTERO_PREVIEW_DIR"))
	if outDir == "" {
		t.Skip("set GOTERO_PREVIEW_DIR to record UI preview frames")
	}
	if planPath := strings.TrimSpace(os.Getenv("GOTERO_PREVIEW_PLAN")); planPath != "" {
		runUIPreviewPlan(t, outDir, planPath)
		return
	}

	scopes := parsePreviewScopes(os.Getenv("GOTERO_PREVIEW_SCOPES"))
	rec := newUIPreviewRecorder(t, outDir, scopes)
	a, attID := previewFixtureApp(t)

	if scopes["library"] || scopes["reader"] {
		mainTT := newV1Tester(t, withPreviewCaption(a.rootView, rec.caption), uiPreviewWidth, uiPreviewHeight)
		mainTT.Frame()

		if scopes["library"] {
			rec.scene(
				"library",
				"library-light",
				"主文库浅色界面 · 点击查看条目详情",
				"展示左侧分类与标签树、中间文献列表及右侧详情面板",
				"01-library-light.png",
				func() []byte {
					rec.hold(mainTT, 12)
					rec.glideAndClick(mainTT, "Attention Is All You Need", 14)
					if !mainTT.HasText("Vaswani") && !mainTT.HasText("Attention Is All You Need") {
						t.Fatalf("library item not rendered: %v", mainTT.Texts())
					}
					return rec.hold(mainTT, 26)
				},
			)

			rec.scene(
				"library",
				"library-dark",
				"切换中文文献条目与深色主题",
				"点击中文期刊综述条目并将主界面切换为深色外观",
				"02-library-item-dark.png",
				func() []byte {
					rec.glideAndClick(mainTT, "医学影像残差网络综述", 14)
					rec.hold(mainTT, 14)
					mainTT.SetDark(true)
					mainTT.Frame()
					if !mainTT.HasText("计算机学报") {
						t.Fatalf("dark library detail missing: %v", mainTT.Texts())
					}
					return rec.hold(mainTT, 28)
				},
			)
		}

		if scopes["reader"] {
			mainTT.SetDark(false)
			mainTT.Frame()
			a.openTab(attID)
			if !waitActivePage(mainTT, a, 20*time.Second) {
				t.Fatalf("reader first page never rendered, status = %q", a.status)
			}
			r := a.activeReader()
			if r == nil {
				t.Fatal("activeReader is nil after openTab")
			}

			rec.scene(
				"reader",
				"reader-pdf-light",
				"原生 PDF 阅读器（浅色渲染）",
				"打开原生 PDF 阅读器标签页并完成首页高清渲染",
				"03-reader-pdf-light.png",
				func() []byte {
					waitPreviewReaderPage(t, r, mainTT, 0)
					return rec.hold(mainTT, 24)
				},
			)

			rec.scene(
				"reader",
				"reader-pdf-sepia",
				"原生 PDF 阅读器（棕褐护眼主题）",
				"在阅读器内切换至棕褐护眼纸张配色并重绘页面",
				"04-reader-pdf-sepia.png",
				func() []byte {
					r.do(func() { r.chooseTheme("sepia", false) })()
					waitPreviewReaderPage(t, r, mainTT, 0)
					return rec.hold(mainTT, 24)
				},
			)

			rec.scene(
				"reader",
				"reader-pdf-dark",
				"原生 PDF 阅读器（深色主题与翻页）",
				"切换至深色阅读模式并翻页至第 2 页渲染瓦片",
				"05-reader-pdf-dark.png",
				func() []byte {
					mainTT.SetDark(true)
					r.do(func() { r.chooseTheme("dark", true) })()
					waitPreviewReaderPage(t, r, mainTT, 0)
					rec.hold(mainTT, 18)
					r.jumpTo(1)
					waitPreviewReaderPage(t, r, mainTT, 1)
					return rec.hold(mainTT, 26)
				},
			)

			a.closeAllTabs()
			mainTT.SetDark(false)
			mainTT.Frame()
		}
	}

	if scopes["sync"] || scopes["capture"] {
		if err := a.st.SetPref(prefWebDAVEnabled, "1"); err != nil {
			t.Fatal(err)
		}
		if err := a.st.SetPref(prefWebDAVURL, "https://dav.jianguoyun.com/dav/Gotero/"); err != nil {
			t.Fatal(err)
		}
		if err := a.st.SetPref(prefWebDAVUsername, "researcher@example.com"); err != nil {
			t.Fatal(err)
		}
		if err := a.st.SetPref(prefWebDAVAuto, "1"); err != nil {
			t.Fatal(err)
		}
		if err := a.st.SetPref(prefWebDAVLastSummary, "已同步 5 条条目、4 个分类、1 份 PDF 附件"); err != nil {
			t.Fatal(err)
		}

		pairedRaw, err := json.Marshal([]persistedCaptureClient{{
			TokenHash:  "preview-hash-01",
			ClientID:   "ext-chrome-preview",
			ClientName: "Gotero 抓取扩展",
			Browser:    "Chrome",
			CreatedAt:  time.Now().Add(-48 * time.Hour),
			LastUsedAt: time.Now().Add(-15 * time.Minute),
		}})
		if err != nil {
			t.Fatal(err)
		}
		if err := a.st.SetPref(prefCapturePairedClients, string(pairedRaw)); err != nil {
			t.Fatal(err)
		}
		a.startCaptureServerWith(captureServerOptions{
			ephemeral: true,
			capturer:  webcapture.New(nil),
		})
		t.Cleanup(a.stopCaptureServer)

		// Stage lightweight in-memory bundle for preview wizard interactions.
		st := a.captureState()
		st.mu.Lock()
		st.extSource = &extbundle.Source{
			Assets: fstest.MapFS{
				"assets/chrome.zip":  &fstest.MapFile{Data: testExtZip(t, `{"manifest_version":3,"name":"Gotero 抓取"}`)},
				"assets/firefox.zip": &fstest.MapFile{Data: testExtZip(t, `{"manifest_version":3,"name":"Gotero 抓取"}`)},
			},
		}
		st.installBaseClients = 1
		st.mu.Unlock()
		a.set.revealPath = func(string) {}

		showWizard := ui.NewSignal(false)
		settingsWithWizard := withPreviewCaption(func() {
			a.settingsView()
			ui.Show(showWizard.Get, func() {
				ui.Overlay(func() {
					ui.Column().Key("preview-wizard-backdrop").Style(
						s.Position(s.Absolute), s.Left(0), s.Top(0),
						s.Width(uiPreviewWidth), s.Height(uiPreviewHeight),
						s.Justify(s.Center), s.Align(s.Center),
						s.Background(s.RGBA(15, 23, 42, 0.34)),
					).Children(func() {
						ui.Column().Key("preview-wizard-card").Style(
							s.Width(560), s.Height(540), s.Radius(10),
							s.Background(s.Palette.Background),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.Shadow(s.BoxShadow{Y: 14, Blur: 38, Color: s.RGBA(0, 0, 0, 0.26)}),
						).Children(func() {
							a.captureInstallWizardView()
						})
					})
				})
			})
		}, rec.caption)

		if scopes["sync"] {
			a.set.pane = paneSync
		} else {
			a.set.pane = paneCapture
		}
		settingsTT := newV1Tester(t, settingsWithWizard, uiPreviewWidth, uiPreviewHeight)
		settingsTT.Frame()

		if scopes["sync"] {
			rec.scene(
				"sync",
				"settings-webdav-sync",
				"纯 WebDAV 同步设置页",
				"配置坚果云 / Nextcloud WebDAV 地址、自动同步频率与冲突处理",
				"06-settings-webdav-sync.png",
				func() []byte {
					if !settingsTT.HasText("用坚果云、InfiniCLOUD、Nextcloud 等 WebDAV 网盘") {
						t.Fatalf("webdav sync pane missing: %v", settingsTT.Texts())
					}
					return rec.hold(settingsTT, 28)
				},
			)
		}

		if scopes["capture"] {
			rec.scene(
				"capture",
				"settings-browser-capture",
				"设置 → 浏览器扩展 · 点击「安装到浏览器…」",
				"展示 23129 本地服务、已配对浏览器与独立安装向导入口",
				"07-settings-browser-capture.png",
				func() []byte {
					if a.set.pane != paneCapture {
						rec.glideAndClick(settingsTT, "浏览器扩展", 14)
					} else {
						rec.hold(settingsTT, 12)
					}
					if !settingsTT.HasText("装上「Gotero 抓取」扩展") {
						t.Fatalf("capture extension pane missing: %v", settingsTT.Texts())
					}
					return rec.hold(settingsTT, 22)
				},
			)

			rec.scene(
				"capture",
				"capture-install-wizard",
				"浏览器扩展安装向导 · Chrome / Edge / Firefox 切换与实时配对",
				"弹出独立模态向导，切换浏览器说明并在第 3 步实时核对 4 位确认码完成连接",
				"08-capture-install-wizard.png",
				func() []byte {
					installBtn := "安装到浏览器…"
					if _, ok := settingsTT.Find(installBtn); !ok {
						installBtn = "连接另一个浏览器…"
					}
					rec.glideAndClick(settingsTT, installBtn, 14)
					showWizard.Set(true)
					settingsTT.Frame()
					rec.hold(settingsTT, 18)

					rec.setCaption("向导 · 切换 Edge 与 Firefox 查看对应安装步骤")
					edgeRect, _ := settingsTT.Find("Edge")
					rec.glideAndClick(settingsTT, "Edge", 12)
					rec.hold(settingsTT, 14)
					rec.glideAndClick(settingsTT, "Firefox", 12)
					rec.hold(settingsTT, 16)
					if edgeRect.W > 0 {
						rec.glideAndClickAt(settingsTT, edgeRect.X-edgeRect.W*0.75, edgeRect.Y+edgeRect.H/2, 12)
					} else {
						st.mu.Lock()
						st.installBrowser = installBrowserChrome
						st.mu.Unlock()
					}
					rec.hold(settingsTT, 10)

					rec.setCaption("向导第 3 步 · 收到扩展连接请求，实时核对 4 位确认码")
					baseURL := "http://" + a.captureServer().Addr()
					_, code := startPairingHTTP(t, baseURL, "Gotero 抓取", "Chrome")
					drainAppUIQueue(a)
					settingsTT.Frame()
					if !settingsTT.HasText(code) {
						t.Fatalf("wizard missing pairing code %q: %v", code, settingsTT.Texts())
					}
					rec.hold(settingsTT, 20)

					rec.setCaption("点击「允许连接」完成浏览器扩展配对")
					if codeRect, ok := settingsTT.Find(code); ok {
						// Click the primary 「允许连接」 button on the right side of the modal Step 3 row.
						rec.glideAndClickAt(settingsTT, 360+560-86, codeRect.Y+codeRect.H/2, 14)
					} else {
						rec.glideAndClick(settingsTT, "允许连接", 14)
					}
					if !settingsTT.HasText("已连接") {
						t.Fatalf("wizard did not show connected state: %v", settingsTT.Texts())
					}
					return rec.hold(settingsTT, 26)
				},
			)
			showWizard.Set(false)
		}
	}

	if scopes["command"] {
		a.sig().cmdQuery.Set("")
		a.cmdSel = 0
		a.inputFocused = false
		a.sv().cmdKey.Set("")
		cmdOverlay := withPreviewCaption(func() {
			a.rootView()
			ui.Overlay(func() {
				ui.Column().Key("preview-cmd-backdrop").Style(
					s.Position(s.Absolute), s.Left(0), s.Top(0),
					s.Width(uiPreviewWidth), s.Height(uiPreviewHeight),
					s.Justify(s.Center), s.Align(s.Center),
					s.Background(s.RGBA(15, 23, 42, 0.28)),
				).Children(func() {
					ui.Column().Key("preview-cmd-card").Style(
						s.Width(560), s.Height(380), s.Radius(10),
						s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.25)}),
					).Children(func() {
						a.cmdView()
					})
				})
			})
		}, rec.caption)
		cmdTT := newV1Tester(t, cmdOverlay, uiPreviewWidth, uiPreviewHeight)
		cmdTT.Frame()

		rec.scene(
			"command",
			"command-palette",
			"全局命令面板 · 关键词实时检索",
			"唤醒原生命令面板并输入关键词过滤核心操作",
			"09-command-palette.png",
			func() []byte {
				rec.hold(cmdTT, 12)
				cmdTT.Type("设置")
				settle(cmdTT, 2)
				if !cmdTT.HasText("设置…") {
					t.Fatalf("command palette filter missing expected item: %v", cmdTT.Texts())
				}
				return rec.hold(cmdTT, 24)
			},
		)
	}

	if scopes["reader"] {
		trReader := trShotPDFReader(t)
		trTT := newV1Tester(t, withPreviewCaption(trReader.view, rec.caption), uiPreviewWidth, uiPreviewHeight)
		settle(trTT, 10)
		if err := trReader.opts.Store.SaveAnnotation(context.Background(), trReader.toReader(nreader.Annotation{
			Key:          "PRVANNOT1",
			Type:         nreader.TypeHighlight,
			Text:         "La traducción es un arte difícil",
			Color:        "#ffd400",
			Page:         0,
			PageLabel:    "1",
			Rects:        []pdfapi.Rect{{X0: 72, Y0: 660, X1: 360, Y1: 678}},
			DateAdded:    isoNow(),
			DateModified: isoNow(),
			SortIndex:    "00000|000000|00000",
		})); err != nil {
			t.Fatal(err)
		}
		trReader.loadAnnotations()
		settle(trTT, 3)

		rec.scene(
			"reader",
			"reader-translate-annot",
			"阅读器批注与原生划词翻译卡片",
			"在 PDF 阅读器中选中文本并弹出原生划词翻译结果卡片",
			"10-reader-translate-annot.png",
			func() []byte {
				trShotSelectPDF(t, trTT, trReader)
				rec.hold(trTT, 12)
				trShotCard(t, trTT, trReader)
				if !trTT.HasText("翻译是一门艰难的艺术") {
					t.Fatalf("translation card missing: %v", trTT.Texts())
				}
				return rec.hold(trTT, 30)
			},
		)
	}

	rec.writeManifest()
}
