package app

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/icons"
	"gotero/internal/rtfscan"
	"gotero/internal/translate"
)

type importSignals struct {
	addID      *ui.Signal[string]
	addMsg     *ui.Signal[string]
	addBusy    *ui.Signal[bool]
	impOptsRev *ui.Signal[int]
	mergeRev   *ui.Signal[int]
	expRev     *ui.Signal[int]
	fieldsRev  *ui.Signal[int]
	uriRev     *ui.Signal[int]
	rowOver    *ui.Signal[int64]
	navOver    *ui.Signal[string]
	zoneOver   *ui.Signal[bool]
	force      *ui.Signal[string]
}

type importState struct {
	sigOnce sync.Once
	s       *importSignals

	translator func(ctx context.Context) (translate.Translator, func(), error)
	quote      func(ctx context.Context, items []map[string]any, citation bool) (*cite.Content, error)
	bibQuote   func(ctx context.Context, items []map[string]any, styleID string, citation bool) (*cite.Content, error)
	rtfDoc     func(ctx context.Context, styleID, locale, displayAs string, items []map[string]any, citations []rtfscan.Citation, keys map[string]string, note bool, content string) (string, error)
	clip       func(cite.Content) error
	reveal     func(string)
	openDlg    func(mygo.OpenDialogOptions) ([]string, error)
	saveDlg    func(mygo.SaveDialogOptions) (string, error)
	clipText   func() string

	wg      bgGroup
	mu      sync.Mutex
	queue   []func()
	force   string
	rowPrev int64
	rowCur  int64
	navPrev string
	navCur  string
	zone    bool

	exp    *exportDialog
	expWin *mygo.Window
	fields *bibFieldsEditor
	uri    *uriDialog
	uriWin *mygo.Window

	impOpts    *importOptionsDialog
	impOptsWin *mygo.Window

	merges        []*bibMergeJob
	merge         *bibMergeSession
	mergeWin      *mygo.Window
	mergePlanning bool
}

func (st *importState) sig(a *App) *importSignals {
	st.sigOnce.Do(func() {
		var addID, addMsg string
		var addBusy bool
		if a != nil {
			addID, addMsg, addBusy = a.addID, a.addMsg, a.addBusy
		}
		st.s = &importSignals{
			addID:      ui.NewSignal(addID),
			addMsg:     ui.NewSignal(addMsg),
			addBusy:    ui.NewSignal(addBusy),
			impOptsRev: ui.NewSignal(0),
			mergeRev:   ui.NewSignal(0),
			expRev:     ui.NewSignal(0),
			fieldsRev:  ui.NewSignal(0),
			uriRev:     ui.NewSignal(0),
			rowOver:    ui.NewSignal(st.rowCur),
			navOver:    ui.NewSignal(st.navCur),
			zoneOver:   ui.NewSignal(st.zone),
			force:      ui.NewSignal(st.force),
		}
	})
	return st.s
}

type dropTarget struct {
	lib      int
	parent   string
	parentID int64
	coll     string
	collID   int64
	name     string
}

var importExts = map[string]bool{".bib": true, ".bibtex": true, ".ris": true, ".enw": true, ".nbib": true, ".rdf": true}

type bgGroup struct {
	mu    sync.Mutex
	cond  *sync.Cond
	count int
}

func (g *bgGroup) Add(delta int) {
	g.mu.Lock()
	g.count += delta
	if g.count <= 0 && g.cond != nil {
		g.cond.Broadcast()
	}
	g.mu.Unlock()
}

func (g *bgGroup) Done() { g.Add(-1) }

func (g *bgGroup) Wait() {
	g.mu.Lock()
	if g.cond == nil {
		g.cond = sync.NewCond(&g.mu)
	}
	for g.count > 0 {
		g.cond.Wait()
	}
	g.mu.Unlock()
}

func (a *App) bg(f func()) {
	h := a.hostApp()
	h.imp.wg.Add(1)
	go func() {
		defer h.imp.wg.Done()
		f()
	}()
}

