package app

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/xpi"
)

func xrenderNode(id int, tag string) xpi.ViewNode {
	return xpi.ViewNode{ID: id, Tag: tag}
}

func xrenderAttrNode(id int, tag string, kv ...string) xpi.ViewNode {
	n := xrenderNode(id, tag)
	n.Attrs = map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		n.Attrs[kv[i]] = kv[i+1]
	}
	return n
}

func xrenderWait(t *testing.T, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(2 * time.Millisecond)
	}
	return cond()
}

func TestXrenderTextRules(t *testing.T) {
	caption := xrenderAttrNode(1, "caption", "label", "标题")
	caption.Text = "文字"
	if got := xrenderCaptionText(&caption); got != "标题" {
		t.Fatalf("caption text = %q", got)
	}
	caption = xrenderAttrNode(2, "legend", "label", "")
	caption.Text = " 文字 "
	if got := xrenderCaptionText(&caption); got != "文字" {
		t.Fatalf("caption fallback = %q", got)
	}

	label := xrenderAttrNode(3, "label", "value", "值", "label", "名")
	label.Text = "文字"
	if got := xrenderLabelText(&label); got != "值" {
		t.Fatalf("label value = %q", got)
	}
	label = xrenderAttrNode(4, "description", "label", "名")
	label.Text = " 文字 "
	if got := xrenderLabelText(&label); got != "文字" {
		t.Fatalf("label text = %q", got)
	}
	label = xrenderAttrNode(5, "p", "label", "名")
	if got := xrenderLabelText(&label); got != "名" {
		t.Fatalf("label attr = %q", got)
	}
	blank := xrenderNode(6, "p")
	if got := xrenderLabelText(&blank); got != "" {
		t.Fatalf("empty label = %q", got)
	}

	button := xrenderAttrNode(7, "button", "tooltiptext", "提示")
	if got := xrenderButtonText(&button); got != "提示" {
		t.Fatalf("button tooltip = %q", got)
	}
	button = xrenderAttrNode(8, "button", "label", "确定", "tooltiptext", "提示")
	if got := xrenderButtonText(&button); got != "确定" {
		t.Fatalf("button label = %q", got)
	}
}

func TestXrenderSelectOptions(t *testing.T) {
	sel := xrenderNode(1, "menulist")
	sel.Value = "b"
	a := xrenderAttrNode(2, "menuitem", "label", "相同")
	a.Value = "a"
	b := xrenderNode(3, "menuitem")
	b.Value = "b"
	c := xrenderNode(4, "option")
	c.Text = "相同"
	c.Value = "c"
	sel.Children = []xpi.ViewNode{a, b, c}

	opts := xrenderSelectOptions(&sel)
	want := []string{"相同", "b", "相同 (2)"}
	if len(opts.labels) != 3 {
		t.Fatalf("labels = %v", opts.labels)
	}
	for i := range want {
		if opts.labels[i] != want[i] {
			t.Fatalf("labels = %v", opts.labels)
		}
	}
	if opts.sel != 1 || opts.values[opts.sel] != "b" {
		t.Fatalf("selected = %d %v", opts.sel, opts.values)
	}

	sel.Children[2].Attrs = nil
	sel.Children[0].Attrs["selected"] = "true"
	if opts := xrenderSelectOptions(&sel); opts.sel != 0 {
		t.Fatalf("selected attr = %d", opts.sel)
	}

	empty := xrenderNode(9, "select")
	if opts := xrenderSelectOptions(&empty); len(opts.labels) != 0 || opts.sel != -1 {
		t.Fatalf("empty select = %v %d", opts.labels, opts.sel)
	}
}

