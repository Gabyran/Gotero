package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/extbundle"
	"gotero/internal/i18n"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/webcapture"
)

func remountPreviewSettingsPane(a *App, tt *ui.Tester) {
	cur := a.set.pane
	other := paneSync
	if cur == other {
		other = paneGeneral
	}
	a.selectSettingsEntry(settingsNavEntry{pane: other})
	tt.Frame()
	a.selectSettingsEntry(settingsNavEntry{pane: cur})
	tt.Frame()
}

func previewStepActs(st uiPreviewPlanStep) bool {
	if st.Optional {
		return false
	}
	switch st.Op {
	case "click", "drag", "menu", "type", "press", "reader_select", "reader_click_text":
		return true
	}
	return false
}

func previewScreenSum(tt *ui.Tester) [sha256.Size]byte {
	tt.Frame()
	img := tt.Image()
	if img == nil {
		return [sha256.Size]byte{}
	}
	return sha256.Sum256(img.Pix)
}

func previewDrawnMenuItems(tt *ui.Tester) []ui.AccessInfo {
	var out []ui.AccessInfo
	for _, n := range tt.AccessAll() {
		switch n.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			out = append(out, n)
		}
	}
	return out
}

func previewOpenMenu(tt *ui.Tester) []string {
	if items := tt.Menu(); len(items) > 0 {
		return items
	}
	var out []string
	for _, n := range previewDrawnMenuItems(tt) {
		out = append(out, n.Name)
	}
	return out
}

func (r *uiPreviewRecorder) chooseMenuItem(tt *ui.Tester, path ...string) error {
	if len(tt.Menu()) > 0 {
		return tt.ChooseMenuItem(path...)
	}
	for _, label := range path {
		items := previewDrawnMenuItems(tt)
		i := slices.IndexFunc(items, func(n ui.AccessInfo) bool { return n.Name == label })
		if i < 0 {
			return fmt.Errorf("no menu item %q", label)
		}
		if items[i].Disabled {
			return fmt.Errorf("menu item %q is disabled", label)
		}
		at := rectMid(items[i].Bounds)
		r.glideAndPressAt(tt, at.X, at.Y, "", false)
	}
	return nil
}

