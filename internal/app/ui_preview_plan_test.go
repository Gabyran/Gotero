package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/extbundle"
	"gotero/internal/i18n"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/webcapture"
)

type uiPreviewPlan struct {
	UIChange *bool                `json:"ui_change,omitempty"`
	Title    string               `json:"title,omitempty"`
	Director string               `json:"director,omitempty"`
	Summary  string               `json:"summary,omitempty"`
	Mismatch string               `json:"mismatch,omitempty"`
	Unseen   string               `json:"unseen,omitempty"`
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
	Op       string  `json:"op"`
	Target   string  `json:"target,omitempty"`
	Text     string  `json:"text,omitempty"`
	Name     string  `json:"name,omitempty"`
	Caption  string  `json:"caption,omitempty"`
	Key      string  `json:"key,omitempty"`
	Frames   int     `json:"frames,omitempty"`
	MS       int     `json:"ms,omitempty"`
	Steps    int     `json:"steps,omitempty"`
	DX       float32 `json:"dx,omitempty"`
	DY       float32 `json:"dy,omitempty"`
	Dark     bool    `json:"dark,omitempty"`
	Locale   string  `json:"locale,omitempty"`
	Pane     string  `json:"pane,omitempty"`
	Theme    string  `json:"theme,omitempty"`
	Page     int     `json:"page,omitempty"`
	Optional bool    `json:"optional,omitempty"`
}

// UnmarshalJSON reads the step the director wrote: it sometimes nests an
// actions array under a step, or quotes a number, and one such field used
// to abort the whole recording before a single frame was taken.
func (st *uiPreviewPlanStep) UnmarshalJSON(b []byte) error {
	type stepAlias uiPreviewPlanStep
	var aux struct {
		stepAlias
		Steps  json.RawMessage `json:"steps,omitempty"`
		Frames json.RawMessage `json:"frames,omitempty"`
		MS     json.RawMessage `json:"ms,omitempty"`
		Page   json.RawMessage `json:"page,omitempty"`
	}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*st = uiPreviewPlanStep(aux.stepAlias)
	st.Steps = previewStepInt(aux.Steps)
	st.Frames = previewStepInt(aux.Frames)
	st.MS = previewStepInt(aux.MS)
	st.Page = previewStepInt(aux.Page)
	return nil
}

func previewStepInt(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0
	}
	return v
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

func previewKeyFromName(name string) (ui.Key, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "escape", "esc":
		return ui.KeyEscape, true
	case "enter", "return":
		return ui.KeyEnter, true
	case "tab":
		return ui.KeyTab, true
	case "space", " ":
		return ui.KeySpace, true
	case "backspace":
		return ui.KeyBackspace, true
	case "delete", "del":
		return ui.KeyDelete, true
	case "up", "arrowup":
		return ui.KeyUp, true
	case "down", "arrowdown":
		return ui.KeyDown, true
	case "left", "arrowleft":
		return ui.KeyLeft, true
	case "right", "arrowright":
		return ui.KeyRight, true
	case "pageup":
		return ui.KeyPageUp, true
	case "pagedown":
		return ui.KeyPageDown, true
	case "home":
		return ui.KeyHome, true
	case "end":
		return ui.KeyEnd, true
	default:
		return ui.KeyUnknown, false
	}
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

func findPreviewTargetCenter(tt *ui.Tester, target string) (float32, float32, bool) {
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RolePopUpButton, target); ok && info.Bounds.W > 0 && info.Bounds.H > 0 {
		return info.Bounds.X + info.Bounds.W/2, info.Bounds.Y + info.Bounds.H/2, true
	}
	if rect, ok := tt.Find(target); ok && rect.W > 0 && rect.H > 0 {
		return rect.X + rect.W/2, rect.Y + rect.H/2, true
	}
	if info, ok := tt.AccessNamed(target); ok && info.Bounds.W > 0 && info.Bounds.H > 0 {
		return info.Bounds.X + info.Bounds.W/2, info.Bounds.Y + info.Bounds.H/2, true
	}
	return 0, 0, false
}