func TestXrenderRadioGroups(t *testing.T) {
	a := xrenderAttrNode(1, "input", "type", "radio", "name", "g")
	b := xrenderAttrNode(2, "input", "type", "radio", "name", "g")
	c := xrenderAttrNode(3, "input", "type", "radio")
	d := xrenderAttrNode(4, "input", "type", "radio", "name", "h")
	e := xrenderNode(5, "label")
	kids := []*xpi.ViewNode{&a, &b, &c, &d, &e}
	groups := xrenderRadioGroups(kids)
	if len(groups) != 3 {
		t.Fatalf("groups = %d", len(groups))
	}
	if len(groups[0]) != 2 || groups[0][0].ID != 1 || groups[0][1].ID != 2 {
		t.Fatalf("group 0 = %v", groups[0])
	}
	if len(groups[1]) != 1 || groups[1][0].ID != 3 {
		t.Fatalf("group 1 = %v", groups[1])
	}
	if len(groups[2]) != 1 || groups[2][0].ID != 4 {
		t.Fatalf("group 2 = %v", groups[2])
	}
}

func TestXrenderRadioSelected(t *testing.T) {
	group := xrenderNode(1, "radiogroup")
	group.Value = "gv"
	a := xrenderNode(2, "radio")
	a.Value = "a"
	b := xrenderNode(3, "radio")
	b.Value = "b"
	b.Checked = true
	if got := xrenderRadioSelected(&group, []*xpi.ViewNode{&a, &b}); got != "b" {
		t.Fatalf("checked = %q", got)
	}
	if got := xrenderRadioSelected(&group, []*xpi.ViewNode{&a}); got != "gv" {
		t.Fatalf("group value = %q", got)
	}
}

func TestXrenderKindOf(t *testing.T) {
	cases := []struct {
		node xpi.ViewNode
		kind xrenderKind
	}{
		{xrenderNode(1, "vbox"), xrenderContainer},
		{xrenderNode(2, "hbox"), xrenderRow},
		{xrenderNode(3, "groupbox"), xrenderGroupbox},
		{xrenderNode(4, "h3"), xrenderCaption},
		{xrenderNode(5, "description"), xrenderLabel},
		{xrenderNode(6, "a"), xrenderLink},
		{xrenderAttrNode(7, "input", "type", "checkbox"), xrenderCheckbox},
		{xrenderAttrNode(8, "input", "type", "radio"), xrenderRadio},
		{xrenderAttrNode(9, "input", "type", "password"), xrenderText},
		{xrenderAttrNode(10, "textbox", "multiline", "true"), xrenderTextArea},
		{xrenderAttrNode(11, "textbox"), xrenderText},
		{xrenderNode(12, "menulist"), xrenderSelect},
		{xrenderNode(13, "toolbarbutton"), xrenderButton},
		{xrenderNode(14, "table"), xrenderTable},
		{xrenderNode(15, "richlistbox"), xrenderList},
		{xrenderNode(16, "separator"), xrenderSeparator},
		{xrenderNode(17, "spacer"), xrenderSpacer},
		{xrenderNode(18, "br"), xrenderSkip},
		{xrenderNode(19, "canvas"), xrenderUnsupported},
		{xrenderNode(20, "未知标签"), xrenderContainer},
	}
	for _, c := range cases {
		if got := xrenderKindOf(&c.node); got != c.kind {
			t.Fatalf("kind of %s = %d, want %d", c.node.Tag, got, c.kind)
		}
	}
}

func TestXrenderUnsupportedSkipsHidden(t *testing.T) {
	root := xrenderNode(1, "vbox")
	canvas := xrenderNode(2, "canvas")
	hidden := xrenderNode(3, "vbox")
	hidden.Hidden = true
	hidden.Children = []xpi.ViewNode{xrenderNode(4, "webview")}
	label := xrenderNode(5, "label")
	label.Text = "文字"
	tree := xrenderNode(6, "tree")
	root.Children = []xpi.ViewNode{canvas, hidden, label, tree}
	if got := xrenderCountUnsupported(&root); got != 2 {
		t.Fatalf("unsupported = %d", got)
	}
	kids := xrenderVisibleKids(&root)
	if len(kids) != 3 {
		t.Fatalf("visible kids = %d", len(kids))
	}
	root.Children[1].Hidden = false
	if got := xrenderCountUnsupported(&root); got != 3 {
		t.Fatalf("unsupported without hidden = %d", got)
	}
}

