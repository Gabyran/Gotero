package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/bilingual"
	"gotero/internal/i18n"
	"gotero/internal/importer"
	"gotero/internal/nreader"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/internal/translate"
)

const (
	previewMaxSettleFrames = 24
	previewMaxOutlineNodes = 260
)

var (
	previewSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\bghp_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
	}
	previewTempPathPatterns = []*regexp.Regexp{
		regexp.MustCompile(`/tmp/Test[A-Za-z0-9_/-]*`),
		regexp.MustCompile(`/var/folders/[A-Za-z0-9_/-]+/T/Test[A-Za-z0-9_/-]*`),
		regexp.MustCompile(`TestUIPreview[A-Za-z0-9_]*`),
		regexp.MustCompile(`/runner/_temp/`),
	}
)

type previewAccessBounds struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
	W float32 `json:"w"`
	H float32 `json:"h"`
}

type previewAccessNode struct {
	Role        string              `json:"role"`
	Name        string              `json:"name,omitempty"`
	Value       string              `json:"value,omitempty"`
	Placeholder string              `json:"placeholder,omitempty"`
	Description string              `json:"description,omitempty"`
	Bounds      previewAccessBounds `json:"bounds"`
	Disabled    bool                `json:"disabled,omitempty"`
	Checked     bool                `json:"checked,omitempty"`
	Selected    bool                `json:"selected,omitempty"`
	Expanded    bool                `json:"expanded,omitempty"`
	Offscreen   bool                `json:"offscreen,omitempty"`
}

type previewViewOutline struct {
	View        string              `json:"view"`
	Pane        string              `json:"pane,omitempty"`
	Locale      string              `json:"locale,omitempty"`
	Texts       []string            `json:"texts"`
	Access      []previewAccessNode `json:"access"`
	OutlineText string              `json:"outline_text"`
}

type previewOutlinesBundle struct {
	GeneratedAt string                        `json:"generated_at"`
	Width       int                           `json:"width"`
	Height      int                           `json:"height"`
	Locale      string                        `json:"locale"`
	PaneKeys    []string                      `json:"pane_keys"`
	Views       map[string]previewViewOutline `json:"views"`
}

type previewFailureReport struct {
	SceneIndex      int                `json:"scene_index"`
	SceneID         string             `json:"scene_id"`
	SceneTitle      string             `json:"scene_title"`
	StepIndex       int                `json:"step_index"`
	Step            uiPreviewPlanStep  `json:"step"`
	Error           string             `json:"error"`
	LiveOutline     previewViewOutline `json:"live_outline"`
	CompletedScenes int                `json:"completed_scenes"`
}

