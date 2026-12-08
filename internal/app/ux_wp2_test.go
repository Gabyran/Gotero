package app

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

func assertAccessTooltip(t *testing.T, tt *ui.Tester, name, wantTip string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessNamed(name)
	if !ok {
		t.Fatalf("missing accessible element %q; texts=%v", name, tt.Texts())
	}
	if info.Description != wantTip {
		t.Fatalf("element %q tooltip/description = %q, want %q", name, info.Description, wantTip)
	}
	return info
}

func assertLastAccessTooltip(t *testing.T, tt *ui.Tester, name, wantTip string) ui.AccessInfo {
	t.Helper()
	var found *ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Name == name {
			cp := info
			found = &cp
		}
	}
	if found == nil {
		t.Fatalf("missing accessible element %q; texts=%v", name, tt.Texts())
	}
	if found.Description != wantTip {
		t.Fatalf("element %q tooltip/description = %q, want %q", name, found.Description, wantTip)
	}
	return *found
}

func findDisabledMenuItem(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	for _, info := range tt.AccessAll() {
		if strings.Contains(info.Name, label) && (info.Role == ui.RoleMenuItem || info.Role == ui.RoleMenuItemRadio || info.Role == ui.RoleMenuItemCheckBox) {
			return info
		}
	}
	t.Fatalf("missing menu item containing %q; all=%+v", label, tt.AccessAll())
	return ui.AccessInfo{}
}