func (a *App) onUI(f func()) {
	if w := a.windowPtr(); w != nil {
		w.Update(f)
		return
	}
	if act := a.activeApp(); act != nil && act != a {
		if w := act.windowPtr(); w != nil {
			w.Update(f)
			return
		}
	}
	if h := a.hostApp(); h != nil && h != a {
		if w := h.windowPtr(); w != nil {
			w.Update(f)
			return
		}
	}
	if mw := a.migWindowPtr(); mw != nil {
		mw.Update(f)
		return
	}
	if mygo.App.IsReady() {
		go mygo.RunOnMain(f)
		return
	}
	h := a.hostApp()
	h.imp.mu.Lock()
	h.imp.queue = append(h.imp.queue, f)
	h.imp.mu.Unlock()
}

func (a *App) translator(ctx context.Context) (translate.Translator, func(), error) {
	if a.imp.translator != nil {
		return a.imp.translator(ctx)
	}
	h := a.hostApp()
	if h != a && h.imp.translator != nil {
		return h.imp.translator(ctx)
	}
	svc, err := h.translateService(ctx)
	if err != nil {
		return nil, nil, err
	}
	return svc, func() {}, nil
}

func (a *App) openDialog(o mygo.OpenDialogOptions) ([]string, error) {
	if a.imp.openDlg != nil {
		return a.imp.openDlg(o)
	}
	if h := a.hostApp(); h != a && h.imp.openDlg != nil {
		return h.imp.openDlg(o)
	}
	if o.Parent == nil {
		if a.win != nil {
			o.Parent = a.win
		} else if act := a.activeApp(); act != nil {
			o.Parent = act.win
		}
	}
	return mygo.Dialog.Open(o)
}

func (a *App) saveDialog(o mygo.SaveDialogOptions) (string, error) {
	if a.imp.saveDlg != nil {
		return a.imp.saveDlg(o)
	}
	if h := a.hostApp(); h != a && h.imp.saveDlg != nil {
		return h.imp.saveDlg(o)
	}
	if a.win != nil {
		o.Parent = a.win
	} else if act := a.activeApp(); act != nil {
		o.Parent = act.win
	}
	return mygo.Dialog.Save(o)
}

func (a *App) userLib(ctx context.Context) int {
	libs, err := a.st.Libraries(ctx)
	if err != nil {
		return 1
	}
	for _, l := range libs {
		if l.Type == connector.LibraryTypeUser {
			return l.ID
		}
	}
	return 1
}

func (a *App) scopeTarget() dropTarget {
	cur := a.sig().cur.Peek()
	if cur.kind == "coll" {
		if lib, key, err := a.st.CollectionRef(cur.id); err == nil {
			return dropTarget{lib: lib, coll: key, collID: cur.id, name: cur.name}
		}
	}
	return dropTarget{lib: a.userLib(context.Background()), name: libName}
}

func (a *App) navDropTarget(k string) (dropTarget, bool) {
	switch {
	case k == "lib" || k == "unfiled":
		return dropTarget{lib: a.userLib(context.Background()), name: libName}, true
	case strings.HasPrefix(k, "coll:"):
		var id int64
		fmt.Sscanf(k, "coll:%d", &id)
		if lib, key, err := a.st.CollectionRef(id); err == nil {
			return dropTarget{lib: lib, coll: key, collID: id, name: a.collName(id)}, true
		}
	}
	return dropTarget{}, false
}

func (a *App) regular(id int64) (rowInfo, bool) {
	if _, kid := a.kid[id]; kid {
		return rowInfo{}, false
	}
	items := a.sig().items.Peek()
	i, found := a.index[id]
	if !found || i >= len(items) || items[i].Type == "attachment" || items[i].Type == "note" {
		return rowInfo{}, false
	}
	return rowInfo{id: id, title: items[i].Title}, true
}

type rowInfo struct {
	id    int64
	title string
}

func (a *App) regularTarget(id int64) (rowInfo, bool) {
	if k, ok := a.kid[id]; ok && k.Parent != 0 {
		return a.regular(k.Parent)
	}
	return a.regular(id)
}