func previewRoleName(r ui.AccessRole) string {
	switch r {
	case ui.RoleNone:
		return "none"
	case ui.RoleGroup:
		return "group"
	case ui.RoleText:
		return "text"
	case ui.RoleButton:
		return "button"
	case ui.RoleLink:
		return "link"
	case ui.RoleCheckBox:
		return "checkbox"
	case ui.RoleRadio:
		return "radio"
	case ui.RoleSwitch:
		return "switch"
	case ui.RoleSlider:
		return "slider"
	case ui.RoleProgress:
		return "progress"
	case ui.RoleTextField:
		return "textfield"
	case ui.RoleImage:
		return "image"
	case ui.RoleList:
		return "list"
	case ui.RoleScroll:
		return "scroll"
	case ui.RoleDialog:
		return "dialog"
	case ui.RolePopup:
		return "popup"
	case ui.RoleTooltip:
		return "tooltip"
	case ui.RolePopUpButton:
		return "popup_button"
	case ui.RoleTabList:
		return "tablist"
	case ui.RoleTab:
		return "tab"
	case ui.RoleSplitter:
		return "splitter"
	case ui.RoleStatus:
		return "status"
	case ui.RoleTable:
		return "table"
	case ui.RoleRow:
		return "row"
	case ui.RoleCell:
		return "cell"
	case ui.RoleColumnHeader:
		return "column_header"
	case ui.RoleTree:
		return "tree"
	case ui.RoleTreeItem:
		return "tree_item"
	case ui.RoleListItem:
		return "list_item"
	case ui.RoleMenuButton:
		return "menu_button"
	case ui.RoleToolbar:
		return "toolbar"
	case ui.RoleRadioGroup:
		return "radio_group"
	case ui.RoleToggleButton:
		return "toggle_button"
	case ui.RoleComboBox:
		return "combobox"
	case ui.RoleDisclosure:
		return "disclosure"
	case ui.RoleMeter:
		return "meter"
	case ui.RoleStepper:
		return "stepper"
	case ui.RoleColorWell:
		return "color_well"
	case ui.RoleAlertDialog:
		return "alert_dialog"
	case ui.RoleMenu:
		return "menu"
	case ui.RoleMenuBar:
		return "menu_bar"
	case ui.RoleMenuItem:
		return "menu_item"
	case ui.RoleMenuItemCheckBox:
		return "menu_item_checkbox"
	case ui.RoleMenuItemRadio:
		return "menu_item_radio"
	case ui.RoleHeading:
		return "heading"
	case ui.RoleRegion:
		return "region"
	case ui.RoleLog:
		return "log"
	case ui.RoleTimer:
		return "timer"
	case ui.RoleAlert:
		return "alert"
	case ui.RoleSeparator:
		return "separator"
	case ui.RoleRowHeader:
		return "row_header"
	case ui.RoleSearch:
		return "search"
	case ui.RoleArticle:
		return "article"
	case ui.RoleNavigation:
		return "navigation"
	case ui.RoleGrid:
		return "grid"
	case ui.RoleTreeGrid:
		return "tree_grid"
	case ui.RoleListBox:
		return "listbox"
	case ui.RoleOption:
		return "option"
	case ui.RoleDeletion:
		return "deletion"
	case ui.RoleInsertion:
		return "insertion"
	case ui.RoleTabPanel:
		return "tabpanel"
	case ui.RoleMain:
		return "main"
	case ui.RoleBanner:
		return "banner"
	case ui.RoleContentInfo:
		return "content_info"
	case ui.RoleComplementary:
		return "complementary"
	case ui.RoleForm:
		return "form"
	default:
		return fmt.Sprintf("role(%d)", uint8(r))
	}
}