func TestXrenderValues(t *testing.T) {
	root := xrenderAttrNode(1, "vbox")
	child := xrenderNode(2, "textbox")
	child.Value = "v"
	root.Children = []xpi.ViewNode{child}
	vals := xrenderValues(&root)
	if vals[2] != "v" {
		t.Fatalf("values = %v", vals)
	}
}

func TestXrenderEditSurvivesSnapshot(t *testing.T) {
	ed := newXrenderEdits(nil)
	ed.set(5, "输入中")
	root := xrenderNode(1, "vbox")
	field := xrenderNode(5, "textbox")
	field.Value = "旧值"
	root.Children = []xpi.ViewNode{field}
	if got := xrenderFieldValue(ed, &root.Children[0]); got != "输入中" {
		t.Fatalf("field value = %q", got)
	}
	ed.reconcile(&root, time.Now())
	if _, ok := ed.get(5); !ok {
		t.Fatal("unsent edit was dropped")
	}
	other := xrenderNode(6, "textbox")
	other.Value = "新值"
	if got := xrenderFieldValue(ed, &other); got != "新值" {
		t.Fatalf("node without edit = %q", got)
	}
}

func TestXrenderEditReconcile(t *testing.T) {
	ed := newXrenderEdits(nil)
	ed.set(5, "改过")
	ed.flush(5)
	root := xrenderNode(1, "vbox")
	field := xrenderNode(5, "textbox")
	field.Value = "改过"
	root.Children = []xpi.ViewNode{field}
	ed.reconcile(&root, time.Now())
	if _, ok := ed.get(5); ok {
		t.Fatal("settled edit was kept")
	}

	ed.set(5, "改过")
	ed.flush(5)
	field.Value = "别的"
	root.Children = []xpi.ViewNode{field}
	ed.reconcile(&root, time.Now())
	if _, ok := ed.get(5); !ok {
		t.Fatal("pending edit was dropped early")
	}
	ed.reconcile(&root, time.Now().Add(2*xrenderEditSettle))
	if _, ok := ed.get(5); ok {
		t.Fatal("stale edit was kept")
	}

	ed.set(7, "没了")
	ed.flush(7)
	ed.reconcile(&root, time.Now())
	if _, ok := ed.get(7); ok {
		t.Fatal("edit of a missing node was kept")
	}
}

func TestXrenderEditDebounce(t *testing.T) {
	var mu sync.Mutex
	var got []string
	ed := newXrenderEdits(func(id int, value string) {
		mu.Lock()
		got = append(got, value)
		mu.Unlock()
	})
	ed.delay = 50 * time.Millisecond
	ed.set(3, "a")
	ed.set(3, "ab")
	ed.set(3, "abc")
	if !xrenderWait(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) > 0
	}) {
		t.Fatal("no SetValue sent")
	}
	time.Sleep(120 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != "abc" {
		t.Fatalf("sent = %v", got)
	}
}

func TestXrenderEditStaleTimerIgnored(t *testing.T) {
	var mu sync.Mutex
	var got []string
	ed := newXrenderEdits(func(id int, value string) {
		mu.Lock()
		got = append(got, value)
		mu.Unlock()
	})
	ed.delay = time.Hour
	t.Cleanup(ed.stop)

	ed.set(3, "ab")
	ed.mu.Lock()
	staleGen := ed.vals[3].gen
	ed.mu.Unlock()

	ed.set(3, "abc")
	ed.flushGen(3, staleGen)

	mu.Lock()
	if len(got) != 0 {
		mu.Unlock()
		t.Fatalf("stale timer flushed early: %v", got)
	}
	mu.Unlock()

	ed.flush(3)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != "abc" {
		t.Fatalf("sent = %v, want [abc]", got)
	}
}

type xrenderFakeView struct {
	mu          sync.Mutex
	root        *xpi.ViewNode
	delay       time.Duration
	onChange    func()
	closed      bool
	snaps       int
	active      int
	maxActive   int
	sets        int
	snapEntered chan int
	snapRelease <-chan struct{}
}