func (a *App) itemTarget(id int64) dropTarget {
	if r, ok := a.regularTarget(id); ok {
		if lib, key, err := a.st.ItemLibrary(r.id); err == nil {
			return dropTarget{lib: lib, parent: key, parentID: r.id, name: r.title}
		}
	}
	return a.scopeTarget()
}

func contentTypeOf(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".caj", ".nh", ".kdh":
		return "application/caj"
	case ".epub":
		return "application/epub+zip"
	case ".html", ".htm":
		return "text/html"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		ct, _, _ = strings.Cut(ct, ";")
		return strings.TrimSpace(ct)
	}
	f, err := os.Open(path)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	ct, _, _ := strings.Cut(http.DetectContentType(buf[:n]), ";")
	return ct
}

func (a *App) childTitle(ctx context.Context, t dropTarget, ct, name string) string {
	label := map[string]string{"application/pdf": "PDF", "application/caj": "CAJ", "application/epub+zip": "EPUB"}[ct]
	if label == "" {
		return name
	}
	kids, _ := a.st.Children(ctx, t.lib, t.parent)
	for _, k := range kids {
		if k.Data.ItemType == "attachment" && k.Data.ContentType == ct {
			return name
		}
	}
	return label
}

func (a *App) attachFile(ctx context.Context, t dropTarget, path string, linked bool) (connector.Item, error) {
	info, err := os.Stat(path)
	if err != nil {
		return connector.Item{}, err
	}
	if info.IsDir() {
		return connector.Item{}, fmt.Errorf("不能添加文件夹：%s", filepath.Base(path))
	}
	if t.lib == 0 {
		t.lib = a.userLib(ctx)
	}
	abs, _ := filepath.Abs(path)
	ct := contentTypeOf(path)
	name := filepath.Base(path)
	data := connector.ItemData{ItemType: "attachment", ParentItem: t.parent, Title: name, ContentType: ct}
	if t.parent != "" {
		data.Title = a.childTitle(ctx, t, ct, name)
	} else if t.coll != "" {
		data.Collections = []string{t.coll}
	}
	if linked {
		data.LinkMode = "linked_file"
		data.Extra = map[string]any{"path": abs}
	} else {
		data.LinkMode = "imported_file"
		data.Filename = name
	}
	saved, err := a.st.SaveItems(ctx, t.lib, []connector.ItemData{data})
	if err != nil {
		return connector.Item{}, err
	}
	if linked {
		a.queueFullTextKey(saved[0].Key)
		return saved[0], nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return saved[0], err
	}
	if err := a.st.SaveFile(ctx, saved[0].Key, connector.File{Data: raw, ContentType: ct, Filename: name}); err != nil {
		return saved[0], err
	}
	a.queueFullTextKey(saved[0].Key)
	return saved[0], nil
}

func (a *App) dropFiles(t dropTarget, paths []string) {
	if len(paths) == 0 {
		return
	}
	a.setStatus("正在添加 " + itoa(len(paths)) + " 个文件…")
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		var last int64
		var added []connector.Item
		var attach importAttachReport
		var msgs []string
		var merges []*bibMergeJob
		for _, p := range paths {
			if t.parent == "" && importExts[strings.ToLower(filepath.Ext(p))] {
				out, err := a.importInto(ctx, t, p)
				if err != nil {
					msgs = append(msgs, filepath.Base(p)+"："+err.Error())
					continue
				}
				if out.merge != nil {
					merges = append(merges, out.merge)
					continue
				}
				attach.merge(out.attach)
				msgs = append(msgs, "导入了 "+itoa(out.items)+" 个条目"+attachSummary(out.attach))
				continue
			}
			item, err := a.attachFile(ctx, t, p, false)
			if err != nil {
				msgs = append(msgs, err.Error())
				continue
			}
			added = append(added, item)
			if id, _ := a.st.ItemIDByKey(t.lib, item.Key); id != 0 {
				last = id
			}
		}
		if len(added) > 0 {
			msgs = append(msgs, "添加了 "+itoa(len(added))+" 个附件")
		}
		if len(merges) > 0 {
			msgs = append(msgs, bibMergeWaitingText(merges))
		}
		a.logAttachmentProblems(attach)
		a.setStatus(strings.Join(msgs, " · "))
		a.onUI(func() { a.refreshLibrary(last) })
		a.queueBibMerges(merges)
		for _, item := range added {
			switch {
			case t.parent != "":
				if a.shouldAutoRename(item.Data) {
					a.renameAttachment(ctx, t.lib, item.Key)
				}
			case a.autoRecognize() && recognizable(item.Data.ContentType):
				a.recognize(ctx, t.lib, item.Key)
			}
		}
		if t.parent != "" {
			a.onUI(func() { a.refreshLibrary(last) })
		}
	})
}

