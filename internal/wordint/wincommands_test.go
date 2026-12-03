package wordint

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type winOpLog struct {
	mu   sync.Mutex
	ops  []string
	args []string
}

func (l *winOpLog) add(op string, args ...string) {
	l.mu.Lock()
	l.ops = append(l.ops, op)
	l.args = append(l.args, args...)
	l.mu.Unlock()
}

func (l *winOpLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.ops...)
}

func (l *winOpLog) index(op string) int {
	for i, one := range l.list() {
		if one == op {
			return i
		}
	}
	return -1
}

func (l *winOpLog) indexLast(op string) int {
	last := -1
	for i, one := range l.list() {
		if one == op {
			last = i
		}
	}
	return last
}

func (l *winOpLog) mustBefore(t *testing.T, first, second string) {
	t.Helper()
	a, b := l.index(first), l.indexLast(second)
	if a < 0 {
		t.Fatalf("没有记录到 %q：%v", first, l.list())
	}
	if b < 0 {
		t.Fatalf("没有记录到 %q：%v", second, l.list())
	}
	if a > b {
		t.Fatalf("%q 应当在 %q 之前：%v", first, second, l.list())
	}
}

type winRecDoc struct {
	*fakeDocument
	log      *winOpLog
	inserts  []*fakeField
	noteType int
}

func winRecNewDoc() *winRecDoc {
	return &winRecDoc{fakeDocument: FakeDocNew(), log: &winOpLog{}}
}

func (d *winRecDoc) note(op string, args ...string) { d.log.add(op, args...) }

func (d *winRecDoc) Activate() error {
	d.note("Activate")
	return nil
}

func (d *winRecDoc) DisplayAlert(text string, icon, buttons int) (int, error) {
	d.note("DisplayAlert")
	return d.fakeDocument.DisplayAlert(text, icon, buttons)
}

func (d *winRecDoc) CanInsertField(fieldType string) (bool, error) {
	d.note("CanInsertField")
	return d.fakeDocument.CanInsertField(fieldType)
}

func (d *winRecDoc) CursorInField(fieldType string) (Field, error) {
	d.note("CursorInField")
	return d.fakeDocument.CursorInField(fieldType)
}

func (d *winRecDoc) InsertField(fieldType string, noteType int) (Field, error) {
	d.note("InsertField")
	d.noteType = noteType
	f, err := d.fakeDocument.InsertField(fieldType, noteType)
	if err != nil {
		return nil, err
	}
	d.inserts = append(d.inserts, f.(*fakeField))
	return f, nil
}

func (d *winRecDoc) Fields(fieldType string) ([]Field, error) {
	d.note("Fields")
	return d.fakeDocument.Fields(fieldType)
}

func (d *winRecDoc) DocumentData() (string, error) {
	d.note("DocumentData")
	return d.fakeDocument.DocumentData()
}

func (d *winRecDoc) SetDocumentData(data string) error {
	d.note("SetDocumentData")
	return d.fakeDocument.SetDocumentData(data)
}

func (d *winRecDoc) Convert(fields []Field, toFieldType string, noteTypes []int) error {
	d.note("Convert")
	return d.fakeDocument.Convert(fields, toFieldType, noteTypes)
}

func (d *winRecDoc) SetBibliographyStyle(style BibStyle) error {
	d.note("SetBibliographyStyle")
	return d.fakeDocument.SetBibliographyStyle(style)
}

func (d *winRecDoc) InsertText(html string) error {
	d.note("InsertText")
	return d.fakeDocument.InsertText(html)
}

func (d *winRecDoc) Cleanup() error {
	d.note("Cleanup")
	return d.fakeDocument.Cleanup()
}

func (d *winRecDoc) Complete() error {
	d.note("Complete")
	return d.fakeDocument.Complete()
}

func (d *winRecDoc) Close() { d.note("Close") }

type winRecEnv struct {
	svc  *Service
	doc  *winRecDoc
	lib  *fakeLibrary
	rend *fakeRenderer
	dlgs *cmdDialogs
	errs *cmdErrors
	done chan struct{}
}

type winRecOpener struct {
	doc *winRecDoc
}

func (o *winRecOpener) Open(agent, document string) (Document, error) {
	if o.doc == nil {
		return nil, errors.New("winRecOpener: 没有文档")
	}
	return o.doc, nil
}

func winRecEnvNew(t *testing.T, doc *winRecDoc) *winRecEnv {
	t.Helper()
	env := &winRecEnv{
		doc:  doc,
		lib:  &fakeLibrary{},
		rend: &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}},
		dlgs: &cmdDialogs{fakeDialogs: &fakeDialogs{
			prefs:   DocPrefs{StyleID: "s1", Locale: "zh-CN", FieldType: FieldTypeField},
			prefsOK: true,
		}},
		errs: &cmdErrors{},
		done: make(chan struct{}, 8),
	}
	env.svc = NewService(Deps{
		Opener:       &winRecOpener{doc: doc},
		Library:      env.lib,
		Renderer:     env.rend,
		Dialogs:      env.dlgs,
		DefaultStyle: func() (string, string) { return "s1", "zh-CN" },
		OnError:      env.errs.add,
	})
	t.Cleanup(env.svc.Close)
	return env
}