func (f *xrenderFakeView) Snapshot(ctx context.Context) (*xpi.ViewNode, error) {
	f.mu.Lock()
	f.active++
	if f.active > f.maxActive {
		f.maxActive = f.active
	}
	f.snaps++
	n := f.snaps
	root := f.root
	entered := f.snapEntered
	release := f.snapRelease
	f.mu.Unlock()
	if entered != nil {
		entered <- n
	}
	if n == 1 && release != nil {
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	f.active--
	f.mu.Unlock()
	return root, nil
}

func (f *xrenderFakeView) SetValue(ctx context.Context, nodeID int, value string, checked bool) error {
	f.mu.Lock()
	f.sets++
	f.mu.Unlock()
	return nil
}

func (f *xrenderFakeView) Command(ctx context.Context, nodeID int) error { return nil }

func (f *xrenderFakeView) OnChange(fn func()) {
	f.mu.Lock()
	f.onChange = fn
	f.mu.Unlock()
}

func (f *xrenderFakeView) Close(ctx context.Context) error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func (f *xrenderFakeView) fire() {
	f.mu.Lock()
	fn := f.onChange
	f.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (f *xrenderFakeView) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *xrenderFakeView) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snaps, f.maxActive
}

func TestXrenderHostCloseStopsRepaint(t *testing.T) {
	root := xrenderNode(1, "vbox")
	root.Children = []xpi.ViewNode{xrenderNode(2, "canvas")}
	f := &xrenderFakeView{root: &root}
	var repaints atomic.Int64
	h := newPluginViewHost(nil, func() { repaints.Add(1) })
	h.attach(f)
	if !xrenderWait(t, func() bool { return repaints.Load() > 0 }) {
		t.Fatal("no repaint after attach")
	}
	if h.Unsupported() != 1 {
		t.Fatalf("unsupported = %d", h.Unsupported())
	}
	h.Close()
	before := repaints.Load()
	f.fire()
	time.Sleep(50 * time.Millisecond)
	if got := repaints.Load(); got != before {
		t.Fatalf("repaint after close: %d -> %d", before, got)
	}
	if h.Root() != nil {
		t.Fatal("root kept after close")
	}
	h.Close()
	if !xrenderWait(t, f.isClosed) {
		t.Fatal("view not closed")
	}
}