func writePreviewFailureReport(path string, rep previewFailureReport) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func runUIPreviewPlan(t *testing.T, outDir, planPath string) {
	t.Helper()
	defer i18n.SetLocale(i18n.DefaultLocale)

	failReportPath := strings.TrimSpace(os.Getenv("GOTERO_PREVIEW_FAIL_REPORT"))
	allowPartial := strings.TrimSpace(os.Getenv("GOTERO_PREVIEW_ALLOW_PARTIAL")) == "1"
	if failReportPath != "" {
		_ = os.Remove(failReportPath)
	}

	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("read preview plan %s: %v", planPath, err)
	}
	var plan uiPreviewPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("parse preview plan %s: %v", planPath, err)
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
	rec.summary = plan.Summary
	rec.mismatch = plan.Mismatch
	rec.unseen = plan.Unseen

	if (plan.UIChange != nil && !*plan.UIChange) || len(plan.Scenes) == 0 {
		rec.skipped = "no visible UI change found in the diff"
		rec.writeManifest()
		return
	}

	sb := newPreviewSandbox(t, rec.caption)
	rec.sandboxHome = sb.home
	a := sb.app
	attID := sb.attID
	mainTT := sb.mainTT
	settingsTT := sb.settingsTT
	lastPairCode := ""
	currentLocale := "zh-CN"

	for sceneIdx, sc := range plan.Scenes {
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
				rec.hold(trTT, 16)
				_, clean := rec.captureCleanShot(trTT, sc.ID, sc.Description)
				rec.hold(trTT, 12)
				return clean
			})
			continue
		}

		rec.scene(sc.Scope, sc.ID, sc.Name, sc.Description, sc.Still, func() []byte {
			if sc.Locale != "" {
				if err := a.setUILanguage(sc.Locale); err != nil {
					t.Fatalf("scene %s set locale %q: %v", sc.ID, sc.Locale, err)
				}
				currentLocale = sc.Locale
			}
			if sc.Dark != nil {
				sb.setDark(*sc.Dark)
			}

			var tt *ui.Tester
			viewName := strings.ToLower(strings.TrimSpace(sc.View))
			paneName := strings.ToLower(strings.TrimSpace(sc.Pane))
			switch viewName {
			case "settings":
				tt = settingsTT
				if paneName != "" {
					sb.selectSettingsPane(paneName)
				}
				sb.showWizard.Set(false)
			case "about":
				tt = mainTT
				sb.mainOverlay.Set("about")
			case "commands":
				tt = mainTT
				sb.mainOverlay.Set("commands")
				a.sig().cmdQuery.Set("")
				a.cmdSel = 0
				a.inputFocused = false
				a.sv().cmdKey.Set("")
			case "panel":
				tt = mainTT
				sb.mainOverlay.Set("panel")
				a.sig().query.Set("")
				a.hits = nil
				a.sv().hits.Set(nil)
				a.hitSel = -1
				a.inputFocused = false
			case "migrate":
				tt = mainTT
				sb.mainOverlay.Set("migrate")
				sb.resetMigratePreview(false)
			default:
				tt = mainTT
				sb.mainOverlay.Set("")
				viewName = "main"
			}

			tt.SetDark(sb.darkMode)
			settlePreviewAnimations(tt)
			rec.assertSanity(tt, fmt.Sprintf("scene:%s:start", sc.ID))

			handleStepError := func(stepIdx int, st uiPreviewPlanStep, msg string) bool {
				live := extractTesterOutline(tt, viewName, paneName, currentLocale)
				fullErr := fmt.Sprintf("scene %s (step %d %s): %s", sc.ID, stepIdx+1, st.Op, msg)
				if allowPartial {
					rec.errors = append(rec.errors, fullErr)
					return true
				}
				if failReportPath != "" {
					_ = writePreviewFailureReport(failReportPath, previewFailureReport{
						SceneIndex:      sceneIdx,
						SceneID:         sc.ID,
						SceneTitle:      sc.Name,
						StepIndex:       stepIdx,
						Step:            st,
						Error:           msg,
						LiveOutline:     live,
						CompletedScenes: len(rec.scenes),
					})
				}
				t.Fatalf("%s", fullErr)
				return false
			}

			var lastRaw []byte
			for stepIdx, st := range sc.Steps {
				sb.syncDark()
				if st.Caption != "" && st.Op != "shot" && st.Op != "caption" {
					rec.setCaption(st.Caption)
				}
				switch st.Op {
				case "hold":
					n := st.Frames
					if n <= 0 {
						n = 14
					}
					lastRaw = rec.hold(tt, n)
				case "wait":
					n := st.Frames
					if n <= 0 {
						ms := st.MS
						if ms <= 0 {
							ms = 500
						}
						n = max(4, int(math.Round(float64(ms)*float64(uiPreviewFPS)/1000.0)))
					}
					if n > 90 {
						n = 90
					}
					lastRaw = rec.hold(tt, n)
				case "settle":
					settlePreviewAnimations(tt)
					lastRaw = rec.captureFrame(tt)
				case "caption":
					rec.setCaption(st.Text)
					lastRaw = rec.captureFrame(tt)
				case "shot":
					shotName := st.Name
					if strings.TrimSpace(shotName) == "" {
						shotName = fmt.Sprintf("%s-%d", sc.ID, stepIdx+1)
					}
					shotCaption := st.Caption
					if strings.TrimSpace(shotCaption) == "" {
						shotCaption = st.Text
					}
					if strings.TrimSpace(shotCaption) == "" {
						shotCaption = sc.Name
					}
					_, clean := rec.captureCleanShot(tt, shotName, shotCaption)
					lastRaw = clean
				case "hover":
					steps := st.Steps
					if steps <= 0 {
						steps = 12
					}
					cx, cy, ok := findPreviewTargetCenter(tt, st.Target)
					if !ok {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, fmt.Sprintf("hover target %q not found", st.Target)) {
							break
						}
					}
					rec.glideTo(tt, cx, cy, steps)
					settlePreviewAnimations(tt)
					lastRaw = rec.hold(tt, 8)
				case "click":
					steps := st.Steps
					if steps <= 0 {
						steps = 12
					}
					cx, cy, ok := findPreviewTargetCenter(tt, st.Target)
					if !ok {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, fmt.Sprintf("click target %q not found", st.Target)) {
							break
						}
					}
					if _, found := tt.Find(st.Target); found {
						rec.glideAndClick(tt, st.Target, steps)
					} else {
						rec.glideAndClickAt(tt, cx, cy, steps)
					}
					settlePreviewAnimations(tt)
					rec.assertSanity(tt, fmt.Sprintf("scene:%s:click:%s", sc.ID, st.Target))
					lastRaw = rec.captureFrame(tt)
				case "type":
					if st.Target != "" {
						if cx, cy, ok := findPreviewTargetCenter(tt, st.Target); ok {
							rec.glideAndClickAt(tt, cx, cy, 10)
						}
					}
					tt.Type(st.Text)
					settlePreviewAnimations(tt)
					rec.assertSanity(tt, fmt.Sprintf("scene:%s:type", sc.ID))
					lastRaw = rec.captureFrame(tt)
				case "press":
					k, ok := previewKeyFromName(st.Key)
					if !ok {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, fmt.Sprintf("unsupported key %q", st.Key)) {
							break
						}
					}
					tt.Key(0, k)
					settlePreviewAnimations(tt)
					lastRaw = rec.captureFrame(tt)
				case "scroll":
					cx, cy := float32(uiPreviewWidth)/2, float32(uiPreviewHeight)/2
					if st.Target != "" {
						if tx, ty, ok := findPreviewTargetCenter(tt, st.Target); ok {
							cx, cy = tx, ty
							rec.glideTo(tt, cx, cy, 8)
						}
					}
					dy := st.DY
					if dy == 0 && st.DX == 0 {
						dy = 240
					}
					const scrollSlices = 6
					for i := 0; i < scrollSlices; i++ {
						tt.Wheel(ui.Point{X: cx, Y: cy}, st.DX/scrollSlices, dy/scrollSlices, false, 0)
						lastRaw = rec.captureFrame(tt)
					}
					settlePreviewAnimations(tt)
				case "set_dark":
					sb.setDark(st.Dark)
					settlePreviewAnimations(tt)
					lastRaw = rec.captureFrame(tt)
				case "set_locale":
					if err := a.setUILanguage(st.Locale); err != nil {
						if handleStepError(stepIdx, st, fmt.Sprintf("set_locale %q: %v", st.Locale, err)) {
							break
						}
					}
					currentLocale = st.Locale
					settlePreviewAnimations(tt)
					rec.assertSanity(tt, fmt.Sprintf("scene:%s:locale:%s", sc.ID, st.Locale))
					lastRaw = rec.captureFrame(tt)
				case "set_pane":
					paneName = strings.ToLower(strings.TrimSpace(st.Pane))
					sb.selectSettingsPane(paneName)
					settlePreviewAnimations(tt)
					rec.assertSanity(tt, fmt.Sprintf("scene:%s:pane:%s", sc.ID, paneName))
					lastRaw = rec.captureFrame(tt)
				case "assert_text":
					settlePreviewAnimations(tt)
					if !tt.HasText(st.Text) {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, fmt.Sprintf("assert_text %q failed", st.Text)) {
							break
						}
					}
				case "open_reader":
					sb.mainOverlay.Set("")
					a.openTab(attID)
					if !waitActivePage(mainTT, a, 20*time.Second) {
						if handleStepError(stepIdx, st, fmt.Sprintf("reader page did not render, status=%q", a.status)) {
							break
						}
					}
					if r := a.activeReader(); r != nil {
						waitPreviewReaderPage(t, r, mainTT, 0)
					}
					lastRaw = rec.captureFrame(mainTT)
				case "reader_theme":
					if r := a.activeReader(); r != nil {
						dark := st.Theme == "dark"
						sb.setDark(dark)
						r.do(func() { r.chooseTheme(st.Theme, dark) })()
						waitPreviewReaderPage(t, r, mainTT, r.currentPage())
						lastRaw = rec.captureFrame(mainTT)
					}
				case "reader_page":
					if r := a.activeReader(); r != nil {
						r.jumpTo(st.Page)
						r.moved()
						waitPreviewReaderPage(t, r, mainTT, st.Page)
						lastRaw = rec.captureFrame(mainTT)
					}
				case "close_reader":
					a.closeAllTabs()
					sb.setDark(false)
					settlePreviewAnimations(mainTT)
					lastRaw = rec.captureFrame(mainTT)
				case "open_capture_wizard":
					sb.showWizard.Set(true)
					settlePreviewAnimations(settingsTT)
					lastRaw = rec.captureFrame(settingsTT)
				case "trigger_capture_pairing":
					baseURL := "http://" + a.captureServer().Addr()
					_, lastPairCode = startPairingHTTP(t, baseURL, "Gotero 抓取", "Chrome")
					drainAppUIQueue(a)
					settlePreviewAnimations(settingsTT)
					if !settingsTT.HasText(lastPairCode) {
						if handleStepError(stepIdx, st, fmt.Sprintf("pairing code %q missing", lastPairCode)) {
							break
						}
					}
					lastRaw = rec.captureFrame(settingsTT)
				case "approve_capture_pairing":
					if codeRect, ok := settingsTT.Find(lastPairCode); ok {
						rec.glideAndClickAt(settingsTT, 360+560-86, codeRect.Y+codeRect.H/2, 14)
					} else {
						rec.glideAndClick(settingsTT, "允许连接", 14)
					}
					settlePreviewAnimations(settingsTT)
					lastRaw = rec.captureFrame(settingsTT)
				case "close_capture_wizard":
					sb.showWizard.Set(false)
					settlePreviewAnimations(settingsTT)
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
						a.set.pickDataDir = func() (string, error) { return sb.downloadsDir, nil }
					case "existing_library":
						a.set.pickDataDir = func() (string, error) { return sb.archiveLibDir, nil }
					case "env_fixed":
						a.dirFixed = true
						a.set.dataDirPending = ""
						a.set.dataDirMsg = ""
						a.syncDataDirSignals()
					case "env_clear":
						a.dirFixed = false
					default:
						a.dirFixed = false
						a.set.pickDataDir = func() (string, error) { return sb.docsGoteroDir, nil }
						a.set.dataDirPending = ""
						a.set.dataDirMsg = ""
						a.syncDataDirSignals()
					}
					settlePreviewAnimations(settingsTT)
					rec.assertSanity(settingsTT, fmt.Sprintf("scene:%s:datadir:%s", sc.ID, st.Target))
					lastRaw = rec.captureFrame(settingsTT)
				case "prepare_migrate_target":
					switch strings.ToLower(strings.TrimSpace(st.Target)) {
					case "nonempty":
						a.mig.pickTargetDir = func() (string, error) { return sb.downloadsDir, nil }
					case "existing_library":
						a.mig.pickTargetDir = func() (string, error) { return sb.archiveLibDir, nil }
					case "online":
						sb.resetMigratePreview(true)
					default:
						a.mig.pickTargetDir = func() (string, error) { return sb.docsGoteroDir, nil }
					}
					settlePreviewAnimations(mainTT)
					rec.assertSanity(mainTT, fmt.Sprintf("scene:%s:migrate:%s", sc.ID, st.Target))
					lastRaw = rec.captureFrame(mainTT)
				default:
					if handleStepError(stepIdx, st, fmt.Sprintf("unsupported preview op %q", st.Op)) {
						break
					}
				}
			}

			if len(lastRaw) == 0 {
				lastRaw = rec.hold(tt, 14)
			}
			rec.assertSanity(tt, fmt.Sprintf("scene:%s:end", sc.ID))
			// Always ensure a crisp cursor/caption-free still when no explicit shot step ran.
			if len(rec.activeShots) == 0 {
				lastRaw = rec.encodeCleanImage(tt)
			}
			return lastRaw
		})
	}

	rec.writeManifest()
}