func (a *App) importInto(ctx context.Context, t dropTarget, path string) (importFileOutcome, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return importFileOutcome{}, err
	}
	tr, release, err := a.translator(ctx)
	if err != nil {
		return importFileOutcome{}, errors.New("识别出错：" + err.Error())
	}
	defer release()
	res, err := tr.Import(ctx, data, translate.ImportOptions{Filename: filepath.Base(path), KeepCitationKeys: true, KeepUnknownFields: true})
	if err != nil {
		return importFileOutcome{}, errors.New("导入出错：" + err.Error())
	}
	job := &bibMergeJob{name: filepath.Base(path), baseDir: filepath.Dir(path), lib: t.lib, target: t.collID, res: *res}
	if needed, err := a.bibMergeNeeded(ctx, path, job); needed || err != nil {
		return importFileOutcome{merge: job}, err
	}
	n, attach, err := a.saveTranslatedImport(ctx, t.lib, t.collID, *res, "", filepath.Dir(path), false)
	return importFileOutcome{items: n, attach: attach}, err
}

func (a *App) autoRename() bool    { return a.st.Pref("autoRenameFiles", "true") != "false" }
func (a *App) autoRecognize() bool { return a.st.Pref("autoRecognizeFiles", "true") != "false" }

func (a *App) addFiles(id int64, linked bool) {
	t := a.scopeTarget()
	if id != 0 {
		t = a.itemTarget(id)
	}
	title := "添加文件"
	if t.parent != "" {
		title = "附加文件"
	}
	if linked {
		title += "链接"
	}
	if a.win == nil && a.imp.openDlg != nil {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Title: title, Multiple: true})
		if err != nil || len(paths) == 0 {
			return
		}
		if !linked {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			var last int64
			var added []connector.Item
			var msgs []string
			for _, p := range paths {
				item, err := a.attachFile(ctx, t, p, false)
				if err != nil {
					msgs = append(msgs, err.Error())
					continue
				}
				added = append(added, item)
				if iid, _ := a.st.ItemIDByKey(t.lib, item.Key); iid != 0 {
					last = iid
				}
			}
			if len(added) > 0 {
				msgs = append(msgs, "添加了 "+itoa(len(added))+" 个附件")
			}
			a.setStatus(strings.Join(msgs, " · "))
			for _, item := range added {
				switch {
				case t.parent != "":
					if a.shouldAutoRename(item.Data) {
						a.renameAttachment(ctx, t.lib, item.Key)
					}
				case a.autoRecognize() && recognizable(item.Data.ContentType):
					a.recognize(ctx, t.lib, item.Key)
				}
			}
			a.onUI(func() { a.refreshLibrary(last) })
			return
		}
		ctx := context.Background()
		var last int64
		for _, p := range paths {
			item, err := a.attachFile(ctx, t, p, true)
			if err != nil {
				a.setStatus(err.Error())
				continue
			}
			last, _ = a.st.ItemIDByKey(t.lib, item.Key)
			if t.parent != "" && a.shouldAutoRename(item.Data) {
				a.renameAttachment(ctx, t.lib, item.Key)
			}
		}
		a.setStatus("已添加 " + itoa(len(paths)) + " 个链接附件")
		a.onUI(func() { a.refreshLibrary(last) })
		return
	}
	a.bg(func() {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Title: title, Multiple: true})
		if err != nil || len(paths) == 0 {
			return
		}
		if !linked {
			a.dropFiles(t, paths)
			return
		}
		ctx := context.Background()
		var last int64
		for _, p := range paths {
			item, err := a.attachFile(ctx, t, p, true)
			if err != nil {
				a.setStatus(err.Error())
				continue
			}
			last, _ = a.st.ItemIDByKey(t.lib, item.Key)
			if t.parent != "" && a.shouldAutoRename(item.Data) {
				a.renameAttachment(ctx, t.lib, item.Key)
			}
		}
		a.setStatus("已添加 " + itoa(len(paths)) + " 个链接附件")
		a.onUI(func() { a.refreshLibrary(last) })
	})
}

