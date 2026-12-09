package wordint

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type cmdDocument struct {
	*fakeDocument

	cursor    Field
	canInsert *bool

	cleanupN  atomic.Int32
	completeN atomic.Int32
	closeN    atomic.Int32
}

func CmdFakeDoc() *cmdDocument {
	return &cmdDocument{fakeDocument: FakeDocNew()}
}

func (d *cmdDocument) CursorInField(fieldType string) (Field, error) { return d.cursor, nil }

func (d *cmdDocument) CanInsertField(fieldType string) (bool, error) {
	if d.canInsert == nil {
		return true, nil
	}
	return *d.canInsert, nil
}

func (d *cmdDocument) Cleanup() error { d.cleanupN.Add(1); return nil }

func (d *cmdDocument) Complete() error { d.completeN.Add(1); return nil }

func (d *cmdDocument) Close() { d.closeN.Add(1) }

type cmdOpen struct {
	agent    string
	document string
}

type cmdOpener struct {
	mu    sync.Mutex
	docs  []Document
	calls []cmdOpen
	fn    func(agent, document string) (Document, error)
}

func (o *cmdOpener) Open(agent, document string) (Document, error) {
	o.mu.Lock()
	o.calls = append(o.calls, cmdOpen{agent: agent, document: document})
	fn := o.fn
	var doc Document
	if len(o.docs) > 0 {
		doc = o.docs[0]
		if len(o.docs) > 1 {
			o.docs = o.docs[1:]
		}
	}
	o.mu.Unlock()
	if fn != nil {
		return fn(agent, document)
	}
	if doc == nil {
		return nil, errors.New("cmdOpener: 没有文档")
	}
	return doc, nil
}

func (o *cmdOpener) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.calls)
}

type cmdDialogs struct {
	*fakeDialogs

	mu         sync.Mutex
	calls      []CitationDialogRequest
	citationFn func(ctx context.Context, req CitationDialogRequest) ([]CitationDialogItem, bool, error)
	panicPrefs bool
}

func (d *cmdDialogs) Citation(ctx context.Context, req CitationDialogRequest) ([]CitationDialogItem, bool, error) {
	d.mu.Lock()
	d.calls = append(d.calls, req)
	fn := d.citationFn
	d.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return nil, false, nil
}

func (d *cmdDialogs) DocPrefs(ctx context.Context, cur DocPrefs, first bool) (DocPrefs, bool, error) {
	d.prefsCalls++
	d.prefsFirst = append(d.prefsFirst, first)
	d.prefsCur = append(d.prefsCur, cur)
	if d.panicPrefs {
		panic("cmdDialogs: boom")
	}
	return d.prefs, d.prefsOK, nil
}

func (d *cmdDialogs) citationCalls() []CitationDialogRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]CitationDialogRequest(nil), d.calls...)
}

type cmdReported struct {
	command string
	err     error
}

type cmdErrors struct {
	mu   sync.Mutex
	list []cmdReported
}

func (e *cmdErrors) add(command string, err error) {
	e.mu.Lock()
	e.list = append(e.list, cmdReported{command: command, err: err})
	e.mu.Unlock()
}

func (e *cmdErrors) snapshot() []cmdReported {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]cmdReported(nil), e.list...)
}

type cmdEnv struct {
	svc  *Service
	docs []*cmdDocument
	lib  *fakeLibrary
	rend *fakeRenderer
	dlgs *cmdDialogs
	open *cmdOpener
	errs *cmdErrors
}

func CmdEnv(t *testing.T, docs ...*cmdDocument) *cmdEnv {
	t.Helper()
	env := &cmdEnv{
		docs: docs,
		lib:  &fakeLibrary{},
		rend: &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}},
		dlgs: &cmdDialogs{fakeDialogs: &fakeDialogs{
			prefs:   DocPrefs{StyleID: "s1", Locale: "zh-CN", FieldType: FieldTypeField},
			prefsOK: true,
		}},
		errs: &cmdErrors{},
	}
	env.open = &cmdOpener{}
	for _, d := range docs {
		env.open.docs = append(env.open.docs, d)
	}
	deps := Deps{
		Opener:       env.open,
		Library:      env.lib,
		Renderer:     env.rend,
		Dialogs:      env.dlgs,
		DefaultStyle: func() (string, string) { return "s1", "zh-CN" },
		OnError:      env.errs.add,
	}
	env.svc = NewService(deps)
	t.Cleanup(env.svc.Close)
	return env
}