func TestUXWP2ReaderChromeTooltipsAndSpreadMenu(t *testing.T) {
	_, r, tt := p7WP1RealReader(t)

	// Tooltips on all 7 annotation tools explain how to exit back to select mode.
	for _, tool := range readerTools {
		if !strings.HasSuffix(tool.tip, "（再次点击或按 Esc 回到选择模式）") {
			t.Fatalf("tool %q tip = %q, missing exit hint suffix", tool.name, tool.tip)
		}
		assertAccessTooltip(t, tt, tool.name, tool.tip)
	}

	// Toolbar AI Q&A button has unified label and descriptive tooltip.
	assertAccessTooltip(t, tt, "AI 问答", "打开 AI 问答窗格，围绕当前文献提问")

	// Display menu uses plain-language spread labels and disables them with a subtitle under ScrollWrapped.
	if err := tt.Click("显示"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	for _, want := range []string{"单页视图", "双页视图（无封面）", "双页视图（有封面）"} {
		if !tt.HasText(want) {
			t.Fatalf("display menu missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("多页滚动"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.scrollMode != nreader.ScrollWrapped {
		t.Fatalf("scrollMode = %d, want ScrollWrapped", r.scrollMode)
	}

	if err := tt.Click("显示"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("多页滚动模式下不可用") {
		t.Fatalf("wrapped scroll mode missing disabled subtitle hint in %v", tt.Texts())
	}
	for _, label := range []string{"单页视图", "双页视图（无封面）", "双页视图（有封面）"} {
		info := findDisabledMenuItem(t, tt, label)
		if !info.Disabled {
			t.Fatalf("menu item %q should be disabled in ScrollWrapped mode (info=%+v)", label, info)
		}
	}
	tt.CloseMenu()
	settle(tt, 2)
}

func TestUXWP2ReaderPopupTooltipsAndDisabledReasons(t *testing.T) {
	needsAnnotCore(t)
	_, r, _, tt := p7WP2Reader(t, true)
	rdDragSelectFirstLine(t, tt, r)

	assertLastAccessTooltip(t, tt, "高亮", "高亮选中文字")
	assertLastAccessTooltip(t, tt, "下划线", "为选中文字加下划线")
	commentInfo := assertLastAccessTooltip(t, tt, "评论", "高亮并添加评论")
	if commentInfo.Disabled {
		t.Fatalf("comment button unexpectedly disabled")
	}
	assertLastAccessTooltip(t, tt, "复制", "复制选中文字")
	trInfo := assertLastAccessTooltip(t, tt, "翻译", "翻译选中文字")
	if trInfo.Disabled {
		t.Fatalf("translate button unexpectedly disabled")
	}
	assertLastAccessTooltip(t, tt, "AI 问答", "把选中文字发给 AI 问答")

	// More menu explains why 添加至笔记 is disabled when no editable note is open.
	if err := tt.Click("更多操作"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	addNoteInfo := findDisabledMenuItem(t, tt, "添加至笔记")
	if !addNoteInfo.Disabled {
		t.Fatalf("添加至笔记 should be disabled when no editable note is open (info=%+v)", addNoteInfo)
	}
	if !tt.HasText("请先在右侧窗格打开一条可编辑笔记") {
		t.Fatalf("missing disabled subtitle for 添加至笔记: %v", tt.Texts())
	}
	tt.CloseMenu()
	settle(tt, 2)

	// Disabled reasons via tooltip for read-only comment and unconfigured translate.
	r.opts.ReadOnly = true
	r.opts.Translate = nil
	r.wp3bBump()
	settle(tt, 3)

	roComment := assertLastAccessTooltip(t, tt, "评论", "当前文档为只读，无法添加评论")
	if !roComment.Disabled {
		t.Fatalf("comment button should be disabled when ReadOnly=true")
	}
	noTr := assertLastAccessTooltip(t, tt, "翻译", "请先在「设置 › 插件 › 翻译」配置翻译服务")
	if !noTr.Disabled {
		t.Fatalf("translate button should be disabled when Translate=nil")
	}
}

func TestUXWP2AIMarkdownOCRAndFlowTooltips(t *testing.T) {
	// 1. AI header history button and selection chip close button tooltips.
	needsAnnotCore(t)
	_, r, _, tt := p7WP2Reader(t, true)
	rdDragSelectFirstLine(t, tt, r)
	if err := tt.Click("AI 问答"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	assertAccessTooltip(t, tt, "切换对话", "切换历史对话")
	assertAccessTooltip(t, tt, "去掉", "移除此上下文")

	// 2. aimd copy-code button tooltip.
	body := parseAIMarkdown("```go\nfmt.Println(1)\n```")
	if body == nil {
		t.Fatal("parseAIMarkdown returned nil")
	}
	mdTT := newV1Tester(t, func() {
		md := &aiMarkdown{key: "wp2", size: 14, line: 22, gap: 8}
		md.render(body)
	}, 440, 300)
	settle(mdTT, 2)
	assertAccessTooltip(t, mdTT, "复制代码", "复制代码")

	// 3. ocrCloseButton tooltip.
	ocrTT := newV1Tester(t, func() {
		ui.Row().Style(s.Padding(8)).Children(func() {
			ocrCloseButton(func() {})
		})
	}, 200, 80)
	settle(ocrTT, 2)
	assertAccessTooltip(t, ocrTT, "关闭", "关闭提示")

	// 4. flowReader appearance A- / A+ buttons and tooltips.
	epub := buildFlowEPUB(t, []flowTestChapter{{title: "Ch1", body: "<p>Hello world</p>"}})
	fr := flowReaderFor(t, epub, "application/epub+zip", nil)
	flowTT := newV1Tester(t, fr.view, 900, 700)
	flowSettle(flowTT, 4)
	if err := flowTT.Click("外观"); err != nil {
		t.Fatal(err)
	}
	flowSettle(flowTT, 2)
	if !flowTT.HasText("A-") || !flowTT.HasText("A+") {
		t.Fatalf("flow appearance panel missing A-/A+ labels: %v", flowTT.Texts())
	}
	assertAccessTooltip(t, flowTT, "缩小字号", "缩小字号")
	assertAccessTooltip(t, flowTT, "增大字号", "增大字号")
	before := fr.fontSize
	if err := flowTT.Click("增大字号"); err != nil {
		t.Fatal(err)
	}
	flowSettle(flowTT, 2)
	if fr.fontSize != before+1 {
		t.Fatalf("fontSize after A+ = %v, want %v", fr.fontSize, before+1)
	}
	if err := flowTT.Click("缩小字号"); err != nil {
		t.Fatal(err)
	}
	flowSettle(flowTT, 2)
	if fr.fontSize != before {
		t.Fatalf("fontSize after A- = %v, want %v", fr.fontSize, before)
	}
}

func TestUXWP2BuiltinPluginsCopyAndIcons(t *testing.T) {
	ai, ok := findBuiltinPlugin("ai")
	if !ok {
		t.Fatal("missing ai builtin plugin")
	}
	if ai.Where != "阅读器顶栏「AI 问答」· 选中文字后「AI 问答」" {
		t.Fatalf("ai.Where = %q", ai.Where)
	}

	bi, ok := findBuiltinPlugin("bilingual")
	if !ok {
		t.Fatal("missing bilingual builtin plugin")
	}
	if strings.Contains(bi.Where, "gotero pdf2zh") || strings.Contains(bi.Where, "命令行") {
		t.Fatalf("bilingual.Where should not mention CLI: %q", bi.Where)
	}
	if bi.Where != "阅读器工具栏「原版 PDF / 重排阅读 / 双语对照」· 条目右键「文字与翻译」" {
		t.Fatalf("bilingual.Where = %q", bi.Where)
	}

	vocab, ok := findBuiltinPlugin("vocab")
	if !ok {
		t.Fatal("missing vocab builtin plugin")
	}
	if vocab.Icon != "book" {
		t.Fatalf("vocab.Icon = %q, want book", vocab.Icon)
	}
}
