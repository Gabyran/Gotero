package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/extbundle"
	"gotero/internal/i18n"
	"gotero/internal/importer"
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

	previewHome := t.TempDir()
	t.Setenv("HOME", previewHome)
	a, attID := previewFixtureApp(t)
	previewDataDir := filepath.Join(previewHome, "Gotero")
	if err := os.MkdirAll(previewDataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.dir, "storage")); err == nil {
		_ = os.Rename(filepath.Join(a.dir, "storage"), filepath.Join(previewDataDir, "storage"))
	}
	a.dir = previewDataDir
	stopCapture := setupPreviewSettingsFixtures(t, a)
	t.Cleanup(stopCapture)

	mainOverlay := "" // "", "about", "commands", "panel"
	showWizard := false
	lastPairCode := ""
	darkMode := false

	// Single unified tester for main window + modal overlays (avoids sharing ListState across testers).
	mainView := withPreviewCaption(func(c *ui.Context) {
		a.rootView(c)
		switch mainOverlay {
		case "about":
			ui.Overlay(c, func() {
				ui.Column(c.Key("preview-about-backdrop")).Absolute().Left(0).Top(0).Size(uiPreviewWidth, uiPreviewHeight).Center().Background(ui.RGBA(15, 23, 42, 0.30)).Children(func() {
					ui.Column(c.Key("preview-about-card")).Size(480, 410).Radius(10).Background(c.Theme().Background).Border(1, c.Theme().Border).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.25)).Children(func() {
						a.aboutView(c)
					})
				})
			})
		case "commands":
			ui.Overlay(c, func() {
				ui.Column(c.Key("preview-cmd-backdrop")).Absolute().Left(0).Top(0).Size(uiPreviewWidth, uiPreviewHeight).Center().Background(ui.RGBA(15, 23, 42, 0.28)).Children(func() {
					ui.Column(c.Key("preview-cmd-card")).Size(560, 380).Radius(10).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.25)).Children(func() {
						a.cmdView(c)
					})
				})
			})
		case "panel":
			ui.Overlay(c, func() {
				ui.Column(c.Key("preview-panel-backdrop")).Absolute().Left(0).Top(0).Size(uiPreviewWidth, uiPreviewHeight).Center().Background(ui.RGBA(15, 23, 42, 0.28)).Children(func() {
					ui.Column(c.Key("preview-panel-card")).Size(560, 440).Radius(10).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.25)).Children(func() {
						a.panelView(c)
					})
				})
			})
		case "migrate":
			ui.Overlay(c, func() {
				ui.Column(c.Key("preview-migrate-backdrop")).Absolute().Left(0).Top(0).Size(uiPreviewWidth, uiPreviewHeight).Center().Background(ui.RGBA(15, 23, 42, 0.30)).Children(func() {
					ui.Column(c.Key("preview-migrate-card")).Size(600, 480).Radius(10).Background(c.Theme().Background).Border(1, c.Theme().Border).Shadow(0, 14, 38, 0, ui.RGBA(0, 0, 0, 0.26)).Children(func() {
						a.migrateView(c)
					})
				})
			})
		}
	}, &rec.caption)
	mainTT := ui.NewTester(mainView, uiPreviewWidth, uiPreviewHeight)

	settingsView := withPreviewCaption(func(c *ui.Context) {
		a.settingsView(c)
		if showWizard {
			ui.Overlay(c, func() {
				ui.Column(c.Key("preview-wizard-backdrop")).Absolute().Left(0).Top(0).Size(uiPreviewWidth, uiPreviewHeight).Center().Background(ui.RGBA(15, 23, 42, 0.34)).Children(func() {
					ui.Column(c.Key("preview-wizard-card")).Size(560, 540).Radius(10).Background(c.Theme().Background).Border(1, c.Theme().Border).Shadow(0, 14, 38, 0, ui.RGBA(0, 0, 0, 0.26)).Children(func() {
						a.captureInstallWizardView(c)
					})
				})
			})
		}
	}, &rec.caption)
	settingsTT := ui.NewTester(settingsView, uiPreviewWidth, uiPreviewHeight)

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
				trTT := ui.NewTester(withPreviewCaption(trReader.view, &rec.caption), uiPreviewWidth, uiPreviewHeight)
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
				showWizard = false
			case "about":
				tt = mainTT
				mainOverlay = "about"
			case "commands":
				tt = mainTT
				mainOverlay = "commands"
				a.cmdQuery = ""
				a.cmdSel = 0
				a.inputFocused = false
				a.cmdList.Selected = nil
			case "panel":
				tt = mainTT
				mainOverlay = "panel"
				a.query = ""
				a.hits = nil
				a.hitSel = -1
				a.inputFocused = false
			case "migrate":
				tt = mainTT
				mainOverlay = "migrate"
				a.mig.step = migStepPreview
				a.mig.online = false
				a.mig.sel = filepath.Join(previewHome, "Zotero")
				a.mig.probing = false
				a.mig.probeErr = ""
				a.mig.probe = importer.Summary{
					Items:       128,
					Attachments: 64,
					Notes:       23,
					Annotations: 89,
					Collections: 12,
					StorageSize: 2576980377,
				}
				a.mig.targetDir = ""
				a.mig.targetNote = ""
				a.mig.targetErr = ""
				customMigDir := filepath.Join(previewHome, "Documents", "Gotero")
				if err := os.MkdirAll(customMigDir, 0o755); err != nil {
					t.Fatal(err)
				}
				a.mig.pickTargetDir = func() (string, error) { return customMigDir, nil }
			default:
				tt = mainTT
				mainOverlay = ""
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
					mainOverlay = ""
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
						r.chooseTheme(st.Theme, dark)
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
					showWizard = true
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
					showWizard = false
					settingsTT.Frame()
					lastRaw = rec.captureFrame(settingsTT)
				case "prepare_datadir_pick":
					a.set.saveDataDir = func(string) error { return nil }
					a.set.markDataDir = func(string) error { return nil }
					a.set.cancelDataDir = func() error { return nil }
					a.set.relaunchApp = func() {}
					switch strings.ToLower(strings.TrimSpace(st.Target)) {
					case "nested":
						nested := filepath.Join(a.dir, "nested-sub")
						a.set.pickDataDir = func() (string, error) { return nested, nil }
					case "root":
						root := string(filepath.Separator)
						a.set.pickDataDir = func() (string, error) { return root, nil }
					case "nonempty":
						nonempty := filepath.Join(previewHome, "Downloads")
						if err := os.MkdirAll(nonempty, 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(nonempty, "notes.txt"), []byte("user file"), 0o644); err != nil {
							t.Fatal(err)
						}
						a.set.pickDataDir = func() (string, error) { return nonempty, nil }
					case "existing_library":
						libDir := filepath.Join(previewHome, "Documents", "Gotero-Archive")
						if err := os.MkdirAll(libDir, 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(libDir, "gotero.db"), []byte("SQLite format 3\x00"), 0o644); err != nil {
							t.Fatal(err)
						}
						a.set.pickDataDir = func() (string, error) { return libDir, nil }
					case "env_fixed":
						a.dirFixed = true
						a.set.dataDirPending = ""
						a.set.dataDirMsg = ""
					case "env_clear":
						a.dirFixed = false
					default:
						a.dirFixed = false
						picked := filepath.Join(previewHome, "Documents", "Gotero")
						if err := os.MkdirAll(picked, 0o755); err != nil {
							t.Fatal(err)
						}
						a.set.pickDataDir = func() (string, error) { return picked, nil }
						a.set.dataDirPending = ""
						a.set.dataDirMsg = ""
					}
					settingsTT.Frame()
					lastRaw = rec.captureFrame(settingsTT)
				case "prepare_migrate_target":
					switch strings.ToLower(strings.TrimSpace(st.Target)) {
					case "nonempty":
						nonempty := filepath.Join(previewHome, "Downloads")
						if err := os.MkdirAll(nonempty, 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(nonempty, "report.pdf"), []byte("pdf"), 0o644); err != nil {
							t.Fatal(err)
						}
						a.mig.pickTargetDir = func() (string, error) { return nonempty, nil }
					case "existing_library":
						libDir := filepath.Join(previewHome, "Documents", "Gotero-Archive")
						if err := os.MkdirAll(libDir, 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(libDir, "gotero.db"), []byte("SQLite format 3\x00"), 0o644); err != nil {
							t.Fatal(err)
						}
						a.mig.pickTargetDir = func() (string, error) { return libDir, nil }
					case "online":
						a.mig.step = migStepSource
						a.mig.online = true
						a.mig.withFiles = true
						a.mig.apiKey = ""
						a.mig.onlineErr = ""
						a.mig.targetDir = ""
						a.mig.targetNote = ""
						a.mig.targetErr = ""
						onlineDir := filepath.Join(previewHome, "Documents", "Gotero-Online")
						if err := os.MkdirAll(onlineDir, 0o755); err != nil {
							t.Fatal(err)
						}
						a.mig.pickTargetDir = func() (string, error) { return onlineDir, nil }
					default:
						emptyDir := filepath.Join(previewHome, "Documents", "Gotero")
						if err := os.MkdirAll(emptyDir, 0o755); err != nil {
							t.Fatal(err)
						}
						a.mig.pickTargetDir = func() (string, error) { return emptyDir, nil }
					}
					mainTT.Frame()
					lastRaw = rec.captureFrame(mainTT)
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