func (e *cmdEnv) doc() *cmdDocument { return e.docs[0] }

func (e *cmdEnv) exec(command string) { e.svc.Exec("fake", command, "doc1", "0") }

func (e *cmdEnv) closes() int32 {
	var n int32
	for _, d := range e.docs {
		n += d.closeN.Load()
	}
	return n
}

func (e *cmdEnv) waitCloses(t *testing.T, want int32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if e.closes() >= want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("等待 %d 条命令结束超时，当前 %d", want, e.closes())
}

func CmdItem(id int64, key string, uris ...string) *Item {
	it := FakeLibItem(id, key, uris...)
	it.CSL = map[string]any{
		"id":    id,
		"type":  "book",
		"title": "书名" + key,
		"author": []any{
			map[string]any{"family": "张三"},
			map[string]any{"family": "李四"},
		},
		"issued":          map[string]any{"date-parts": []any{[]any{2020}}},
		"container-title": "论文集",
	}
	return it
}

func TestCmdAddCitationNewDocument(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	env.dlgs.citationFn = func(context.Context, CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		return []CitationDialogItem{{ItemID: 11}}, true, nil
	}

	env.exec("addCitation")
	env.waitCloses(t, 1)

	if env.dlgs.prefsCalls != 1 {
		t.Fatalf("DocPrefs 调用 %d 次，期望 1", env.dlgs.prefsCalls)
	}
	calls := env.dlgs.citationCalls()
	if len(calls) != 1 {
		t.Fatalf("Citation 对话框调用 %d 次，期望 1", len(calls))
	}
	if len(calls[0].Items) != 0 || calls[0].Editing {
		t.Fatalf("对话框请求 = %+v，期望空列表且非编辑", calls[0])
	}
	fields, _ := doc.Fields(FieldTypeField)
	if len(fields) != 1 {
		t.Fatalf("字段数 = %d，期望 1", len(fields))
	}
	ff := fields[0].(*fakeField)
	fc, err := DecodeFieldCode(ff.code)
	if err != nil {
		t.Fatalf("解码字段代码: %v", err)
	}
	if fc.Kind != FieldCitation || fc.Citation == nil {
		t.Fatalf("字段类型 = %v，期望引文", fc.Kind)
	}
	if len(fc.Citation.CitationItems) != 1 {
		t.Fatalf("引文条目数 = %d，期望 1", len(fc.Citation.CitationItems))
	}
	ci := fc.Citation.CitationItems[0]
	if len(ci.URIs) != 1 || ci.URIs[0] != uri {
		t.Fatalf("条目 URIs = %v", ci.URIs)
	}
	if ci.ItemData["title"] != "书名AAA" {
		t.Fatalf("条目 itemData = %v", ci.ItemData)
	}
	if ff.text != "(11)" {
		t.Fatalf("字段文本 = %q，期望 (11)", ff.text)
	}
	if ff.setCodeCalls == 0 || ff.setTextCalls == 0 {
		t.Fatalf("SetCode/SetText 调用 = %d/%d", ff.setCodeCalls, ff.setTextCalls)
	}
	if len(doc.alerts) != 0 {
		t.Fatalf("弹窗 = %+v，期望没有", doc.alerts)
	}
	if len(doc.dataWrites) == 0 || !strings.Contains(doc.data, "s1") {
		t.Fatalf("文档设置没有写入: %q", doc.data)
	}
	if got := env.errs.snapshot(); len(got) != 0 {
		t.Fatalf("OnError = %+v", got)
	}
}

func TestCmdAddCitationCancelDeletesField(t *testing.T) {
	doc := CmdFakeDoc()
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}
	env.dlgs.citationFn = func(context.Context, CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		return nil, false, nil
	}

	env.exec("addCitation")
	env.waitCloses(t, 1)

	if len(doc.fields) != 1 {
		t.Fatalf("字段数 = %d，期望 1", len(doc.fields))
	}
	if !doc.fields[0].deleted {
		t.Fatal("取消后新字段没有被删除")
	}
	if len(doc.alerts) != 0 {
		t.Fatalf("取消不应该弹窗: %+v", doc.alerts)
	}
	if got := env.errs.snapshot(); len(got) != 0 {
		t.Fatalf("取消不应该调 OnError: %+v", got)
	}
}