func TestUIPreviewPlanShotAndPartialError(t *testing.T) {
	outDir := t.TempDir()
	planPath := filepath.Join(outDir, "plan.json")
	plan := uiPreviewPlan{
		Title:    "Shot & Partial Test",
		Director: "test-director",
		Summary:  "验证独立 clean shot 截图与部分容错报告",
		Mismatch: "",
		Unseen:   "真实磁盘 I/O 未执行",
		Scopes:   []string{"library"},
		Scenes: []uiPreviewPlanScene{
			{
				ID:          "library-clean-shot",
				Scope:       "library",
				Name:        "主文库干净截图",
				Description: "点击文献条目并抓取隐藏指针与字幕条的干净截图",
				Still:       "01-library-clean-shot.png",
				View:        "main",
				Locale:      "zh-CN",
				Steps: []uiPreviewPlanStep{
					{Op: "hold", Frames: 4},
					{Op: "click", Target: "Attention Is All You Need", Steps: 4},
					{Op: "assert_text", Text: "Vaswani"},
					{Op: "shot", Name: "library-selected", Caption: "选中 Attention 论文后的详情页"},
					{Op: "assert_text", Text: "THIS_TEXT_DOES_NOT_EXIST_FOR_PARTIAL_TEST"},
				},
			},
		},
	}
	raw, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GOTERO_PREVIEW_ALLOW_PARTIAL", "1")
	runUIPreviewPlan(t, outDir, planPath)

	mRaw, err := os.ReadFile(filepath.Join(outDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m uiPreviewManifest
	if err := json.Unmarshal(mRaw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Summary != plan.Summary || m.Unseen != plan.Unseen {
		t.Fatalf("manifest transparency fields mismatch: %+v", m)
	}
	if len(m.Scenes) != 1 || len(m.Scenes[0].Shots) != 1 {
		t.Fatalf("expected 1 scene with 1 clean shot, got %+v", m.Scenes)
	}
	if m.Scenes[0].Shots[0].Caption != "选中 Attention 论文后的详情页" {
		t.Fatalf("unexpected shot caption: %+v", m.Scenes[0].Shots[0])
	}
	shotPath := filepath.Join(outDir, filepath.FromSlash(m.Scenes[0].Shots[0].File))
	if _, err := os.Stat(shotPath); err != nil {
		t.Fatalf("clean shot file missing: %v", err)
	}
	if len(m.Errors) != 1 || !strings.Contains(m.Errors[0], "THIS_TEXT_DOES_NOT_EXIST_FOR_PARTIAL_TEST") {
		t.Fatalf("expected partial error recorded in manifest.errors, got %v", m.Errors)
	}
}

func TestPreviewSandboxAppearanceSchemeClickKeepsRecording(t *testing.T) {
	sb := newPreviewSandbox(t, ui.NewSignal(""))
	sb.selectSettingsPane("appearance")
	sb.settingsTT.Frame()
	if _, ok := sb.settingsTT.Find("深色"); !ok {
		t.Fatalf("appearance pane missing 深色: %v", sb.settingsTT.Texts())
	}
	if err := sb.settingsTT.Click("深色"); err != nil {
		t.Fatal(err)
	}
	if got := sb.app.st.Pref(prefColorScheme, ""); got != "dark" {
		t.Fatalf("color scheme pref = %q, want dark", got)
	}
	if !sb.darkMode {
		t.Fatal("dark scheme click not tracked for the recorder")
	}
	sb.syncDark()
	if !sb.darkApplied {
		t.Fatal("dark scheme not applied to the testers")
	}
	if err := sb.settingsTT.Click("浅色"); err != nil {
		t.Fatal(err)
	}
	if got := sb.app.st.Pref(prefColorScheme, ""); got != "light" {
		t.Fatalf("color scheme pref = %q, want light", got)
	}
	sb.syncDark()
	if sb.darkApplied {
		t.Fatal("light scheme not applied to the testers")
	}
}

func TestUIPreviewPlanToleratesDirectorStepShape(t *testing.T) {
	raw := `{
	  "scenes": [{
	    "id": "appearance-dark-scheme-switch",
	    "name": "外观切深色",
	    "view": "settings",
	    "pane": "appearance",
	    "steps": [
	      {"op": "set_pane", "pane": "appearance"},
	      {"op": "click", "target": "深色", "steps": [{"op": "settle"}]},
	      {"op": "hold", "frames": "18"},
	      {"op": "shot", "name": "appearance-dark-applied"}
	    ]
	  }]
	}`
	var plan uiPreviewPlan
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		t.Fatalf("parse director plan: %v", err)
	}
	if len(plan.Scenes) != 1 || len(plan.Scenes[0].Steps) != 4 {
		t.Fatalf("scenes/steps = %d/%d", len(plan.Scenes), len(plan.Scenes[0].Steps))
	}
	steps := plan.Scenes[0].Steps
	if steps[1].Op != "click" || steps[1].Target != "深色" || steps[1].Steps != 0 {
		t.Fatalf("click step = %+v", steps[1])
	}
	if steps[2].Op != "hold" || steps[2].Frames != 0 {
		t.Fatalf("hold step = %+v", steps[2])
	}
}