func truncatePreviewStr(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func settlePreviewAnimations(tt *ui.Tester) {
	quiet := 0
	for i := 0; i < previewMaxSettleFrames; i++ {
		tt.Advance(uiPreviewFrameStep)
		tt.Frame()
		if !tt.Animating() && !tt.FrameRequested() {
			quiet++
			if quiet >= 2 {
				return
			}
		} else {
			quiet = 0
		}
	}
}

func extractTesterOutline(tt *ui.Tester, viewName, paneName, locale string) previewViewOutline {
	tt.Frame()
	rawTexts := tt.Texts()
	seenText := make(map[string]struct{}, len(rawTexts))
	texts := make([]string, 0, len(rawTexts))
	for _, s := range rawTexts {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, dup := seenText[s]; dup {
			continue
		}
		seenText[s] = struct{}{}
		texts = append(texts, truncatePreviewStr(s, 120))
	}

	rawAccess := tt.AccessAll()
	nodes := make([]previewAccessNode, 0, min(len(rawAccess), previewMaxOutlineNodes))
	var lines []string
	for _, info := range rawAccess {
		if len(nodes) >= previewMaxOutlineNodes {
			lines = append(lines, "… (truncated)")
			break
		}
		role := previewRoleName(info.Role)
		name := truncatePreviewStr(info.Name, 80)
		val := truncatePreviewStr(info.Value, 80)
		ph := truncatePreviewStr(info.Placeholder, 60)
		desc := truncatePreviewStr(info.Description, 80)
		if name == "" && val == "" && ph == "" && desc == "" &&
			(info.Role == ui.RoleGroup || info.Role == ui.RoleScroll || info.Role == ui.RoleSeparator || info.Role == ui.RoleImage) {
			continue
		}
		node := previewAccessNode{
			Role:        role,
			Name:        name,
			Value:       val,
			Placeholder: ph,
			Description: desc,
			Bounds: previewAccessBounds{
				X: info.Bounds.X,
				Y: info.Bounds.Y,
				W: info.Bounds.W,
				H: info.Bounds.H,
			},
			Disabled:  info.Disabled,
			Checked:   info.Checked,
			Selected:  info.Selected,
			Expanded:  info.Expanded,
			Offscreen: info.Offscreen,
		}
		nodes = append(nodes, node)

		var parts []string
		parts = append(parts, role)
		if name != "" {
			parts = append(parts, fmt.Sprintf("%q", name))
		}
		if val != "" && val != name {
			parts = append(parts, fmt.Sprintf("val=%q", val))
		}
		if ph != "" {
			parts = append(parts, fmt.Sprintf("placeholder=%q", ph))
		}
		if info.Disabled {
			parts = append(parts, "[disabled]")
		}
		if info.Checked {
			parts = append(parts, "[checked]")
		}
		if info.Selected {
			parts = append(parts, "[selected]")
		}
		if info.Expanded {
			parts = append(parts, "[expanded]")
		}
		if info.Offscreen {
			parts = append(parts, "(offscreen)")
		} else if info.Bounds.W > 0 && info.Bounds.H > 0 {
			parts = append(parts, fmt.Sprintf("@%.0f,%.0f", info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2))
		}
		lines = append(lines, strings.Join(parts, " "))
	}

	return previewViewOutline{
		View:        viewName,
		Pane:        paneName,
		Locale:      locale,
		Texts:       texts,
		Access:      nodes,
		OutlineText: strings.Join(lines, "\n"),
	}
}

func parsePreviewSecretsEnv() []string {
	raw := os.Getenv("GOTERO_PREVIEW_SECRETS")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if len(s) >= 8 {
			out = append(out, s)
		}
	}
	return out
}

func checkPreviewScreenSanity(tt *ui.Tester, sandboxHome string, secrets []string) (isLeak bool, reason string) {
	candidates := append([]string(nil), tt.Texts()...)
	for _, info := range tt.AccessAll() {
		if info.Name != "" {
			candidates = append(candidates, info.Name)
		}
		if info.Value != "" {
			candidates = append(candidates, info.Value)
		}
		if info.Description != "" {
			candidates = append(candidates, info.Description)
		}
	}

	for _, text := range candidates {
		if text == "" {
			continue
		}
		for _, sec := range secrets {
			if strings.Contains(text, sec) {
				return true, "detected configured secret on screen"
			}
			if len(sec) >= 20 {
				mid := sec[4 : len(sec)-4]
				if len(mid) >= 12 && strings.Contains(text, mid) {
					return true, "detected partial secret on screen"
				}
			}
		}
		for _, re := range previewSecretPatterns {
			if re.MatchString(text) {
				return true, fmt.Sprintf("detected credential-like token on screen (%q)", truncatePreviewStr(text, 40))
			}
		}
		checkText := text
		if runtime.GOOS == "windows" && sandboxHome != "" {
			checkText = strings.ReplaceAll(checkText, sandboxHome, "~")
			if trimmed, ok := strings.CutSuffix(checkText, "…"); ok && trimmed != "" && strings.HasPrefix(sandboxHome, trimmed) {
				checkText = "~"
			}
		} else if sandboxHome != "" && strings.Contains(text, sandboxHome) {
			return true, fmt.Sprintf("raw sandbox temp HOME leaked onto screen: %q", truncatePreviewStr(text, 90))
		}
		for _, re := range previewTempPathPatterns {
			if re.MatchString(checkText) {
				return true, fmt.Sprintf("temp test path leaked onto screen: %q", truncatePreviewStr(text, 90))
			}
		}
	}
	return false, ""
}