func (a *App) linkURI(t dropTarget, url, title string) error {
	url = strings.TrimSpace(url)
	if url == "" {
		return fmt.Errorf("先填链接")
	}
	if !strings.Contains(url, "://") && !strings.HasPrefix(url, "mailto:") {
		url = "http://" + url
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = url
	}
	data := connector.ItemData{ItemType: "attachment", ParentItem: t.parent, Title: title, URL: url, LinkMode: "linked_url"}
	saved, err := a.st.SaveItems(context.Background(), t.lib, []connector.ItemData{data})
	if err != nil {
		return err
	}
	id, _ := a.st.ItemIDByKey(t.lib, saved[0].Key)
	a.setStatus("已添加网页链接 " + truncate(url, 60))
	a.onUI(func() { a.refreshLibrary(id) })
	return nil
}

type uriDialog struct {
	target dropTarget
	url    string
	title  string
	msg    string
}

func (a *App) openLinkURI(id int64) {
	a.imp.uri = &uriDialog{target: a.itemTarget(id)}
	bumpRev(a.imp.sig(a).uriRev)
	if a.win == nil {
		return
	}
	if a.imp.uriWin != nil {
		a.imp.uriWin.Focus()
		return
	}
	a.imp.uriWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     "添加网页链接",
		Width:     460,
		Height:    170,
		MinWidth:  380,
		MinHeight: 150,
		Content:   ui.View(a.uriView),
	})
	a.imp.uriWin.OnClosed(func() { a.imp.uriWin = nil })
	a.imp.uriWin.Show()
	a.imp.uriWin.Focus()
}

func (a *App) uriView() {
	a.useTheme()
	a.langScope(func() {
		ui.DynamicOn(a.imp.sig(a).uriRev.Get, func(int) {
			d := a.imp.uri
			if d == nil {
				return
			}
			urlSig := ui.NewSignal(d.url)
			titleSig := ui.NewSignal(d.title)
			msgSig := ui.NewSignal(d.msg)

			submit := func() {
				if err := a.linkURI(d.target, urlSig.Peek(), titleSig.Peek()); err != nil {
					d.msg = err.Error()
					msgSig.Set(d.msg)
					return
				}
				a.closeURI()
			}

			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(spaceInset), s.Gap(spacePair)).Children(func() {
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Text("链接:").Style(s.Width(40))
					ui.TextInput(urlSig).Placeholder("https://…").
						OnChange(func() { d.url = urlSig.Peek() }).
						OnSubmit(submit).
						Label("链接").Style(s.Grow(1))
				})
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Text("标题:").Style(s.Width(40))
					ui.TextInput(titleSig).
						OnChange(func() { d.title = titleSig.Peek() }).
						OnSubmit(submit).
						Label("标题").Style(s.Grow(1))
				})
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Text(msgSig).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					ui.Button("取消").OnClick(a.closeURI)
					ui.PrimaryButton("确定").OnClick(submit)
				})
			})
		})
	})
}

func (a *App) closeURI() {
	a.imp.uri = nil
	bumpRev(a.imp.sig(a).uriRev)
	if w := a.imp.uriWin; w != nil {
		a.imp.uriWin = nil
		w.Close()
	}
}