func (e *winRecEnv) exec(command string) {
	e.svc.Exec("WinWord", command, `C:\文档.docx`, "1")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if e.doc.log.index("Close") >= 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	e.doc.log.add("TIMEOUT")
}

func TestWinCommandAddCitationSequence(t *testing.T) {
	doc := winRecNewDoc()
	env := winRecEnvNew(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}
	env.dlgs.citationFn = func(context.Context, CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		return []CitationDialogItem{{ItemID: 11}}, true, nil
	}

	env.exec("addCitation")

	ops := doc.log.list()
	if len(ops) == 0 {
		t.Fatal("没有记录到任何文档操作")
	}
	if got := env.errs.snapshot(); len(got) != 0 {
		t.Fatalf("命令出错：%+v（操作序列 %v）", got, ops)
	}
	doc.log.mustBefore(t, "CanInsertField", "InsertField")
	doc.log.mustBefore(t, "CursorInField", "InsertField")
	doc.log.mustBefore(t, "InsertField", "Fields")
	doc.log.mustBefore(t, "DocumentData", "SetDocumentData")
	doc.log.mustBefore(t, "SetDocumentData", "Cleanup")
	doc.log.mustBefore(t, "Cleanup", "Complete")
	doc.log.mustBefore(t, "Complete", "Close")

	if len(doc.inserts) != 1 {
		t.Fatalf("插入了 %d 个域，应为 1", len(doc.inserts))
	}
	if doc.inserts[0].setCodeCalls < 2 {
		t.Fatalf("新域应当先写 TEMP 再写正式代码，实际 SetCode %d 次（%v）", doc.inserts[0].setCodeCalls, ops)
	}
	if !strings.HasPrefix(doc.inserts[0].code, "ITEM CSL_CITATION") {
		t.Fatalf("最后写进去的域代码是 %q", doc.inserts[0].code)
	}
	if doc.inserts[0].text != "(11)" {
		t.Fatalf("域文字是 %q，应为 (11)", doc.inserts[0].text)
	}
	if doc.noteType != NoteNone {
		t.Fatalf("in-text 样式不该插到脚注里，实际 %d", doc.noteType)
	}
}

func TestWinCommandAddCitationNoteStyle(t *testing.T) {
	doc := winRecNewDoc()
	env := winRecEnvNew(t, doc)
	env.rend.info = StyleInfo{Class: "note", HasBibliography: true}
	env.dlgs.prefs = DocPrefs{StyleID: "s1", Locale: "zh-CN", FieldType: FieldTypeField, NoteType: NoteFootnote}
	env.lib.items = []*Item{CmdItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}
	env.dlgs.citationFn = func(context.Context, CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		return []CitationDialogItem{{ItemID: 11}}, true, nil
	}

	env.exec("addCitation")

	if got := env.errs.snapshot(); len(got) != 0 {
		t.Fatalf("命令出错：%+v（%v）", got, doc.log.list())
	}
	if len(doc.inserts) != 1 {
		t.Fatalf("插入了 %d 个域，应为 1", len(doc.inserts))
	}
	if doc.noteType != NoteFootnote {
		t.Fatalf("note 样式应当插脚注域，实际 %d（%v）", doc.noteType, doc.log.list())
	}
}

func TestWinCommandRefreshReadsBeforeWriting(t *testing.T) {
	doc := winRecNewDoc()
	FakeDocAddField(doc.fakeDocument, FieldTypeField, "ITEM CSL_CITATION {\"citationID\":\"abc\",\"properties\":{\"noteIndex\":0},\"citationItems\":[{\"id\":11,\"itemData\":{\"id\":11,\"title\":\"书名AAA\"}}]}", "(11)")
	env := winRecEnvNew(t, doc)

	env.exec("refresh")

	doc.log.mustBefore(t, "DocumentData", "Fields")
	doc.log.mustBefore(t, "Fields", "DocumentData")
	doc.log.mustBefore(t, "DocumentData", "Cleanup")
	if got := env.errs.snapshot(); len(got) != 0 {
		t.Fatalf("命令出错：%+v（%v）", got, doc.log.list())
	}
}

func TestWinCommandOpenErrorSurfaces(t *testing.T) {
	reported := make(chan error, 1)
	svc := NewService(Deps{
		Opener: openerFunc(func(agent, document string) (Document, error) {
			return nil, errors.New("wordint: Word 没有运行")
		}),
		OnError: func(command string, err error) {
			select {
			case reported <- err:
			default:
			}
		},
	})
	t.Cleanup(svc.Close)
	svc.Exec("WinWord", "refresh", `C:\文档.docx`, "1")
	select {
	case err := <-reported:
		var unshown *UnshownError
		if !errors.As(err, &unshown) {
			t.Fatalf("打开文档失败应当包成 UnshownError，实际 %T：%v", err, err)
		}
		if !strings.Contains(err.Error(), "没有运行") {
			t.Fatalf("错误信息丢了：%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("等待错误上报超时")
	}
}

type openerFunc func(agent, document string) (Document, error)

func (f openerFunc) Open(agent, document string) (Document, error) { return f(agent, document) }
