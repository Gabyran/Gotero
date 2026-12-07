package app

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/extbundle"
	"gotero/internal/i18n"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/webcapture"
)

type uiPreviewPlan struct {
	Title    string               `json:"title,omitempty"`
	Director string               `json:"director,omitempty"`
	Scopes   []string             `json:"scopes,omitempty"`
	Scenes   []uiPreviewPlanScene `json:"scenes"`
}

type uiPreviewPlanScene struct {
	ID          string              `json:"id"`
	Scope       string              `json:"scope,omitempty"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Still       string              `json:"still"`
	View        string              `json:"view"`
	Pane        string              `json:"pane,omitempty"`
	Locale      string              `json:"locale,omitempty"`
	Dark        *bool               `json:"dark,omitempty"`
	Steps       []uiPreviewPlanStep `json:"steps"`
}

type uiPreviewPlanStep struct {
	Op       string `json:"op"`
	Target   string `json:"target,omitempty"`
	Text     string `json:"text,omitempty"`
	Frames   int    `json:"frames,omitempty"`
	Steps    int    `json:"steps,omitempty"`
	Dark     bool   `json:"dark,omitempty"`
	Locale   string `json:"locale,omitempty"`
	Pane     string `json:"pane,omitempty"`
	Theme    string `json:"theme,omitempty"`
	Page     int    `json:"page,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

func previewPaneIndex(name string) int {
	n := strings.ToLower(strings.TrimSpace(name))
	for i, k := range paneKeys {
		if k == n {
			return i
		}
	}
	return paneGeneral
}

func setupPreviewSettingsFixtures(t *testing.T, a *App) func() {
	t.Helper()
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()
	a.set.baseCount = 3
	a.set.ftCount = 5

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
	return a.stopCaptureServer
}

func runUIPreviewPlan(t *testing.T, outDir, planPath string) {
	t.Helper()
	defer i18n.SetLocale(i18n.DefaultLocale)

	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("read preview plan %s: %v", planPath, err)
	}
	var plan uiPreviewPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("parse preview plan %s: %v", planPath, err)
	}
	if len(plan.Scenes) == 0 {
		t.Fatalf("preview plan %s contains no scenes", planPath)
	}

	scopeMap := map[string]bool{}
	for _, s := range plan.Scopes {
		if strings.TrimSpace(s) != "" {
			scopeMap[s] = true
		}
	}
	for _, sc := range plan.Scenes {
		if strings.TrimSpace(sc.Scope) != "" {
			scopeMap[sc.Scope] = true
		}
	}

	rec := newUIPreviewRecorder(t, outDir, scopeMap)
	rec.director = plan.Director
	rec.planTitle = plan.Title

	a, attID := previewFixtureApp(t)
	stopCapture := setupPreviewSettingsFixtures(t, a)
	t.Cleanup(stopCapture)

	mainOverlay := ui.NewSignal("") // "", "about", "commands", "panel"
	showWizard := ui.NewSignal(false)
	lastPairCode := ""
	darkMode := false

	mainView := withPreviewCaption(func() {
		a.rootView()
		ui.DynamicOn(mainOverlay.Get, func(ov string) {
			switch ov {
			case "about":
				ui.Overlay(func() {
					ui.Column().Key("preview-about-backdrop").Style(
						s.Position(s.Absolute), s.Left(0), s.Top(0),
						s.Width(uiPreviewWidth), s.Height(uiPreviewHeight),
						s.Justify(s.Center), s.Align(s.Center),
						s.Background(s.RGBA(15, 23, 42, 0.30)),
					).Children(func() {
						ui.Column().Key("preview-about-card").Style(
							s.Width(480), s.Height(410), s.Radius(10),
							s.Background(s.Palette.Background),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: s.RGBA(0, 0, 0, 0.25)}),
						).Children(func() {
							a.aboutView()
						})
					})
				})
			case "commands":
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
			case "panel":
				ui.Overlay(func() {
					ui.Column().Key("preview-panel-backdrop").Style(
						s.Position(s.Absolute), s.Left(0), s.Top(0),
						s.Width(uiPreviewWidth), s.Height(uiPreviewHeight),
						s.Justify(s.Center), s.Align(s.Center),
						s.Background(s.RGBA(15, 23, 42, 0.28)),
					).Children(func() {
						ui.Column().Key("preview-panel-card").Style(
							s.Width(560), s.Height(440), s.Radius(10),
							s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.25)}),
						).Children(func() {
							a.panelView()
						})
					})
				})
			}
		})
	}, rec.caption)
	mainTT := newV1Tester(t, mainView, uiPreviewWidth, uiPreviewHeight)

	settingsView := withPreviewCaption(func() {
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
	settingsTT := newV1Tester(t, settingsView, uiPreviewWidth, uiPreviewHeight)

	setAllDark := func(d bool) {
		darkMode = d
		mainTT.SetDark(d)
		settingsTT.SetDark(d)
	}

	for _, sc := range plan.Scenes {
		sc := sc
		if sc.View == "reader_translate" {
			rec.scene(sc.Scope, sc.ID, sc.Name, sc.Description, sc.Still, func() []byte {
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
				trShotSelectPDF(t, trTT, trReader)
				rec.hold(trTT, 12)
				trShotCard(t, trTT, trReader)
				return rec.hold(trTT, 28)
			})
			continue
		}

		rec.scene(sc.Scope, sc.ID, sc.Name, sc.Description, sc.Still, func() []byte {
			if sc.Locale != "" {
				if err := a.setUILanguage(sc.Locale); err != nil {
					t.Fatalf("scene %s set locale %q: %v", sc.ID, sc.Locale, err)
				}
			}
			if sc.Dark != nil {
				setAllDark(*sc.Dark)
			}

			var tt *ui.Tester
			switch strings.ToLower(strings.TrimSpace(sc.View)) {
			case "settings":
				tt = settingsTT
				if sc.Pane != "" {
					a.set.pane = previewPaneIndex(sc.Pane)
				}
				showWizard.Set(false)
			case "about":
				tt = mainTT
				mainOverlay.Set("about")
			case "commands":
				tt = mainTT
				mainOverlay.Set("commands")
				a.sig().cmdQuery.Set("")
				a.cmdSel = 0
				a.inputFocused = false
				a.sv().cmdKey.Set("")
			case "panel":
				tt = mainTT
				mainOverlay.Set("panel")
				a.sig().query.Set("")
				a.hits = nil
				a.sv().hits.Set(nil)
				a.hitSel = -1
				a.inputFocused = false
			default:
				tt = mainTT
				mainOverlay.Set("")
			}

			tt.SetDark(darkMode)
			tt.Frame()

			var lastRaw []byte
			for _, st := range sc.Steps {
				switch st.Op {
				case "hold":
					n := st.Frames
					if n <= 0 {
						n = 14
					}
					lastRaw = rec.hold(tt, n)
				case "caption":
					rec.setCaption(st.Text)
					lastRaw = rec.captureFrame(tt)
				case "click":
					steps := st.Steps
					if steps <= 0 {
						steps = 12
					}
					if _, ok := tt.Find(st.Target); !ok {
						if st.Optional {
							continue
						}
						t.Fatalf("scene %s: click target %q not found in texts=%v", sc.ID, st.Target, tt.Texts())
					}
					rec.glideAndClick(tt, st.Target, steps)
					lastRaw = rec.captureFrame(tt)
				case "type":
					tt.Type(st.Text)
					settle(tt, 2)
					lastRaw = rec.captureFrame(tt)
				case "set_dark":
					setAllDark(st.Dark)
					tt.Frame()
					lastRaw = rec.captureFrame(tt)
				case "set_locale":
					if err := a.setUILanguage(st.Locale); err != nil {
						t.Fatalf("scene %s: set_locale %q: %v", sc.ID, st.Locale, err)
					}
					tt.Frame()
					lastRaw = rec.captureFrame(tt)
				case "set_pane":
					a.set.pane = previewPaneIndex(st.Pane)
					tt.Frame()
					lastRaw = rec.captureFrame(tt)
				case "assert_text":
					tt.Frame()
					if !tt.HasText(st.Text) {
						t.Fatalf("scene %s: assert_text %q failed; texts=%v", sc.ID, st.Text, tt.Texts())
					}
				case "open_reader":
					mainOverlay.Set("")
					a.openTab(attID)
					if !waitActivePage(mainTT, a, 20*time.Second) {
						t.Fatalf("scene %s: reader page did not render, status=%q", sc.ID, a.status)
					}
					if r := a.activeReader(); r != nil {
						waitPreviewReaderPage(t, r, mainTT, 0)
					}
					lastRaw = rec.captureFrame(mainTT)
				case "reader_theme":
					if r := a.activeReader(); r != nil {
						dark := st.Theme == "dark"
						setAllDark(dark)
						r.do(func() { r.chooseTheme(st.Theme, dark) })()
						waitPreviewReaderPage(t, r, mainTT, r.currentPage())
						lastRaw = rec.captureFrame(mainTT)
					}
				case "reader_page":
					if r := a.activeReader(); r != nil {
						r.jumpTo(st.Page)
						waitPreviewReaderPage(t, r, mainTT, st.Page)
						lastRaw = rec.captureFrame(mainTT)
					}
				case "close_reader":
					a.closeAllTabs()
					setAllDark(false)
					mainTT.Frame()
					lastRaw = rec.captureFrame(mainTT)
				case "open_capture_wizard":
					showWizard.Set(true)
					settingsTT.Frame()
					lastRaw = rec.captureFrame(settingsTT)
				case "trigger_capture_pairing":
					baseURL := "http://" + a.captureServer().Addr()
					_, lastPairCode = startPairingHTTP(t, baseURL, "Gotero 抓取", "Chrome")
					drainAppUIQueue(a)
					settingsTT.Frame()
					if !settingsTT.HasText(lastPairCode) {
						t.Fatalf("scene %s: pairing code %q missing", sc.ID, lastPairCode)
					}
					lastRaw = rec.captureFrame(settingsTT)
				case "approve_capture_pairing":
					if codeRect, ok := settingsTT.Find(lastPairCode); ok {
						rec.glideAndClickAt(settingsTT, 360+560-86, codeRect.Y+codeRect.H/2, 14)
					} else {
						rec.glideAndClick(settingsTT, "允许连接", 14)
					}
					lastRaw = rec.captureFrame(settingsTT)
				case "close_capture_wizard":
					showWizard.Set(false)
					settingsTT.Frame()
					lastRaw = rec.captureFrame(settingsTT)
				default:
					t.Fatalf("scene %s: unsupported preview op %q", sc.ID, st.Op)
				}
			}
			if len(lastRaw) == 0 {
				lastRaw = rec.hold(tt, 18)
			}
			return lastRaw
		})
	}

	rec.writeManifest()
}