func (a *App) filePathOf(att int64) (string, error) {
	file, err := a.st.AttachmentLocalPath(att)
	if err != nil {
		return "", err
	}
	if file == "" {
		return "", fmt.Errorf("这个附件没有文件")
	}
	return file, nil
}

func (a *App) revealFile(id int64) {
	att := id
	if _, kid := a.kid[id]; !kid {
		if first, err := a.st.FirstAttachment(id); err == nil && first != 0 {
			att = first
		}
	}
	path, err := a.filePathOf(att)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if a.imp.reveal != nil {
		a.imp.reveal(path)
		return
	}
	mygo.Shell.ShowItemInFolder(path)
}

func (a *App) selectedID() int64 {
	if a.focusKid != 0 {
		return a.focusKid
	}
	return a.sig().selID.Peek()
}

func (a *App) dragKey(kind string, id any) string { return fmt.Sprint(kind, ":", id) }

func (a *App) canAttachDragTo(targetID int64, ids []int64) (int64, bool) {
	if a.inTrash() || len(ids) == 0 {
		return 0, false
	}
	parent, ok := a.regularTarget(targetID)
	if !ok {
		return 0, false
	}
	items := a.sig().items.Peek()
	for _, id := range ids {
		if id == parent.id {
			return 0, false
		}
		if k, isKid := a.kid[id]; isKid {
			if k.Parent == parent.id {
				return 0, false
			}
			continue
		}
		i, found := a.index[id]
		if !found || i >= len(items) || (items[i].Type != "attachment" && items[i].Type != "note") {
			return 0, false
		}
	}
	return parent.id, true
}

func (a *App) dropAttachItems(targetID int64, ids []int64) bool {
	parentID, ok := a.canAttachDragTo(targetID, ids)
	if !ok {
		return false
	}
	if err := a.st.ChangeParentItem(ids, parentID); err != nil {
		a.setStatus(err.Error())
		return false
	}
	a.lv().open.Add(parentID)
	if r, ok := a.regular(parentID); ok {
		a.setStatus(trf("已将 %d 个项目移动到「%s」下", len(ids), r.title))
	}
	a.refreshLibrary(parentID)
	return true
}

func (a *App) cellDrop(e ui.Element, id int64) {
	is := a.imp.sig(a)
	e.OnFileDrop(func(files []string) {
		a.imp.rowCur, a.imp.rowPrev = 0, 0
		is.rowOver.Set(0)
		a.dropFiles(a.itemTarget(id), files)
	})
	e.OnFileDragOver(func(over bool) {
		if over {
			a.imp.rowCur = id
			is.rowOver.Set(id)
		} else if is.rowOver.Peek() == id {
			a.imp.rowCur = 0
			is.rowOver.Set(0)
		}
	})
	e.OnDragOver(func(v any, over bool) {
		d, ok := v.(libItemsDrag)
		if over && ok {
			if _, can := a.canAttachDragTo(id, d.ids); can {
				a.imp.rowCur = id
				is.rowOver.Set(id)
				return
			}
		}
		if is.rowOver.Peek() == id {
			a.imp.rowCur = 0
			is.rowOver.Set(0)
		}
	})
	e.OnDrop(func(v any, _ ui.Point) {
		a.imp.rowCur, a.imp.rowPrev = 0, 0
		is.rowOver.Set(0)
		if d, ok := v.(libItemsDrag); ok {
			a.dropAttachItems(id, d.ids)
		}
	})
}