func previewStepNoEffect(tt *ui.Tester, st uiPreviewPlanStep, before [sha256.Size]byte) string {
	if strings.EqualFold(st.Button, "right") {
		if len(previewOpenMenu(tt)) == 0 {
			return "the right-click opened no context menu here"
		}
		return ""
	}
	settlePreviewAnimations(tt)
	if previewScreenSum(tt) != before {
		return ""
	}
	return "nothing on screen changed after this step: it had no effect in the state the app is in (wrong spot, a panel that is not open, or nothing selected). Bring the app to the right state first, or mark the step optional if no visible change is expected"
}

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
	Op       string   `json:"op"`
	Target   string   `json:"target,omitempty"`
	Text     string   `json:"text,omitempty"`
	Name     string   `json:"name,omitempty"`
	Caption  string   `json:"caption,omitempty"`
	Key      string   `json:"key,omitempty"`
	Frames   int      `json:"frames,omitempty"`
	MS       int      `json:"ms,omitempty"`
	Steps    int      `json:"steps,omitempty"`
	DX       float32  `json:"dx,omitempty"`
	DY       float32  `json:"dy,omitempty"`
	Dark     bool     `json:"dark,omitempty"`
	Locale   string   `json:"locale,omitempty"`
	Pane     string   `json:"pane,omitempty"`
	Theme    string   `json:"theme,omitempty"`
	Page     int      `json:"page,omitempty"`
	Optional bool     `json:"optional,omitempty"`
	X        float32  `json:"x,omitempty"`
	Y        float32  `json:"y,omitempty"`
	ToX      float32  `json:"to_x,omitempty"`
	ToY      float32  `json:"to_y,omitempty"`
	ToTarget string   `json:"to_target,omitempty"`
	Within   string   `json:"within,omitempty"`
	Button   string   `json:"button,omitempty"`
	Double   bool     `json:"double,omitempty"`
	Mods     string   `json:"mods,omitempty"`
	Path     []string `json:"path,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Color    string   `json:"color,omitempty"`
	Comment  string   `json:"comment,omitempty"`
}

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

var previewLetterKeys = [26]ui.Key{
	ui.KeyA, ui.KeyB, ui.KeyC, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyG, ui.KeyH, ui.KeyI, ui.KeyJ, ui.KeyK, ui.KeyL, ui.KeyM,
	ui.KeyN, ui.KeyO, ui.KeyP, ui.KeyQ, ui.KeyR, ui.KeyS, ui.KeyT, ui.KeyU, ui.KeyV, ui.KeyW, ui.KeyX, ui.KeyY, ui.KeyZ,
}

var previewDigitKeys = [10]ui.Key{
	ui.Key0, ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9,
}

func previewKeyFromName(name string) (ui.Key, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	if name == " " {
		return ui.KeySpace, true
	}
	if len(n) == 1 {
		switch c := n[0]; {
		case c >= 'a' && c <= 'z':
			return previewLetterKeys[c-'a'], true
		case c >= '0' && c <= '9':
			return previewDigitKeys[c-'0'], true
		}
	}
	switch n {
	case "escape", "esc":
		return ui.KeyEscape, true
	case "enter", "return":
		return ui.KeyEnter, true
	case "tab":
		return ui.KeyTab, true
	case "space":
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
	case "-", "minus":
		return ui.KeyMinus, true
	case "=", "equal", "plus":
		return ui.KeyEqual, true
	case ",", "comma":
		return ui.KeyComma, true
	case ".", "period":
		return ui.KeyPeriod, true
	case "/", "slash":
		return ui.KeySlash, true
	default:
		return ui.KeyUnknown, false
	}
}

func previewChordFromName(name string) (ui.Modifiers, ui.Key, bool) {
	raw := strings.TrimSpace(name)
	if raw == "" {
		return 0, ui.KeyUnknown, false
	}
	if raw == "+" {
		return 0, ui.KeyEqual, true
	}
	parts := strings.Split(raw, "+")
	if name == " " {
		parts = []string{" "}
	}
	mods, ok := previewModifiers(parts[:len(parts)-1])
	if !ok {
		return 0, ui.KeyUnknown, false
	}
	k, ok := previewKeyFromName(parts[len(parts)-1])
	return mods, k, ok
}

func previewModifiers(names []string) (ui.Modifiers, bool) {
	var mods ui.Modifiers
	for _, m := range names {
		switch strings.ToLower(strings.TrimSpace(m)) {
		case "mod", "cmd", "command", "meta", "primary":
			mods |= ui.Cmd
		case "ctrl", "control":
			mods |= ui.Ctrl
		case "shift":
			mods |= ui.Shift
		case "alt", "option", "opt":
			mods |= ui.Alt
		default:
			return 0, false
		}
	}
	return mods, true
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
	a.openURL = func(string) error { return nil }
	a.openPath = func(string) error { return nil }
	a.imp.reveal = func(string) {}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return nil, nil }
	a.imp.saveDlg = func(mygo.SaveDialogOptions) (string, error) { return "", nil }
	return a.stopCaptureServer
}

func findPreviewTargetCenter(tt *ui.Tester, target string) (float32, float32, bool) {
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RolePopUpButton, target); ok && info.Bounds.W > 0 && info.Bounds.H > 0 {
		return info.Bounds.X + info.Bounds.W/2, info.Bounds.Y + info.Bounds.H/2, true
	}
	if info, ok := tt.AccessByRole(ui.RoleTextField, target); ok && !info.Offscreen && info.Bounds.W > 0 && info.Bounds.H > 0 {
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

func findPreviewTargetIn(tt *ui.Tester, target, within string) (float32, float32, bool) {
	tt.Frame()
	all := tt.AccessAll()
	for _, box := range all {
		if box.Name != within || box.Bounds.W <= 0 || box.Bounds.H <= 0 {
			continue
		}
		for _, n := range all {
			if n.Name != target || n.Offscreen || n.Bounds.W <= 0 || n.Bounds.H <= 0 {
				continue
			}
			cx, cy := n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2
			if cx >= box.Bounds.X && cx < box.Bounds.X+box.Bounds.W && cy >= box.Bounds.Y && cy < box.Bounds.Y+box.Bounds.H &&
				(n.Bounds.W < box.Bounds.W || n.Bounds.H < box.Bounds.H) {
				return cx, cy, true
			}
		}
	}
	return 0, 0, false
}

func previewStepPoint(tt *ui.Tester, target, within string, x, y float32) (float32, float32, bool) {
	if strings.TrimSpace(target) != "" {
		if strings.TrimSpace(within) != "" {
			return findPreviewTargetIn(tt, target, within)
		}
		return findPreviewTargetCenter(tt, target)
	}
	if x > 0 || y > 0 {
		if x < 0 || y < 0 || x >= uiPreviewWidth || y >= uiPreviewHeight {
			return 0, 0, false
		}
		return x, y, true
	}
	return 0, 0, false
}

func previewStepWhere(target, within string, x, y float32) string {
	if strings.TrimSpace(target) != "" {
		if strings.TrimSpace(within) != "" {
			return fmt.Sprintf("%q within %q", target, within)
		}
		return fmt.Sprintf("%q", target)
	}
	return fmt.Sprintf("(%.0f,%.0f)", x, y)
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

func previewWaitReaderModeReady(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	if a == nil {
		return
	}
	drainV1UI(a)
	tab := a.tabs().cur
	if tab == nil {
		return
	}
	if tab.bi != nil && tab.bi.mode != biModePDF {
		d := tab.bi
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			d.mu.Lock()
			ready := d.ready || d.failed != ""
			d.mu.Unlock()
			if ready || d.flow != nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		drainV1UI(a)
		if d.mode == biModeDual {
			if d.flow == nil {
				d.ensureFlow()
			}
			if d.flow != nil {
				d.ensureJob()
			}
			if d.job != nil {
				for time.Now().Before(deadline) {
					p := d.job.Progress()
					if p.Waiting+p.Running == 0 && p.Done > 0 {
						break
					}
					time.Sleep(2 * time.Millisecond)
				}
			}
			drainV1UI(a)
		}
		return
	}
	if tab.r != nil {
		page := tab.r.currentPage()
		if tab.r.layout != nil && tab.r.bmps[tab.r.pageRequest(page).Key()] != nil {
			return
		}
		waitPreviewReaderPage(t, tab.r, tt, page)
	}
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
	rec.app = a
	rec.afterAct = func(tt *ui.Tester) {
		previewWaitReaderModeReady(t, a, tt)
		sb.syncBatchEdit()
	}
	attID := sb.attID
	mainTT := sb.mainTT
	settingsTT := sb.settingsTT
	lastPairCode := ""
	currentLocale := "zh-CN"

	for sceneIdx, sc := range plan.Scenes {
		sc := sc
		if sc.View == "reader_translate" {
			if currentLocale != "zh-CN" {
				if err := a.setUILanguage("zh-CN"); err != nil {
					t.Fatalf("scene %s reset locale: %v", sc.ID, err)
				}
				currentLocale = "zh-CN"
			}
			rec.interactive = true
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
			a.closeBatchEdit()
			sb.syncBatchEdit()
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
			case "reader":
				tt = mainTT
				sb.mainOverlay.Set("")
			default:
				tt = mainTT
				sb.mainOverlay.Set("")
				viewName = "main"
			}
			if tt == mainTT && viewName != "reader" && a.activeReader() != nil {
				a.closeAllTabs()
			}

			tt.SetDark(sb.darkMode)
			settlePreviewAnimations(tt)
			var readerErr error
			if viewName == "reader" {
				_, readerErr = previewOpenReader(t, a, mainTT, attID)
				settlePreviewAnimations(tt)
			}
			rec.assertSanity(tt, fmt.Sprintf("scene:%s:start", sc.ID))

			handleStepError := func(stepIdx int, st uiPreviewPlanStep, msg string) bool {
				live := previewAppendReaderOutline(extractTesterOutline(tt, viewName, paneName, currentLocale), a.activeReader())
				if items := previewOpenMenu(tt); len(items) > 0 {
					live.OutlineText += "\nContext menu open: " + strings.Join(items, " | ")
				}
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
			if readerErr != nil {
				handleStepError(0, uiPreviewPlanStep{Op: "open_reader"}, readerErr.Error())
			}
			needReader := func(stepIdx int, st uiPreviewPlanStep) *nativeReader {
				r := a.activeReader()
				if r == nil && !st.Optional {
					handleStepError(stepIdx, st, st.Op+" needs the PDF reader: use a scene with view \"reader\"")
				}
				return r
			}
			lastRaw = rec.hold(tt, previewSceneLeadFrames)
			for stepIdx, st := range sc.Steps {
				sb.syncDark()
				if st.Caption != "" && st.Op != "shot" && st.Op != "caption" {
					rec.setCaption(st.Caption)
				}
				acts := previewStepActs(st)
				var before [sha256.Size]byte
				if acts {
					before = previewScreenSum(tt)
				}
				errsBefore := len(rec.errors)
				switch st.Op {
				case "hold":
					n := st.Frames
					if n <= 0 {
						n = 14
					}
					lastRaw = rec.hold(tt, n)
				case "wait":
					previewWaitReaderModeReady(t, a, tt)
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
					previewWaitReaderModeReady(t, a, tt)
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
					rec.hold(tt, previewBeforeShotFrames)
					_, clean := rec.captureCleanShot(tt, shotName, shotCaption)
					lastRaw = clean
				case "hover":
					cx, cy, ok := previewStepPoint(tt, st.Target, st.Within, st.X, st.Y)
					if !ok {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, fmt.Sprintf("hover target %s not found", previewStepWhere(st.Target, st.Within, st.X, st.Y))) {
							break
						}
					}
					rec.glideTo(tt, cx, cy, 0)
					lastRaw = rec.hold(tt, previewHoverFrames)
				case "click":
					cx, cy, ok := previewStepPoint(tt, st.Target, st.Within, st.X, st.Y)
					if !ok {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, fmt.Sprintf("click target %s not found", previewStepWhere(st.Target, st.Within, st.X, st.Y))) {
							break
						}
					}
					var mods ui.Modifiers
					if st.Mods != "" {
						held, ok := previewModifiers(strings.Split(st.Mods, "+"))
						if !ok {
							if handleStepError(stepIdx, st, fmt.Sprintf("unsupported modifiers %q", st.Mods)) {
								break
							}
						}
						mods = held
					}
					if mods != 0 {
						tt.HoldModifiers(mods)
					}
					lastRaw = rec.glideAndPressAt(tt, cx, cy, st.Button, st.Double)
					if mods != 0 {
						tt.HoldModifiers(0)
					}
					settlePreviewAnimations(tt)
					rec.assertSanity(tt, fmt.Sprintf("scene:%s:click:%s", sc.ID, st.Target))
				case "drag":
					x0, y0, ok := previewStepPoint(tt, st.Target, st.Within, st.X, st.Y)
					x1, y1, ok2 := previewStepPoint(tt, st.ToTarget, st.Within, st.ToX, st.ToY)
					if !ok || !ok2 {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, fmt.Sprintf("drag from %s to %s: an end was not found",
							previewStepWhere(st.Target, st.Within, st.X, st.Y), previewStepWhere(st.ToTarget, st.Within, st.ToX, st.ToY))) {
							break
						}
					}
					lastRaw = rec.dragBetween(tt, x0, y0, x1, y1)
					settlePreviewAnimations(tt)
					rec.assertSanity(tt, fmt.Sprintf("scene:%s:drag", sc.ID))
				case "menu":
					if len(st.Path) == 0 && st.Target != "" {
						st.Path = []string{st.Target}
					}
					if err := rec.chooseMenuItem(tt, st.Path...); err != nil {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, fmt.Sprintf("menu %v: %v (open menu: %v)", st.Path, err, previewOpenMenu(tt))) {
							break
						}
					}
					lastRaw = rec.hold(tt, previewAfterClickFrames)
					settlePreviewAnimations(tt)
					rec.assertSanity(tt, fmt.Sprintf("scene:%s:menu", sc.ID))
				case "type":
					if st.Target != "" || st.X > 0 || st.Y > 0 {
						cx, cy, ok := previewStepPoint(tt, st.Target, st.Within, st.X, st.Y)
						if !ok {
							if st.Optional {
								continue
							}
							if handleStepError(stepIdx, st, fmt.Sprintf("type target %s not found", previewStepWhere(st.Target, st.Within, st.X, st.Y))) {
								break
							}
						}
						rec.glideAndPressAt(tt, cx, cy, "", false)
					}
					lastRaw = rec.typeText(tt, st.Text)
					settlePreviewAnimations(tt)
					rec.assertSanity(tt, fmt.Sprintf("scene:%s:type", sc.ID))
				case "press":
					mods, k, ok := previewChordFromName(st.Key)
					if !ok {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, fmt.Sprintf("unsupported key %q", st.Key)) {
							break
						}
					}
					rec.interactive = true
					tt.Key(mods, k)
					rec.afterAct(tt)
					lastRaw = rec.hold(tt, previewAfterKeyFrames)
					settlePreviewAnimations(tt)
				case "scroll":
					cx, cy := float32(uiPreviewWidth)/2, float32(uiPreviewHeight)/2
					if tx, ty, ok := previewStepPoint(tt, st.Target, st.Within, st.X, st.Y); ok {
						cx, cy = tx, ty
					}
					rec.glideTo(tt, cx, cy, 0)
					dy := st.DY
					if dy == 0 && st.DX == 0 {
						dy = 240
					}
					rec.wheelBy(tt, cx, cy, st.DX, dy)
					lastRaw = rec.hold(tt, previewAfterWheelFrames)
					settlePreviewAnimations(tt)
				case "reader_select":
					r := needReader(stepIdx, st)
					if r == nil {
						continue
					}
					raw, err := rec.readerSelectText(tt, r, st.Text)
					if err != nil {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, err.Error()) {
							break
						}
					}
					lastRaw = raw
					settlePreviewAnimations(tt)
				case "reader_click_text":
					r := needReader(stepIdx, st)
					if r == nil {
						continue
					}
					raw, err := rec.readerClickText(tt, r, st.Text, st.Button, st.Double)
					if err != nil {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, err.Error()) {
							break
						}
					}
					lastRaw = raw
					settlePreviewAnimations(tt)
				case "reader_annotate":
					r := needReader(stepIdx, st)
					if r == nil {
						continue
					}
					kind := strings.ToLower(strings.TrimSpace(st.Kind))
					if kind == "" {
						kind = nreader.TypeHighlight
					}
					if kind != nreader.TypeHighlight && kind != nreader.TypeUnderline {
						if handleStepError(stepIdx, st, fmt.Sprintf("reader_annotate kind %q: use highlight or underline", st.Kind)) {
							break
						}
					}
					if err := previewSeedAnnotation(r, kind, st.Text, st.Color, st.Comment); err != nil {
						if st.Optional {
							continue
						}
						if handleStepError(stepIdx, st, err.Error()) {
							break
						}
					}
					waitPreviewReaderPage(t, r, tt, r.currentPage())
					settlePreviewAnimations(tt)
					lastRaw = rec.captureFrame(tt)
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
					if _, err := previewOpenReader(t, a, mainTT, attID); err != nil {
						if handleStepError(stepIdx, st, err.Error()) {
							break
						}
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
						rec.glideAndClickAt(settingsTT, 360+560-86, codeRect.Y+codeRect.H/2, 0)
					} else {
						rec.glideAndClick(settingsTT, "允许连接", 0)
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
						remountPreviewSettingsPane(a, settingsTT)
					case "env_clear":
						a.dirFixed = false
						remountPreviewSettingsPane(a, settingsTT)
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
				if acts && len(rec.errors) == errsBefore {
					if msg := previewStepNoEffect(tt, st, before); msg != "" {
						handleStepError(stepIdx, st, msg)
					}
				}
			}

			lastRaw = rec.hold(tt, previewSceneTailFrames)
			rec.assertSanity(tt, fmt.Sprintf("scene:%s:end", sc.ID))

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
					{Op: "press", Key: "Escape"},
					{Op: "press", Key: "Escape", Optional: true},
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
	if len(m.Errors) != 2 || !strings.Contains(m.Errors[0], "THIS_TEXT_DOES_NOT_EXIST_FOR_PARTIAL_TEST") {
		t.Fatalf("expected partial error recorded in manifest.errors, got %v", m.Errors)
	}
	if !strings.Contains(m.Errors[1], "step 6 press") || !strings.Contains(m.Errors[1], "nothing on screen changed") {
		t.Fatalf("a key press that changes nothing should be reported once, got %v", m.Errors)
	}
	if !m.Interactive {
		t.Fatalf("a plan with a click should be marked interactive")
	}
}

func TestUIPreviewPlanPicksFromDrawnItemMenu(t *testing.T) {
	outDir := t.TempDir()
	planPath := filepath.Join(outDir, "plan.json")
	raw, err := json.Marshal(uiPreviewPlan{
		Title:    "Drawn item menu",
		Director: "test-director",
		Scopes:   []string{"library"},
		Scenes: []uiPreviewPlanScene{{
			ID:     "item-menu",
			Scope:  "library",
			Name:   "条目右键菜单",
			Still:  "01-item-menu.png",
			View:   "main",
			Locale: "zh-CN",
			Steps: []uiPreviewPlanStep{
				{Op: "click", X: 640, Y: 700, Button: "right"},
				{Op: "click", Target: "Attention Is All You Need"},
				{Op: "click", Target: "Attention Is All You Need", Button: "right"},
				{Op: "menu", Path: []string{"没有这一项"}},
				{Op: "menu", Path: []string{"添加到分类", "计算机视觉"}},
			},
		}},
	})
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
	if len(m.Errors) != 2 {
		t.Fatalf("want only the empty-spot right-click and the unknown item reported, got %q", m.Errors)
	}
	if !strings.Contains(m.Errors[0], "step 1 click") || !strings.Contains(m.Errors[0], "opened no context menu") {
		t.Fatalf("right-click on an empty spot: %q", m.Errors[0])
	}
	if !strings.Contains(m.Errors[1], "step 4 menu") || !strings.Contains(m.Errors[1], "没有这一项") || !strings.Contains(m.Errors[1], "复制引文") {
		t.Fatalf("an unknown item should be reported with the open menu's items: %q", m.Errors[1])
	}
}

func TestUIPreviewPlanShowsBatchEditOnSeveralPapers(t *testing.T) {
	outDir := t.TempDir()
	planPath := filepath.Join(outDir, "plan.json")
	raw := `{
	  "title": "Batch edit",
	  "director": "test-director",
	  "scopes": ["library"],
	  "scenes": [
	    {
	      "id": "batch-edit",
	      "scope": "library",
	      "name": "批量编辑两篇会议论文",
	      "still": "01-batch-edit.png",
	      "view": "main",
	      "steps": [
	        {"op": "click", "target": "Attention Is All You Need"},
	        {"op": "click", "target": "Large Language Models as Zero-Shot Reasoners", "mods": "Mod"},
	        {"op": "click", "target": "Large Language Models as Zero-Shot Reasoners", "button": "right"},
	        {"op": "menu", "path": ["批量编辑字段…"]},
	        {"op": "assert_text", "text": "已选 2 个条目"},
	        {"op": "click", "target": "目标字段"},
	        {"op": "click", "target": "语言 (language)"},
	        {"op": "click", "target": "新值"},
	        {"op": "type", "text": "en-US"},
	        {"op": "assert_text", "text": "预计影响 2 个条目"},
	        {"op": "shot", "name": "filled", "caption": "填好的批量编辑"},
	        {"op": "click", "target": "应用更改"},
	        {"op": "assert_text", "text": "已更新 2 个条目"},
	        {"op": "click", "target": "关闭"},
	        {"op": "assert_text", "text": "变更预览"}
	      ]
	    },
	    {
	      "id": "library-after",
	      "scope": "library",
	      "name": "回到文库",
	      "still": "02-library-after.png",
	      "view": "main",
	      "steps": [
	        {"op": "click", "target": "Attention Is All You Need"},
	        {"op": "click", "target": "Large Language Models as Zero-Shot Reasoners", "mods": "Hyper"}
	      ]
	    }
	  ]
	}`
	if err := os.WriteFile(planPath, []byte(raw), 0o644); err != nil {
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
	if len(m.Errors) != 2 {
		t.Fatalf("want only the closed window and the unknown modifier reported, got %q", m.Errors)
	}
	if !strings.Contains(m.Errors[0], "step 15 assert_text") {
		t.Fatalf("the batch edit window should be gone after 关闭: %q", m.Errors[0])
	}
	if !strings.Contains(m.Errors[1], "scene library-after (step 2 click)") || !strings.Contains(m.Errors[1], "Hyper") {
		t.Fatalf("an unknown modifier should be reported: %q", m.Errors[1])
	}
}

func TestPreviewSandboxNeverWaitsForTheDesktop(t *testing.T) {
	sb := newPreviewSandbox(t, ui.NewSignal(""))
	a := sb.app
	paper := savedItemID(t, a, "PRVITEM1")
	if a.onlineURLFor(paper) == "" {
		t.Fatal("the seeded paper has no online address")
	}
	for name, act := range map[string]func(){
		"open online": func() { a.openOnline(paper) },
		"reveal file": func() { a.revealFile(sb.attID) },
		"system open": func() { a.openExternal(sb.attID) },
		"open dialog": func() { _, _ = a.openDialog(mygo.OpenDialogOptions{}) },
		"save dialog": func() { _, _ = a.saveDialog(mygo.SaveDialogOptions{}) },
	} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			act()
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Errorf("%s waits for a desktop the recorder does not have", name)
		}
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

func TestUIPreviewPlanBilingualModeSwitch(t *testing.T) {
	outDir := t.TempDir()
	planPath := filepath.Join(outDir, "plan.json")
	plan := uiPreviewPlan{
		Title:    "Bilingual Mode Switch",
		Director: "test-director",
		Summary:  "验证原版 PDF、重排阅读与双语对照来回切换",
		Scopes:   []string{"reader"},
		Scenes: []uiPreviewPlanScene{
			{
				ID:          "reader-bilingual-switch",
				Scope:       "reader",
				Name:        "重排阅读与双语对照切换",
				Description: "点击重排阅读、双语对照并切回原版 PDF",
				View:        "reader",
				Locale:      "zh-CN",
				Steps: []uiPreviewPlanStep{
					{Op: "click", Target: "重排阅读", Within: "阅读方式"},
					{Op: "assert_text", Text: "Attention Is All You Need"},
					{Op: "shot", Name: "reflow", Caption: "重排阅读"},
					{Op: "click", Target: "双语对照", Within: "阅读方式"},
					{Op: "assert_text", Text: "Attention Is All You Need"},
					{Op: "assert_text", Text: "注意力机制就是你所需要的全部"},
					{Op: "shot", Name: "dual", Caption: "双语对照"},
					{Op: "click", Target: "重排阅读", Within: "阅读方式"},
					{Op: "assert_text", Text: "Attention Is All You Need"},
					{Op: "click", Target: "原版 PDF", Within: "阅读方式"},
					{Op: "shot", Name: "pdf-back", Caption: "切回原版 PDF"},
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
	runUIPreviewPlan(t, outDir, planPath)

	mRaw, err := os.ReadFile(filepath.Join(outDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m uiPreviewManifest
	if err := json.Unmarshal(mRaw, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Errors) != 0 {
		t.Fatalf("unexpected preview errors: %v", m.Errors)
	}
	if len(m.Scenes) != 1 || len(m.Scenes[0].Shots) != 3 {
		t.Fatalf("expected 1 scene with 3 shots, got %+v", m.Scenes)
	}
}