func TestXrenderHostSnapshotSerialized(t *testing.T) {
	root := xrenderNode(1, "vbox")
	root.Children = []xpi.ViewNode{xrenderNode(2, "label")}
	entered := make(chan int, 8)
	release := make(chan struct{})
	var releaseOnce sync.Once
	doRelease := func() { releaseOnce.Do(func() { close(release) }) }
	defer doRelease()

	f := &xrenderFakeView{
		root:        &root,
		delay:       10 * time.Millisecond,
		snapEntered: entered,
		snapRelease: release,
	}
	var repaints atomic.Int64
	h := newPluginViewHost(nil, func() { repaints.Add(1) })
	defer h.Close()
	h.attach(f)
	select {
	case n := <-entered:
		if n != 1 {
			t.Fatalf("first snapshot = %d, want 1", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first snapshot did not start")
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.changed()
		}()
	}
	wg.Wait()
	doRelease()
	select {
	case n := <-entered:
		if n != 2 {
			t.Fatalf("second snapshot = %d, want 2", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("changes were not followed by another snapshot")
	}
	if !xrenderWait(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return !h.running && !h.dirty
	}) {
		t.Fatal("second snapshot did not settle")
	}
	snaps, maxActive := f.counts()
	if maxActive != 1 {
		t.Fatalf("snapshots overlapped: %d active", maxActive)
	}
	if snaps != 2 {
		t.Fatalf("snapshots = %d, want 2", snaps)
	}
}

func TestXrenderHostSetValue(t *testing.T) {
	root := xrenderNode(1, "vbox")
	f := &xrenderFakeView{root: &root}
	h := newPluginViewHost(nil, func() {})
	if !xrenderWait(t, func() bool {
		h.attach(f)
		return true
	}) {
		t.Fatal("attach failed")
	}
	h.setValue(4, "值", true)
	h.command(4)
	if !xrenderWait(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.sets == 1
	}) {
		t.Fatal("SetValue was not called")
	}
	h.Close()
	h.setValue(5, "关掉以后", false)
	time.Sleep(30 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sets != 1 {
		t.Fatalf("SetValue after close = %d", f.sets)
	}
}

func xrenderEveryWidget() *xpi.ViewNode {
	root := xrenderNode(1, "vbox")
	check := xrenderAttrNode(2, "checkbox", "label", "启用同步")
	check.Checked = true
	group := xrenderNode(3, "radiogroup")
	group.Value = "b"
	ra := xrenderAttrNode(4, "radio", "label", "甲")
	ra.Value = "a"
	rb := xrenderAttrNode(5, "radio", "label", "乙")
	rb.Value = "b"
	group.Children = []xpi.ViewNode{ra, rb}
	loose := xrenderAttrNode(6, "input", "type", "radio", "name", "g", "label", "丙")
	loose.Value = "c"
	sel := xrenderNode(7, "menulist")
	sel.Value = "y"
	ox := xrenderAttrNode(8, "menuitem", "label", "选项一")
	ox.Value = "x"
	oy := xrenderAttrNode(9, "menuitem", "label", "选项二")
	oy.Value = "y"
	sel.Children = []xpi.ViewNode{ox, oy}
	text := xrenderAttrNode(10, "input", "type", "text")
	text.Value = "单行"
	pass := xrenderAttrNode(11, "input", "type", "password")
	area := xrenderAttrNode(12, "textbox", "multiline", "true")
	area.Value = "多行"
	btn := xrenderAttrNode(13, "button", "label", "测试连接")
	off := xrenderAttrNode(14, "checkbox", "label", "停用项")
	off.Disabled = true
	link := xrenderAttrNode(15, "a", "href", "https://example.com")
	link.Text = "说明"
	table := xrenderNode(16, "table")
	tr := xrenderNode(17, "tr")
	th := xrenderNode(18, "th")
	th.Text = "列名"
	td := xrenderNode(19, "td")
	td.Text = "格子"
	tr.Children = []xpi.ViewNode{th, td}
	table.Children = []xpi.ViewNode{tr}
	list := xrenderNode(20, "richlistbox")
	li := xrenderAttrNode(21, "richlistitem", "label", "列表项")
	list.Children = []xpi.ViewNode{li}
	row := xrenderNode(22, "hbox")
	row.Children = []xpi.ViewNode{xrenderAttrNode(23, "checkbox", "label", "行内勾选"), xrenderAttrNode(24, "button", "label", "行内按钮")}
	root.Children = []xpi.ViewNode{check, group, loose, sel, text, pass, area, btn, off, link, table, list, row}
	return &root
}

func TestXrenderRendersEveryWidgetInTester(t *testing.T) {
	f := &xrenderFakeView{root: xrenderEveryWidget()}
	h := newPluginViewHost(nil, func() {})
	h.attach(f)
	defer h.Close()
	if !xrenderWait(t, func() bool { return h.Root() != nil }) {
		t.Fatal("snapshot not loaded")
	}
	a := &App{}
	tt := newV1Tester(t, func() {
		a.renderPluginView(themeSnap(ui.Current()), h)
	}, 640, 900)
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"启用同步", "甲", "乙", "丙", "测试连接", "停用项", "说明", "列名", "格子", "列表项", "行内按钮"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("测试连接"); err != nil {
		t.Fatalf("click button: %v", err)
	}
	tt.Frame()
	if err := tt.Click("启用同步"); err != nil {
		t.Fatalf("click checkbox: %v", err)
	}
	tt.Frame()
	if !xrenderWait(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.sets >= 1
	}) {
		t.Fatal("checkbox click did not reach SetValue")
	}
}