func TestCmdEditCitationChangesLocator(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	env.rend.fn = func(req RenderRequest) (*RenderResult, error) {
		res := &RenderResult{Clusters: map[string]string{}}
		for _, c := range req.Clusters {
			parts := make([]string, 0, len(c.Items))
			for _, it := range c.Items {
				p := it.ID
				if it.Locator != "" {
					p += ":" + it.Locator
				}
				parts = append(parts, p)
			}
			res.Clusters[c.ID] = "(" + strings.Join(parts, "; ") + ")"
		}
		return res, nil
	}
	cd := SessionTestCitationData("c1", "(11)", "(11)", SessionTestItemData([]string{uri}))
	field := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, cd), "(11)")
	doc.cursor = field
	env.dlgs.citationFn = func(_ context.Context, req CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		if !req.Editing {
			t.Error("对话框 Editing = false，期望 true")
		}
		if len(req.Items) != 1 || req.Items[0].Ref != "0" || req.Items[0].ItemID != 11 {
			t.Errorf("对话框条目 = %+v", req.Items)
		}
		return []CitationDialogItem{{Ref: "0", ItemID: 11, Locator: "42", Label: "page"}}, true, nil
	}

	env.exec("editCitation")
	env.waitCloses(t, 1)

	fc, err := DecodeFieldCode(field.code)
	if err != nil {
		t.Fatalf("解码字段代码: %v", err)
	}
	if fc.Kind != FieldCitation || fc.Citation == nil {
		t.Fatalf("字段类型 = %v", fc.Kind)
	}
	if fc.Citation.CitationID != "c1" {
		t.Fatalf("citationID = %q，期望沿用 c1", fc.Citation.CitationID)
	}
	ci := fc.Citation.CitationItems[0]
	if ci.Locator != "42" || ci.Label != "page" {
		t.Fatalf("locator/label = %q/%q", ci.Locator, ci.Label)
	}
	if field.text != "(11:42)" {
		t.Fatalf("字段文本 = %q，期望 (11:42)", field.text)
	}
	if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
		t.Fatalf("不应该报错: alerts=%+v errors=%+v", doc.alerts, env.errs.snapshot())
	}
}

func TestCmdEditCitationInBibliographyAlerts(t *testing.T) {
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc)
	bib := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestBibCode(t, &BibliographyData{}), "条目")
	doc.cursor = bib

	env.exec("editCitation")
	env.waitCloses(t, 1)

	if len(doc.alerts) != 1 {
		t.Fatalf("弹窗数 = %d，期望 1", len(doc.alerts))
	}
	if !strings.Contains(doc.alerts[0].text, "参考文献") {
		t.Fatalf("弹窗文本 = %q", doc.alerts[0].text)
	}
	if doc.alerts[0].icon != DialogIconStop || doc.alerts[0].buttons != DialogButtonsOK {
		t.Fatalf("弹窗图标/按钮 = %d/%d", doc.alerts[0].icon, doc.alerts[0].buttons)
	}
	if len(env.dlgs.citationCalls()) != 0 {
		t.Fatal("不应该打开引文对话框")
	}
	if got := env.errs.snapshot(); len(got) != 0 {
		t.Fatalf("UserError 不应该调 OnError: %+v", got)
	}
}

func TestCmdAddBibliographyInsertsAndWritesText(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	cd := SessionTestCitationData("c1", "(11)", "(11)", SessionTestItemData([]string{uri}))
	FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, cd), "(11)")

	env.exec("addBibliography")
	env.waitCloses(t, 1)

	if len(doc.fields) != 2 {
		t.Fatalf("字段数 = %d，期望 2", len(doc.fields))
	}
	bib := doc.fields[1]
	fc, err := DecodeFieldCode(bib.code)
	if err != nil {
		t.Fatalf("解码参考文献代码: %v", err)
	}
	if fc.Kind != FieldBibliography {
		t.Fatalf("字段类型 = %v，期望参考文献", fc.Kind)
	}
	if bib.setTextCalls == 0 {
		t.Fatal("参考文献字段没有写文本")
	}
	if !strings.Contains(bib.text, "条目11") {
		t.Fatalf("参考文献文本 = %q", bib.text)
	}
	if len(doc.bibStyles) != 1 {
		t.Fatalf("SetBibliographyStyle 调用 %d 次，期望 1", len(doc.bibStyles))
	}
	if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
		t.Fatalf("不应该报错: alerts=%+v errors=%+v", doc.alerts, env.errs.snapshot())
	}
}