func (a *App) detailAttachmentDrop(box ui.Element) {
	over := ui.NewSignal(false)
	box.Style(
		s.Radius(6),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color {
			if over.Get() {
				return s.Palette.Accent.Alpha(0.75)
			}
			return s.Transparent
		}),
		s.Background(func() s.Color {
			if over.Get() {
				return s.Palette.Accent.Alpha(0.10)
			}
			return s.Transparent
		}),
	)
	targetID := func() int64 {
		d := a.sig().detail.Peek()
		if d == nil || d.Deleted || !a.canEdit() {
			return 0
		}
		r, ok := a.regularTarget(d.ID)
		if !ok {
			return 0
		}
		return r.id
	}
	box.OnFileDragOver(func(in bool) {
		over.Set(in && targetID() != 0)
	})
	box.OnFileDrop(func(files []string) {
		over.Set(false)
		id := targetID()
		if id == 0 {
			return
		}
		a.expandPaneSection(secAttachments, nil)
		a.dropFiles(a.itemTarget(id), files)
	})
	box.OnDragOver(func(v any, in bool) {
		if !in {
			over.Set(false)
			return
		}
		id := targetID()
		d, ok := v.(libItemsDrag)
		if id == 0 || !ok {
			over.Set(false)
			return
		}
		_, can := a.canAttachDragTo(id, d.ids)
		over.Set(can)
	})
	box.OnDrop(func(v any, _ ui.Point) {
		over.Set(false)
		id := targetID()
		d, ok := v.(libItemsDrag)
		if id == 0 || !ok {
			return
		}
		a.expandPaneSection(secAttachments, nil)
		a.dropAttachItems(id, d.ids)
	})
}

func (a *App) tableDrop(e ui.Element) ui.Element {
	is := a.imp.sig(a)
	e.OnFileDrop(func(files []string) {
		a.imp.zone = false
		is.zoneOver.Set(false)
		a.dropFiles(a.scopeTarget(), files)
	})
	e.OnFileDragOver(func(over bool) {
		a.imp.zone = over
		is.zoneOver.Set(over)
	})
	return e
}

func (a *App) dropHint() {
	is := a.imp.sig(a)
	msg := ui.NewMemo(func() string {
		a.sig().cur.Get()
		row := is.rowOver.Get()
		force := is.force.Get()
		if strings.HasPrefix(force, "row:") {
			fmt.Sscanf(force, "row:%d", &row)
		}
		switch {
		case row != 0:
			if r, ok := a.regularTarget(row); ok {
				return "添加为“" + truncate(r.title, 40) + "”的附件"
			}
			return "导入到“" + a.scopeTarget().name + "”"
		case is.zoneOver.Get() || force == "zone":
			return "导入到“" + a.scopeTarget().name + "”"
		}
		return ""
	})
	ui.Show(func() bool { return msg.Get() != "" }, func() {
		ui.Row().Style(
			s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(16), s.Justify(s.Center),
		).PassThrough(true).Children(func() {
			ui.Row().Style(
				s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset), s.Align(s.Center), s.Radius(16),
				s.Background(s.Palette.Accent),
				s.Shadow(s.BoxShadow{Y: 2, Blur: 10, Color: s.Palette.Text.Alpha(0.18)}),
			).Children(func() {
				ui.Icon(icons.Get("paperclip")).Style(s.FontSize(13), s.TextColor(s.Palette.AccentText))
				ui.Text(msg).Style(s.FontSize(12), s.TextColor(s.Palette.AccentText), s.SingleLine(true))
			})
		})
	})
}

func (a *App) navDrop(k string, o ui.Element) {
	if k == "trash" {
		return
	}
	is := a.imp.sig(a)
	forceKey := a.dragKey("nav", k)
	o.OnFileDrop(func(files []string) {
		a.imp.navCur, a.imp.navPrev = "", ""
		is.navOver.Set("")
		if t, ok := a.navDropTarget(k); ok {
			a.dropFiles(t, files)
		}
	})
	o.OnFileDragOver(func(over bool) {
		if over {
			a.imp.navCur = k
			is.navOver.Set(k)
		} else if is.navOver.Peek() == k {
			a.imp.navCur = ""
			is.navOver.Set("")
		}
	})
	o.Style(s.Dynamic(func() s.Attr {
		if is.navOver.Get() == k || is.force.Get() == forceKey {
			return s.Of(s.Background(s.Palette.Accent.Alpha(0.18)), s.Radius(5))
		}
		return s.Attr{}
	}))
}