type previewSandbox struct {
	home          string
	dataDir       string
	zoteroDir     string
	docsGoteroDir string
	archiveLibDir string
	onlineDir     string
	downloadsDir  string
	app           *App
	attID         int64
	stopCapture   func()
	secrets       []string
	mainOverlay   *ui.Signal[string]
	showWizard    *ui.Signal[bool]
	darkMode      bool
	darkApplied   bool
	mainTT        *ui.Tester
	settingsTT    *ui.Tester
}

func previewMockBilingualText(src string) string {
	s := strings.TrimSpace(src)
	switch {
	case strings.EqualFold(s, "Attention Is All You Need"):
		return "注意力机制就是你所需要的全部"
	case strings.EqualFold(s, "Abstract"):
		return "摘要"
	case strings.HasPrefix(s, "Provided proper attribution is provided"):
		return "在注明出处的前提下，Google 授权仅出于新闻或学术目的转载本文中的表格与插图。"
	case strings.HasPrefix(s, "The dominant sequence transduction models"):
		return "主流序列转换模型通常基于包含编码器与解码器的复杂循环或卷积神经网络，性能最优的模型还会通过注意力机制连接编码器与解码器。本文提出一种完全基于注意力机制的简洁架构 Transformer，彻底摒弃循环与卷积结构。"
	case strings.HasPrefix(s, "∗Equal contribution."):
		return "* 同等贡献，作者署名顺序随机排列。各作者共同完成了 Transformer 架构设计、多头注意力推导以及 tensor2tensor 代码实现与实验验证。"
	case strings.HasPrefix(s, "†Work performed while at Google Brain"):
		return "† 本工作完成于 Google Brain 期间。"
	case strings.HasPrefix(s, "‡Work performed while at Google Research"):
		return "‡ 本工作完成于 Google Research 期间。"
	case strings.HasPrefix(s, "31st Conference on Neural Information Processing Systems"):
		return "第 31 届神经信息处理系统大会（NIPS 2017），美国加州长滩。"
	case strings.HasPrefix(s, "1 Introduction"):
		return "1 引言"
	case strings.HasPrefix(s, "Recurrent neural networks, long short-term memory"):
		return "循环神经网络，尤其是长短期记忆网络（LSTM）与门控循环网络，已在语言建模和机器翻译等序列建模任务中确立为领先方法。"
	case strings.HasPrefix(s, "Recurrent models typically factor computation"):
		return "循环模型通常沿输入与输出序列的符号位置展开计算，其固有的顺序特性限制了单个训练样本内部的并行计算，在较长序列下尤为明显。"
	case strings.HasPrefix(s, "Attention mechanisms have become an integral part"):
		return "注意力机制已成为序列建模与转换模型的核心组件，可在不受序列距离限制的前提下建模全局依赖关系。"
	case strings.HasPrefix(s, "In this work we propose the Transformer"):
		return "本文提出完全摒弃循环结构、仅依靠注意力机制刻画输入输出全局依赖的 Transformer 架构，可显著提升训练并行度并在短时间内达到新的翻译精度。"
	case strings.HasPrefix(s, "2 Background"):
		return "2 研究背景"
	case strings.HasPrefix(s, "The goal of reducing sequential computation"):
		return "减少顺序计算的目标也是 Extended Neural GPU、ByteNet 与 ConvS2S 等卷积架构的基础；在 Transformer 中，关联任意两个位置所需的操作次数被降至常数级。"
	default:
		words := strings.Fields(s)
		if len(words) > 8 {
			words = words[:8]
		}
		return "中文译文：" + strings.Join(words, " ")
	}
}

func installPreviewBilingualMock(t *testing.T) {
	t.Helper()
	prev := biTranslateHook
	biTranslateHook = func(_ context.Context, u bilingual.Unit) (string, error) {
		return previewMockBilingualText(u.Text), nil
	}
	t.Cleanup(func() { biTranslateHook = prev })
}

