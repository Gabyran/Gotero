//go:build mygo_v0_pending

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
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/icons"
	"gotero/internal/rtfscan"
	"gotero/internal/translate"
)

type importState struct {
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
	uri    *uriDialog
	uriWin *mygo.Window

	impOpts    *importOptionsDialog
	impOptsWin *mygo.Window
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
	a.imp.wg.Add(1)
	go func() {
		defer a.imp.wg.Done()
		f()
	}()
}

func (a *App) onUI(f func()) {
	if a.win != nil {
		a.win.Update(f)
		return
	}
	a.imp.mu.Lock()
	a.imp.queue = append(a.imp.queue, f)
	a.imp.mu.Unlock()
}

func (a *App) translator(ctx context.Context) (translate.Translator, func(), error) {
	if a.imp.translator != nil {
		return a.imp.translator(ctx)
	}
	svc, err := a.translateService(ctx)
	if err != nil {
		return nil, nil, err
	}
	return svc, func() {}, nil
}

func (a *App) openDialog(o mygo.OpenDialogOptions) ([]string, error) {
	if a.imp.openDlg != nil {
		return a.imp.openDlg(o)
	}
	o.Parent = a.win
	return mygo.Dialog.Open(o)
}

func (a *App) saveDialog(o mygo.SaveDialogOptions) (string, error) {
	if a.imp.saveDlg != nil {
		return a.imp.saveDlg(o)
	}
	o.Parent = a.win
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
	if a.cur.kind == "coll" {
		if lib, key, err := a.st.CollectionRef(a.cur.id); err == nil {
			return dropTarget{lib: lib, coll: key, collID: a.cur.id, name: a.cur.name}
		}
	}
	return dropTarget{lib: a.userLib(context.Background()), name: libName}
}

func (a *App) navTarget(k string) (dropTarget, bool) {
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
	i, found := a.index[id]
	if !found || a.items[i].Type == "attachment" || a.items[i].Type == "note" {
		return rowInfo{}, false
	}
	return rowInfo{id: id, title: a.items[i].Title}, true
}

type rowInfo struct {
	id    int64
	title string
}

func (a *App) itemTarget(id int64) dropTarget {
	if r, ok := a.regular(id); ok {
		if lib, key, err := a.st.ItemLibrary(id); err == nil {
			return dropTarget{lib: lib, parent: key, parentID: id, name: r.title}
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
		for _, p := range paths {
			if t.parent == "" && importExts[strings.ToLower(filepath.Ext(p))] {
				out, err := a.importInto(ctx, t, p)
				if err != nil {
					msgs = append(msgs, filepath.Base(p)+"："+err.Error())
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
		a.logAttachmentProblems(attach)
		a.setStatus(strings.Join(msgs, " · "))
		a.onUI(func() { a.refreshLibrary(last) })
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
	res, err := tr.Import(ctx, data, translate.ImportOptions{Filename: filepath.Base(path)})
	if err != nil {
		return importFileOutcome{}, errors.New("导入出错：" + err.Error())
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

func (a *App) uriView(c *ui.Context) {
	d := a.imp.uri
	if d == nil {
		return
	}
	t := c.Theme()
	ui.Column(c).Fill().Padding(18).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "链接:").Width(40)
			ui.TextInput(c, &d.url).Grow(1).Placeholder("https://…").Label("链接")
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "标题:").Width(40)
			ui.TextInput(c, &d.title).Grow(1).Label("标题")
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, d.msg).FontSize(11).TextColor(t.TextMuted).Grow(1)
			if ui.Button(c, "取消").Clicked() {
				a.closeURI()
			}
			if ui.PrimaryButton(c, "确定").Clicked() {
				if err := a.linkURI(d.target, d.url, d.title); err != nil {
					d.msg = err.Error()
					return
				}
				a.closeURI()
			}
		})
	})
}

func (a *App) closeURI() {
	a.imp.uri = nil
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
	return a.selID
}

func (a *App) dragKey(kind string, id any) string { return fmt.Sprint(kind, ":", id) }

func (a *App) rowDrop(c *ui.Context, id int64) {
	o := ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Right(0)
	if files := o.DroppedFiles(); len(files) > 0 {
		a.dropFiles(a.itemTarget(id), files)
	}
	if o.FileDragOver() {
		a.imp.rowCur = id
	}
	if id == a.imp.rowPrev || id == a.imp.rowCur || a.imp.force == a.dragKey("row", id) {
		o.Background(c.Theme().Accent.Alpha(0.18))
	}
}

func (a *App) cellDrop(e ui.Element, id int64) {
	if files := e.DroppedFiles(); len(files) > 0 {
		a.dropFiles(a.itemTarget(id), files)
	}
	if e.FileDragOver() {
		a.imp.rowCur = id
	}
}

func (a *App) tableDrop(c *ui.Context, e ui.Element) ui.Element {
	if a.imp.rowCur != a.imp.rowPrev {
		c.Invalidate()
	}
	a.imp.rowPrev, a.imp.rowCur = a.imp.rowCur, 0
	if files := e.DroppedFiles(); len(files) > 0 {
		a.dropFiles(a.scopeTarget(), files)
	}
	a.imp.zone = e.FileDragOver()
	return e
}

func (a *App) dropHint(c *ui.Context) {
	t := c.Theme()
	msg := ""
	row := a.imp.rowPrev
	if row == 0 {
		row = a.imp.rowCur
	}
	if strings.HasPrefix(a.imp.force, "row:") {
		fmt.Sscanf(a.imp.force, "row:%d", &row)
	}
	switch {
	case row != 0:
		if r, ok := a.regular(row); ok {
			msg = "添加为“" + truncate(r.title, 40) + "”的附件"
		} else {
			msg = "导入到“" + a.scopeTarget().name + "”"
		}
	case a.imp.zone || a.imp.force == "zone":
		msg = "导入到“" + a.scopeTarget().name + "”"
	}
	if msg == "" {
		return
	}
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(16).Justify(ui.Center).PassThrough().Children(func() {
		ui.Row(c).Gap(6).Padding(7, 14).AlignItems(ui.Center).Radius(16).Background(t.Accent).
			Shadow(0, 2, 10, 0, t.Text.Alpha(0.18)).Children(func() {
			ui.Icon(c, icons.Get("paperclip")).FontSize(13).TextColor(t.AccentText)
			ui.Text(c, msg).FontSize(12).TextColor(t.AccentText).SingleLine()
		})
	})
}

func (a *App) navDrop(c *ui.Context, k string, o ui.Element) {
	if k == "lib" {
		if a.imp.navCur != a.imp.navPrev {
			c.Invalidate()
		}
		a.imp.navPrev, a.imp.navCur = a.imp.navCur, ""
	}
	if k == "trash" {
		return
	}
	if files := o.DroppedFiles(); len(files) > 0 {
		if t, ok := a.navTarget(k); ok {
			a.dropFiles(t, files)
		}
	}
	if o.FileDragOver() {
		a.imp.navCur = k
	}
	if k == a.imp.navPrev || k == a.imp.navCur || a.imp.force == a.dragKey("nav", k) {
		o.Background(c.Theme().Accent.Alpha(0.18)).Radius(5)
	}
}