func TestCmdAddEditBibliographySecondCallEdits(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	cd := SessionTestCitationData("c1", "(11)", "(11)", SessionTestItemData([]string{uri}))
	FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, cd), "(11)")

	env.exec("addEditBibliography")
	env.waitCloses(t, 1)
	if env.dlgs.editCalls != 0 {
		t.Fatalf("第一次不应该打开编辑对话框，调用 %d 次", env.dlgs.editCalls)
	}
	if len(doc.fields) != 2 {
		t.Fatalf("字段数 = %d，期望 2", len(doc.fields))
	}

	env.dlgs.editResult = []BibEditEntry{{ID: "11", Text: "条目11", Custom: "自定义条目"}}
	env.dlgs.editOK = true
	env.exec("addEditBibliography")
	env.waitCloses(t, 2)

	if env.dlgs.editCalls != 1 {
		t.Fatalf("第二次编辑对话框调用 %d 次，期望 1", env.dlgs.editCalls)
	}
	if len(doc.fields) != 2 {
		t.Fatalf("第二次后字段数 = %d，期望 2", len(doc.fields))
	}
	bib := doc.fields[1]
	if !strings.Contains(bib.text, "自定义条目") {
		t.Fatalf("参考文献文本 = %q", bib.text)
	}
	fc, err := DecodeFieldCode(bib.code)
	if err != nil {
		t.Fatalf("解码参考文献代码: %v", err)
	}
	if fc.Bibliography == nil || len(fc.Bibliography.Custom) != 1 {
		t.Fatalf("参考文献自定义条目 = %+v", fc.Bibliography)
	}
	if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
		t.Fatalf("不应该报错: alerts=%+v errors=%+v", doc.alerts, env.errs.snapshot())
	}
}

func TestCmdRefreshOnlyUpdatesChanged(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	same := SessionTestCitationData("", "(11)", "(11)", SessionTestItemData([]string{uri}))
	f1 := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, same), "(11)")
	stale := SessionTestCitationData("", "(99)", "旧", SessionTestItemData([]string{uri}))
	f2 := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, stale), "旧")

	env.exec("refresh")
	env.waitCloses(t, 1)

	if f1.setTextCalls != 0 {
		t.Fatalf("未变化的引文重写了 %d 次", f1.setTextCalls)
	}
	if f2.setTextCalls == 0 {
		t.Fatal("变化的引文没有重写")
	}
	if f2.text != "(11)" {
		t.Fatalf("字段文本 = %q，期望 (11)", f2.text)
	}
	if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
		t.Fatalf("不应该报错: alerts=%+v errors=%+v", doc.alerts, env.errs.snapshot())
	}
}

func TestCmdRemoveCodes(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	cd := SessionTestCitationData("c1", "(11)", "(11)", SessionTestItemData([]string{uri}))
	f1 := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, cd), "(11)")
	f2 := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, cd), "(11)")
	doc.answers = []int{0}

	env.exec("removeCodes")
	env.waitCloses(t, 1)

	if len(doc.alerts) != 1 || !strings.Contains(doc.alerts[0].text, "代码") {
		t.Fatalf("确认弹窗 = %+v", doc.alerts)
	}
	if !f1.removedCode || !f2.removedCode {
		t.Fatalf("字段代码没有删除: %v/%v", f1.removedCode, f2.removedCode)
	}
	if len(env.errs.snapshot()) != 0 {
		t.Fatalf("OnError = %+v", env.errs.snapshot())
	}
}

func TestCmdSetDocPrefs(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	env.dlgs.prefs = DocPrefs{StyleID: "s2", Locale: "zh-CN", FieldType: FieldTypeField}
	cd := SessionTestCitationData("c1", "(11)", "(11)", SessionTestItemData([]string{uri}))
	field := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, cd), "(11)")

	env.exec("setDocPrefs")
	env.waitCloses(t, 1)

	if env.dlgs.prefsCalls != 1 {
		t.Fatalf("DocPrefs 调用 %d 次，期望 1", env.dlgs.prefsCalls)
	}
	if env.dlgs.prefsFirst[0] {
		t.Fatal("已有文档不应该当作首次设置")
	}
	if !strings.Contains(doc.data, "s2") {
		t.Fatalf("文档设置没有更新: %q", doc.data)
	}
	if field.setTextCalls == 0 {
		t.Fatal("换样式后引文文本没有重写")
	}
	if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
		t.Fatalf("不应该报错: alerts=%+v errors=%+v", doc.alerts, env.errs.snapshot())
	}
}