func newPreviewSandbox(t *testing.T, caption *ui.Signal[string]) *previewSandbox {
	t.Helper()
	installPreviewBilingualMock(t)

	previewHome := t.TempDir()
	t.Setenv("HOME", previewHome)
	t.Setenv("USERPROFILE", previewHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(previewHome, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(previewHome, ".local", "share"))
	t.Setenv("GOTERO_DATA", "")

	dataDir := filepath.Join(previewHome, "Gotero")
	cfgDir := filepath.Join(previewHome, ".config", "gotero")
	zoteroDir := filepath.Join(previewHome, "Zotero")
	docsGoteroDir := filepath.Join(previewHome, "Documents", "Gotero")
	archiveLibDir := filepath.Join(previewHome, "Documents", "Gotero-Archive")
	onlineDir := filepath.Join(previewHome, "Documents", "Gotero-Online")
	downloadsDir := filepath.Join(previewHome, "Downloads")

	for _, d := range []string{dataDir, cfgDir, zoteroDir, docsGoteroDir, archiveLibDir, onlineDir, downloadsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(archiveLibDir, "gotero.db"), []byte("SQLite format 3\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloadsDir, "notes.txt"), []byte("user file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloadsDir, "report.pdf"), []byte("pdf"), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(dataDir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	host, err := plugin.NewHost(filepath.Join(cfgDir, "plugins.toml"), filepath.Join(cfgDir, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)

	a := &App{
		dir:     dataDir,
		st:      st,
		sort:    "title",
		sel:     -1,
		hitSel:  -1,
		cmdSel:  -1,
		plugins: host,
	}
	a.sig().nav.Set("lib")
	a.sig().sideW.Set(220)
	t.Cleanup(a.closeAllTabs)
	a.ft.src = func(context.Context, importer.TextRequest) (string, int, error) { return "", 0, importer.ErrNoText }
	fake := &fakeTranslator{found: map[string][]translate.Item{}}
	a.imp.translator = func(context.Context) (translate.Translator, func(), error) { return fake, func() {}, nil }

	attID := seedPreviewLibrary(t, a)
	stopCapture := setupPreviewSettingsFixtures(t, a)
	t.Cleanup(stopCapture)

	sb := &previewSandbox{
		home:          previewHome,
		dataDir:       dataDir,
		zoteroDir:     zoteroDir,
		docsGoteroDir: docsGoteroDir,
		archiveLibDir: archiveLibDir,
		onlineDir:     onlineDir,
		downloadsDir:  downloadsDir,
		app:           a,
		attID:         attID,
		stopCapture:   stopCapture,
		secrets:       parsePreviewSecretsEnv(),
		mainOverlay:   ui.NewSignal(""),
		showWizard:    ui.NewSignal(false),
	}

	a.set.applyTheme = func(src mygo.ThemeSource) {
		switch src {
		case mygo.ThemeDark:
			sb.darkMode = true
		case mygo.ThemeLight:
			sb.darkMode = false
		}
	}

	mainView := withPreviewCaption(func() {
		a.rootView()
		ui.DynamicOn(sb.mainOverlay.Get, func(ov string) {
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
			case "migrate":
				ui.Overlay(func() {
					ui.Column().Key("preview-migrate-backdrop").Style(
						s.Position(s.Absolute), s.Left(0), s.Top(0),
						s.Width(uiPreviewWidth), s.Height(uiPreviewHeight),
						s.Justify(s.Center), s.Align(s.Center),
						s.Background(s.RGBA(15, 23, 42, 0.30)),
					).Children(func() {
						ui.Column().Key("preview-migrate-card").Style(
							s.Width(600), s.Height(480), s.Radius(10),
							s.Background(s.Palette.Background),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.Shadow(s.BoxShadow{Y: 14, Blur: 38, Color: s.RGBA(0, 0, 0, 0.26)}),
						).Children(func() {
							a.migrateView()
						})
					})
				})
			case "batch-edit":
				ui.Overlay(func() {
					ui.Column().Key("preview-batch-backdrop").Style(
						s.Position(s.Absolute), s.Left(0), s.Top(0),
						s.Width(uiPreviewWidth), s.Height(uiPreviewHeight),
						s.Justify(s.Center), s.Align(s.Center),
						s.Background(s.RGBA(15, 23, 42, 0.30)),
					).Children(func() {
						ui.Column().Key("preview-batch-card").Style(
							s.Width(820), s.Height(620), s.Radius(10),
							s.Background(s.Palette.Background),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.Shadow(s.BoxShadow{Y: 14, Blur: 38, Color: s.RGBA(0, 0, 0, 0.26)}),
						).Children(func() {
							a.batchEditView()
						})
					})
				})
			}
		})
	}, caption)
	sb.mainTT = newV1Tester(t, mainView, uiPreviewWidth, uiPreviewHeight)

	settingsView := withPreviewCaption(func() {
		a.settingsView()
		ui.Show(sb.showWizard.Get, func() {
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
	}, caption)
	sb.settingsTT = newV1Tester(t, settingsView, uiPreviewWidth, uiPreviewHeight)

	return sb
}

func (sb *previewSandbox) setDark(d bool) {
	sb.darkMode = d
	sb.darkApplied = d
	sb.mainTT.SetDark(d)
	sb.settingsTT.SetDark(d)
}

func (sb *previewSandbox) syncDark() {
	if sb.darkMode != sb.darkApplied {
		sb.setDark(sb.darkMode)
	}
}

func (sb *previewSandbox) syncBatchEdit() {
	st := batchEditStateOf(sb.app)
	st.mu.Lock()
	open := st.open
	st.mu.Unlock()
	shown := sb.mainOverlay.Peek() == "batch-edit"
	if open && !shown {
		sb.mainOverlay.Set("batch-edit")
	} else if !open && shown {
		sb.mainOverlay.Set("")
	}
}

func (sb *previewSandbox) selectSettingsPane(pane string) {
	sb.app.selectSettingsEntry(settingsNavEntry{pane: previewPaneIndex(pane)})
}

func (sb *previewSandbox) resetMigratePreview(online bool) {
	sb.app.mig.online = online
	sb.app.mig.sel = sb.zoteroDir
	sb.app.mig.probing = false
	sb.app.mig.probeErr = ""
	sb.app.mig.probe = importer.Summary{
		Items:       128,
		Attachments: 64,
		Notes:       23,
		Annotations: 89,
		Collections: 12,
		StorageSize: 2576980377,
	}
	sb.app.mig.targetDir = ""
	sb.app.mig.targetNote = ""
	sb.app.mig.targetErr = ""
	if online {
		sb.app.mig.step = migStepSource
		sb.app.mig.withFiles = true
		sb.app.mig.apiKey = ""
		sb.app.mig.onlineErr = ""
		sb.app.mig.pickTargetDir = func() (string, error) { return sb.onlineDir, nil }
	} else {
		sb.app.mig.step = migStepPreview
		sb.app.mig.pickTargetDir = func() (string, error) { return sb.docsGoteroDir, nil }
	}
	sb.app.mig.syncSignals()
}

func seedPreviewLibrary(t *testing.T, a *App) int64 {
	t.Helper()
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
	return savedItemID(t, a, attKey)
}

func previewClickRow(t *testing.T, tt *ui.Tester, title string, mods ui.Modifiers) {
	t.Helper()
	x, y, ok := findPreviewTargetCenter(tt, title)
	if !ok {
		t.Fatalf("row %q not on screen", title)
	}
	tt.HoldModifiers(mods)
	defer tt.HoldModifiers(0)
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
}

func dumpUIPreviewOutlines(t *testing.T, outPath string) previewOutlinesBundle {
	t.Helper()
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale("zh-CN")

	caption := ui.NewSignal("")
	sb := newPreviewSandbox(t, caption)
	bundle := previewOutlinesBundle{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Width:       uiPreviewWidth,
		Height:      uiPreviewHeight,
		Locale:      "zh-CN",
		PaneKeys:    append([]string(nil), paneKeys...),
		Views:       make(map[string]previewViewOutline, len(paneKeys)+8),
	}

	captureView := func(key, viewName, paneName string, tt *ui.Tester) {
		settlePreviewAnimations(tt)
		if leak, reason := checkPreviewScreenSanity(tt, sb.home, sb.secrets); leak {
			t.Fatalf("outline dump %s failed sanity check: %s", key, reason)
		}
		bundle.Views[key] = extractTesterOutline(tt, viewName, paneName, "zh-CN")
	}

	sb.mainOverlay.Set("")
	captureView("main", "main", "", sb.mainTT)

	sb.mainOverlay.Set("about")
	captureView("about", "about", "", sb.mainTT)

	sb.mainOverlay.Set("commands")
	sb.app.sig().cmdQuery.Set("")
	sb.app.cmdSel = 0
	sb.app.inputFocused = false
	sb.app.sv().cmdKey.Set("")
	captureView("commands", "commands", "", sb.mainTT)

	sb.mainOverlay.Set("panel")
	sb.app.sig().query.Set("")
	sb.app.hits = nil
	sb.app.sv().hits.Set(nil)
	sb.app.hitSel = -1
	sb.app.inputFocused = false
	captureView("panel", "panel", "", sb.mainTT)

	sb.mainOverlay.Set("migrate")
	sb.resetMigratePreview(false)
	captureView("migrate", "migrate", "", sb.mainTT)

	sb.resetMigratePreview(true)
	captureView("migrate:online", "migrate", "online", sb.mainTT)
	sb.mainOverlay.Set("")

	if r, err := previewOpenReader(t, sb.app, sb.mainTT, sb.attID); err != nil {
		t.Fatalf("outline dump reader: %v", err)
	} else {
		captureReader := func(key, state string) {
			captureView(key, "reader", state, sb.mainTT)
			bundle.Views[key] = previewAppendReaderOutline(bundle.Views[key], r)
		}
		captureReader("reader", "")

		rec := newUIPreviewRecorder(t, t.TempDir(), nil)
		const sample = "Attention Is All You Need"
		if _, err := rec.readerSelectText(sb.mainTT, r, sample); err == nil {
			captureReader("reader:selection", "selection")
		}
		r.sel = nreader.Selection{}
		if err := previewSeedAnnotation(r, nreader.TypeHighlight, sample, "", ""); err == nil {
			wasOpen, wasTab := r.sideOpen, r.sideTab
			r.sideOpen, r.sideTab = true, 2
			captureReader("reader:annotation", "annotation")
			r.sideOpen, r.sideTab = wasOpen, wasTab
			for _, an := range append([]nreader.Annotation(nil), r.annots...) {
				r.deleteAnnotation(an.Key)
			}
		}
		sb.app.closeAllTabs()
		settlePreviewAnimations(sb.mainTT)
	}

	const otherPaper = "Large Language Models as Zero-Shot Reasoners"
	previewClickRow(t, sb.mainTT, "Attention Is All You Need", 0)
	previewClickRow(t, sb.mainTT, otherPaper, ui.Cmd)
	x, y, _ := findPreviewTargetCenter(sb.mainTT, otherPaper)
	sb.mainTT.RightClickAt(ui.Point{X: x, Y: y})
	captureView("main:item-menu", "main", "item-menu", sb.mainTT)
	if err := pickMenu(sb.mainTT, "批量编辑字段…"); err != nil {
		t.Fatalf("outline dump batch edit: %v", err)
	}
	sb.syncBatchEdit()
	captureView("main:batch-edit", "main", "batch-edit", sb.mainTT)
	sb.app.closeBatchEdit()
	sb.syncBatchEdit()

	for _, pane := range paneKeys {
		sb.showWizard.Set(false)
		sb.selectSettingsPane(pane)
		captureView("settings:"+pane, "settings", pane, sb.settingsTT)
	}

	sb.selectSettingsPane("capture")
	sb.showWizard.Set(true)
	captureView("settings:capture:wizard", "settings", "capture", sb.settingsTT)
	sb.showWizard.Set(false)

	if outPath != "" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(bundle, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(outPath, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return bundle
}

func TestUIPreviewSandboxSanityAndOutlines(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "outlines.json")
	bundle := dumpUIPreviewOutlines(t, outPath)
	if len(bundle.Views) < len(paneKeys)+5 {
		t.Fatalf("expected at least %d dumped views, got %d", len(paneKeys)+5, len(bundle.Views))
	}
	if _, ok := bundle.Views["main"]; !ok {
		t.Fatal("missing main outline")
	}
	if _, ok := bundle.Views["settings:general"]; !ok {
		t.Fatal("missing settings:general outline")
	}
	if _, ok := bundle.Views["settings:bilingual"]; !ok {
		t.Fatal("missing settings:bilingual outline")
	}
	if len(bundle.Views["settings:general"].Access) == 0 {
		t.Fatal("settings:general outline has no AccessAll nodes")
	}
	for _, key := range []string{"reader", "reader:selection", "reader:annotation"} {
		if _, ok := bundle.Views[key]; !ok {
			t.Fatalf("missing %s outline", key)
		}
	}
	if menu := bundle.Views["main:item-menu"].OutlineText; !strings.Contains(menu, `"批量编辑字段…"`) {
		t.Fatalf("main:item-menu outline lacks the menu of several papers:\n%s", menu)
	}
	if batch := bundle.Views["main:batch-edit"].OutlineText; !strings.Contains(batch, `"目标字段"`) || !strings.Contains(batch, `"应用更改"`) {
		t.Fatalf("main:batch-edit outline lacks the batch edit window:\n%s", batch)
	}
	if strings.Contains(bundle.Views["about"].OutlineText, "批量编辑") || strings.Contains(bundle.Views["reader"].OutlineText, "批量编辑") {
		t.Fatal("the batch edit window leaked into a later outline")
	}
	readerText := bundle.Views["reader"].OutlineText
	if !strings.Contains(readerText, "PDF canvas: page 1 of") || !strings.Contains(readerText, `"Attention Is All You Need"`) {
		t.Fatalf("reader outline lacks the page text map:\n%s", readerText)
	}
	if !strings.Contains(bundle.Views["reader:selection"].OutlineText, `selection="Attention Is All You Need"`) {
		t.Fatalf("reader:selection outline lacks the selection:\n%s", bundle.Views["reader:selection"].OutlineText)
	}
	if !strings.Contains(bundle.Views["reader:annotation"].OutlineText, `highlight #`) {
		t.Fatalf("reader:annotation outline lacks the seeded annotation:\n%s", bundle.Views["reader:annotation"].OutlineText)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("outlines.json not written: %v", err)
	}

	fakeLeak := newV1Tester(t, func() {
		ui.Text("Secret key: sk-1234567890abcdefghij12345")
	}, 400, 120)
	fakeLeak.Frame()
	if leak, _ := checkPreviewScreenSanity(fakeLeak, "", nil); !leak {
		t.Fatal("expected credential pattern to trigger screen sanity guard")
	}

	fakeTemp := newV1Tester(t, func() {
		ui.Text("Data dir: /tmp/TestUIPreviewRecording999/001")
	}, 400, 120)
	fakeTemp.Frame()
	if leak, _ := checkPreviewScreenSanity(fakeTemp, "", nil); !leak {
		t.Fatal("expected /tmp/Test path to trigger screen sanity guard")
	}
}