func TestCmdSetDocPrefsTogglesBidirectionalLinks(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	env.dlgs.prefs = DocPrefs{
		StyleID:            "s1",
		Locale:             "zh-CN",
		FieldType:          FieldTypeField,
		DelayUpdates:       true,
		BidirectionalLinks: true,
	}
	cd := SessionTestCitationData("c1", "(11)", "(11)", SessionTestItemData([]string{uri}))
	field := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, cd), "(11)")

	env.exec("setDocPrefs")
	env.waitCloses(t, 1)

	if !strings.Contains(doc.data, `"bidirectionalLinks":true`) {
		t.Fatalf("文档设置未保存 bidirectionalLinks: %q", doc.data)
	}
	if field.setTextCalls == 0 {
		t.Fatal("开启双向链接后引文文本应该立即重写")
	}
	if len(env.rend.requests) == 0 || !env.rend.requests[len(env.rend.requests)-1].LinkCitations {
		t.Fatalf("RenderRequest 未传递 LinkCitations=true: %+v", env.rend.requests)
	}
}

func TestCmdUnknownAndUnsupportedCommands(t *testing.T) {
	doc := CmdFakeDoc()
	env := CmdEnv(t, doc)

	env.exec("frobnicate")
	env.waitCloses(t, 1)
	if len(doc.alerts) != 1 {
		t.Fatalf("弹窗数 = %d，期望 1", len(doc.alerts))
	}
	if !strings.Contains(doc.alerts[0].text, "不认识的命令") || !strings.Contains(doc.alerts[0].text, "frobnicate") {
		t.Fatalf("弹窗文本 = %q", doc.alerts[0].text)
	}

	env.exec("addAnnotation")
	env.waitCloses(t, 2)
	if len(doc.alerts) != 2 {
		t.Fatalf("弹窗数 = %d，期望 2", len(doc.alerts))
	}
	if !strings.Contains(doc.alerts[1].text, "暂时还不支持") {
		t.Fatalf("弹窗文本 = %q", doc.alerts[1].text)
	}
	if got := env.errs.snapshot(); len(got) != 0 {
		t.Fatalf("UserError 不应该调 OnError: %+v", got)
	}
}

func CmdCloseOnce(ch chan struct{}) func() {
	var once sync.Once
	return func() { once.Do(func() { close(ch) }) }
}

func TestCmdSerialCommands(t *testing.T) {
	d1 := CmdFakeDoc()
	d2 := CmdFakeDoc()
	env := CmdEnv(t, d1, d2)
	env.lib.items = []*Item{CmdItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	env.dlgs.citationFn = func(context.Context, CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		once.Do(func() { close(entered) })
		<-release
		return []CitationDialogItem{{ItemID: 11}}, true, nil
	}
	releaseFn := CmdCloseOnce(release)
	defer releaseFn()

	env.exec("addCitation")
	<-entered
	env.exec("addCitation")
	time.Sleep(50 * time.Millisecond)
	if got := env.open.count(); got != 1 {
		t.Fatalf("第一条命令没结束时已经打开了 %d 个文档", got)
	}
	releaseFn()
	env.waitCloses(t, 2)
	if got := env.open.count(); got != 2 {
		t.Fatalf("打开文档 %d 次，期望 2", got)
	}
	if len(d1.fields) != 1 || len(d2.fields) != 1 {
		t.Fatalf("字段数 = %d/%d，期望各 1", len(d1.fields), len(d2.fields))
	}
	if got := env.errs.snapshot(); len(got) != 0 {
		t.Fatalf("OnError = %+v", got)
	}
}

func TestCmdQueueFullDropsCommand(t *testing.T) {
	doc := CmdFakeDoc()
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	env.dlgs.citationFn = func(context.Context, CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		once.Do(func() { close(entered) })
		<-release
		return []CitationDialogItem{{ItemID: 11}}, true, nil
	}
	releaseFn := CmdCloseOnce(release)
	defer releaseFn()

	env.exec("addCitation")
	<-entered
	for i := 0; i < serviceQueueSize+1; i++ {
		env.exec("addCitation")
	}
	reported := env.errs.snapshot()
	if len(reported) != 1 {
		t.Fatalf("OnError 调用 %d 次，期望 1", len(reported))
	}
	if !strings.Contains(reported[0].err.Error(), "队列") || reported[0].command != "addCitation" {
		t.Fatalf("OnError = %+v", reported[0])
	}
	releaseFn()
	env.waitCloses(t, int32(serviceQueueSize+1))
}

func TestCmdCloseWaitsForCurrentCommand(t *testing.T) {
	doc := CmdFakeDoc()
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	env.dlgs.citationFn = func(context.Context, CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		once.Do(func() { close(entered) })
		<-release
		return []CitationDialogItem{{ItemID: 11}}, true, nil
	}
	releaseFn := CmdCloseOnce(release)
	defer releaseFn()

	env.exec("addCitation")
	<-entered
	closed := make(chan struct{})
	go func() {
		env.svc.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Close 在命令结束前就返回了")
	case <-time.After(100 * time.Millisecond):
	}
	releaseFn()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close 没有在命令结束后返回")
	}
	if doc.closeN.Load() != 1 {
		t.Fatalf("文档 Close 调用 %d 次，期望 1", doc.closeN.Load())
	}
	env.exec("addCitation")
	time.Sleep(20 * time.Millisecond)
	if got := env.open.count(); got != 1 {
		t.Fatalf("Close 之后命令仍然执行，打开文档 %d 次", got)
	}
}

func TestCmdPanicIsRecovered(t *testing.T) {
	doc := CmdFakeDoc()
	env := CmdEnv(t, doc)
	env.dlgs.panicPrefs = true

	env.exec("addCitation")
	env.waitCloses(t, 1)

	if doc.cleanupN.Load() != 1 || doc.completeN.Load() != 1 || doc.closeN.Load() != 1 {
		t.Fatalf("清理调用 = cleanup %d complete %d close %d",
			doc.cleanupN.Load(), doc.completeN.Load(), doc.closeN.Load())
	}
	if len(doc.alerts) != 1 {
		t.Fatalf("弹窗数 = %d，期望 1", len(doc.alerts))
	}
	if !strings.Contains(doc.alerts[0].text, "Gotero 出错了") || !strings.Contains(doc.alerts[0].text, "boom") {
		t.Fatalf("弹窗文本 = %q", doc.alerts[0].text)
	}
	reported := env.errs.snapshot()
	if len(reported) != 1 || reported[0].command != "addCitation" {
		t.Fatalf("OnError = %+v", reported)
	}
	var want *UserError
	if errors.As(reported[0].err, &want) {
		t.Fatal("panic 不应该当作 UserError")
	}
}

func CmdDelayedDocData(t *testing.T) string {
	t.Helper()
	d := &DocumentData{
		Prefs: DocPrefs{
			StyleID:      "s1",
			Locale:       "zh-CN",
			FieldType:    FieldTypeField,
			DelayUpdates: true,
		},
		HasBib:  true,
		Version: 4,
	}
	out, err := d.Serialize()
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	return out
}

func TestCmdAddCitationDelayedUpdates(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	doc.data = CmdDelayedDocData(t)
	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	env.dlgs.citationFn = func(context.Context, CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		return []CitationDialogItem{{ItemID: 11}}, true, nil
	}

	env.exec("addCitation")
	env.waitCloses(t, 1)

	fields, _ := doc.Fields(FieldTypeField)
	if len(fields) != 1 {
		t.Fatalf("字段数 = %d，期望 1", len(fields))
	}
	ff := fields[0].(*fakeField)
	if !strings.Contains(ff.text, "uldash") || !strings.Contains(ff.text, "(11)") {
		t.Fatalf("延迟更新文本 = %q", ff.text)
	}
	fc, err := DecodeFieldCode(ff.code)
	if err != nil {
		t.Fatalf("解码字段代码: %v", err)
	}
	if fc.Kind != FieldCitation || len(fc.Citation.CitationItems) != 1 {
		t.Fatalf("字段 = %+v", fc)
	}
	if !strings.Contains(doc.data, `"delayCitationUpdates":true`) {
		t.Fatalf("文档设置没有写入: %q", doc.data)
	}
	if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
		t.Fatalf("不应该报错: alerts=%+v errors=%+v", doc.alerts, env.errs.snapshot())
	}
}
