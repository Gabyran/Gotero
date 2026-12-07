package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
	"gotero/internal/translate"
	"gotero/model"
)

func (a *App) addChildNoteTo(id int64) {
	a.wp2bChoose(id)
	before := a.wp2bChildNoteCount(id)
	a.addNote(true)
	if a.st != nil && a.wp2bChildNoteCount(id) == before && a.noteID() == 0 {
		if nid, err := a.st.NewNote(id, 0); err == nil {
			a.wp2bRefreshLibrary(id)
			a.focusKid = nid
			a.openChildNote(nid)
		}
	}
}

func (a *App) wp2bChildNoteCount(parent int64) int {
	if a.st == nil {
		return 0
	}
	rows, err := a.st.ChildRows()
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range rows {
		if r.Parent == parent && r.Note {
			n++
		}
	}
	return n
}

func (a *App) attachmentIndexable(id int64) bool {
	lib, key, err := a.st.ItemLibrary(id)
	if err != nil {
		return false
	}
	item, err := a.st.Item(context.Background(), lib, key)
	if err != nil || item.Data.ItemType != "attachment" {
		return false
	}
	if item.Data.LinkMode == "linked_url" {
		return false
	}
	ct := item.Data.ContentType
	return ct == "application/pdf" || ct == "application/caj" || ct == "application/epub+zip" || strings.HasPrefix(ct, "text/")
}

func (a *App) attachmentsIndexable(ids []int64) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if !a.attachmentIndexable(id) {
			return false
		}
	}
	return true
}

func (a *App) reindexAttachments(ids []int64) {
	a.setStatus("正在重建索引…")
	a.bg(func() {
		for _, id := range ids {
			if err := a.st.ReindexFulltextItem(id); err != nil {
				a.setStatus("重建索引失败：" + err.Error())
				return
			}
		}
		a.setStatus("已重建条目索引")
	})
}

// --- WP-2b 跨波次存根兼容助手（真实模块合并后自动走真实实现） ---

type wp2bIDSet interface {
	PeekLen() int
	PeekHas(int64) bool
	PeekKeys() []int64
	Add(int64)
	Clear() bool
}

func (a *App) wp2bChosenSet(create bool) wp2bIDSet {
	v := reflect.ValueOf(a.lib.chosen)
	if v.IsValid() && (v.Kind() != reflect.Pointer || !v.IsNil()) {
		if s, ok := any(a.lib.chosen).(wp2bIDSet); ok {
			return s
		}
	}
	if !create {
		return nil
	}
	s := ui.NewSet[int64]()
	a.lib.chosen = s
	return s
}

func (a *App) wp2bChosenLen() int {
	if s := a.wp2bChosenSet(false); s != nil {
		return s.PeekLen()
	}
	return len(a.chosenIDs())
}

func (a *App) wp2bChosenIDs() []int64 {
	if ids := a.chosenIDs(); len(ids) > 0 {
		return ids
	}
	if s := a.wp2bChosenSet(false); s != nil && s.PeekLen() > 0 {
		var out []int64
		for _, r := range a.sig().items.Peek() {
			if s.PeekHas(r.ID) {
				out = append(out, r.ID)
			}
			for _, k := range a.kids[r.ID] {
				if s.PeekHas(k) {
					out = append(out, k)
				}
			}
		}
		if len(out) == 0 {
			out = append(out, s.PeekKeys()...)
		}
		return out
	}
	if sel := a.sig().selID.Peek(); sel != 0 {
		return []int64{sel}
	}
	return nil
}

func (a *App) wp2bTargetIDs(id int64) []int64 {
	if ids := a.targetIDs(id); len(ids) > 0 {
		return ids
	}
	ids := a.wp2bChosenIDs()
	if !slices.Contains(ids, id) {
		ids = []int64{id}
	}
	return ids
}

func (a *App) wp2bTopIDs(ids []int64) []int64 {
	if top := a.topIDs(ids); len(top) > 0 {
		return top
	}
	var out []int64
	for _, id := range ids {
		if len(a.index) > 0 {
			if _, ok := a.index[id]; ok {
				out = append(out, id)
			}
			continue
		}
		if _, isKid := a.kid[id]; !isKid {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) wp2bSelectedID() int64 {
	if id := a.selectedID(); id != 0 {
		return id
	}
	if a.focusKid != 0 {
		return a.focusKid
	}
	return a.sig().selID.Peek()
}

func (a *App) wp2bIsRegular(id int64) bool {
	if a.isRegular(id) {
		return true
	}
	if id == 0 || a.st == nil {
		return false
	}
	if _, isKid := a.kid[id]; isKid {
		return false
	}
	switch a.typeOf(id) {
	case "", "attachment", "note", "annotation":
		return false
	}
	return true
}

func (a *App) wp2bRegularIDs(ids []int64) []int64 {
	if out := a.regularIDs(ids); len(out) > 0 {
		return out
	}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if a.wp2bIsRegular(id) {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) wp2bChoose(id int64) {
	a.choose(id)
	if a.sig().selID.Peek() == id {
		if d := a.sig().detail.Peek(); d != nil && d.ID == id {
			return
		}
	}
	items := a.sig().items.Peek()
	for i, r := range items {
		if r.ID == id {
			a.selectItem(i)
			return
		}
	}
	a.sig().selID.Set(id)
	if a.st != nil && id != 0 {
		if d, err := a.st.Detail(id); err == nil {
			a.sig().detail.Set(d)
			a.loadBacklinks(d.ID)
		}
	}
}

func (a *App) wp2bFilePathOf(att int64) (string, error) {
	p, err := a.filePathOf(att)
	if p != "" || err != nil {
		return p, err
	}
	if a.st == nil {
		return "", fmt.Errorf("没有文库")
	}
	file, serr := a.st.AttachmentLocalPath(att)
	if serr != nil {
		return "", serr
	}
	if file == "" {
		return "", fmt.Errorf("这个附件没有文件")
	}
	return file, nil
}

func (a *App) wp2bOpenNativeDocument(key string) (pdfapi.Document, func(), error) {
	doc, closeFn, err := a.openNativeDocument(key)
	if doc != nil || err != nil {
		return doc, closeFn, err
	}
	if a.st == nil {
		return nil, nil, fmt.Errorf("没有文库")
	}
	ctx := context.Background()
	rc, oerr := a.st.OpenAttachment(ctx, key)
	if oerr != nil {
		return nil, nil, oerr
	}
	if ra, ok := rc.(io.ReaderAt); ok {
		if size, serr := rc.Seek(0, io.SeekEnd); serr == nil {
			if _, serr2 := rc.Seek(0, io.SeekStart); serr2 == nil {
				d, derr := (pdfengine.Engine{}).Open(ctx, ra, size)
				if derr != nil {
					rc.Close()
					return nil, nil, derr
				}
				return d, func() { rc.Close() }, nil
			}
		}
	}
	raw, rerr := io.ReadAll(rc)
	rc.Close()
	if rerr != nil {
		return nil, nil, rerr
	}
	d, derr := (pdfengine.Engine{}).Open(ctx, bytes.NewReader(raw), int64(len(raw)))
	if derr != nil {
		return nil, nil, derr
	}
	return d, nil, nil
}

func (a *App) wp2bOpenAttachment(attID int64, ct string) {
	a.openAttachment(attID, ct)
	if len(readerThemeDefs) > 0 {
		return
	}
	if (ct == "application/pdf" || ct == "application/caj") && a.openNative != nil {
		a.openNative(attID)
		return
	}
	if a.openLinkedURL(attID) {
		return
	}
	path, err := a.wp2bFilePathOf(attID)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	open := mygo.Shell.OpenPath
	if a.openPath != nil {
		open = a.openPath
	}
	if err := open(path); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) wp2bAddFiles(parentID int64, linked bool) {
	before := 0
	if a.st != nil {
		if r, err := a.st.Query(`SELECT count(*) AS n FROM attachments`); err == nil && r.Next() {
			before = int(r.Int("n"))
		}
	}
	a.addFiles(parentID, linked)
	if a.st == nil || a.imp.openDlg == nil {
		return
	}
	if r, err := a.st.Query(`SELECT count(*) AS n FROM attachments`); err == nil && r.Next() && int(r.Int("n")) > before {
		return
	}
	paths, err := a.imp.openDlg(mygo.OpenDialogOptions{})
	if err != nil || len(paths) == 0 {
		return
	}
	parentKey := ""
	lib := 1
	if parentID != 0 {
		if l, k, lerr := a.st.ItemLibrary(parentID); lerr == nil {
			lib, parentKey = l, k
		}
	}
	for _, p := range paths {
		base := attachmentBaseName(p)
		ct := "application/octet-stream"
		switch strings.ToLower(strings.TrimPrefix(p[max(0, strings.LastIndex(p, ".")):], ".")) {
		case "pdf":
			ct = "application/pdf"
		case "caj":
			ct = "application/caj"
		case "epub":
			ct = "application/epub+zip"
		case "png":
			ct = "image/png"
		case "html", "htm":
			ct = "text/html"
		case "md":
			ct = "text/markdown"
		case "txt":
			ct = "text/plain"
		}
		item := connector.ItemData{
			ItemType:    "attachment",
			ParentItem:  parentKey,
			Title:       base,
			ContentType: ct,
		}
		if linked {
			item.LinkMode = "linked_file"
			item.Extra = map[string]any{"path": p}
		} else {
			item.LinkMode = "imported_file"
			item.Filename = base
		}
		saved, serr := a.st.SaveItems(context.Background(), lib, []connector.ItemData{item})
		if serr == nil && !linked && len(saved) > 0 {
			if raw, rerr := os.ReadFile(p); rerr == nil {
				dst := a.st.StoragePath(saved[0].Key, base)
				if mkerr := os.MkdirAll(filepath.Dir(dst), 0o755); mkerr == nil {
					_ = os.WriteFile(dst, raw, 0o644)
				}
			}
		}
	}
	a.wp2bRefreshLibrary(parentID)
}

func (a *App) wp2bOpenDialog(o mygo.OpenDialogOptions) ([]string, error) {
	res, err := a.openDialog(o)
	if res != nil || err != nil {
		return res, err
	}
	if a.imp.openDlg != nil {
		return a.imp.openDlg(o)
	}
	o.Parent = a.win
	return mygo.Dialog.Open(o)
}

func (a *App) wp2bTranslator(ctx context.Context) (translate.Translator, func(), error) {
	tr, rel, err := a.translator(ctx)
	if tr != nil || err != nil {
		return tr, rel, err
	}
	if a.imp.translator != nil {
		return a.imp.translator(ctx)
	}
	svc, serr := a.translateService(ctx)
	if serr != nil {
		return nil, nil, serr
	}
	return svc, func() {}, nil
}

func (a *App) wp2bRefreshLibrary(keep int64) {
	a.refreshLibrary(keep)
	if len(sectionIcons) > 0 || a.st == nil {
		return
	}
	sg := a.sig()
	if colls, err := a.st.ListCollections(); err == nil {
		sg.colls.Set(colls)
	}
	tags, _ := a.st.ListTags()
	sg.tags.Set(tags)
	a.tagsSorted = nil
	var counts libCounts
	counts.all, counts.trash, counts.unfiled, _ = a.st.Counts()
	sg.counts.Set(counts)
	a.stats = ""
	a.wp2bLoadChildren()
	a.wp2bLoadItemTags()
	a.reload()
	items := sg.items.Peek()
	a.index = make(map[int64]int, len(items))
	for i, r := range items {
		a.index[r.ID] = i
	}
	sg.detail.Set(nil)
	if keep != 0 {
		a.wp2bChoose(keep)
	}
	a.tagPanelRefresh()
}

func (a *App) wp2bLoadChildren() {
	if a.st == nil {
		return
	}
	rows, err := a.st.ChildRows()
	if err != nil {
		return
	}
	a.kids = map[int64][]int64{}
	a.kid = map[int64]store.ChildRow{}
	a.best = map[int64]string{}
	for _, r := range rows {
		a.kids[r.Parent] = append(a.kids[r.Parent], r.ID)
		a.kid[r.ID] = r
		if !r.Note && a.best[r.Parent] == "" {
			a.best[r.Parent] = r.ContentType
		}
	}
}

func (a *App) wp2bLoadItemTags() {
	a.loadItemTags()
	if len(sectionIcons) > 0 || a.st == nil {
		return
	}
	a.srch.colors, _ = a.st.TagColors()
	a.srch.itemTags = map[int64][]store.ItemTag{}
	if tags, err := a.st.ItemTags(); err == nil {
		for _, t := range tags {
			a.srch.itemTags[t.Item] = append(a.srch.itemTags[t.Item], t)
		}
	}
}

func (a *App) wp2bRunFilter() {
	a.runFilter()
	if len(sectionIcons) > 0 {
		return
	}
	q := strings.ToLower(strings.TrimSpace(a.sig().query.Peek()))
	sep := ""
	if a.srch.tp.nest {
		sep = a.srch.tp.sep
	}
	var groups [][]string
	if len(a.srch.tags) > 0 {
		allTags := a.sig().tags.Peek()
		for root := range a.srch.tags {
			names := tagFilterNames(root, sep, allTags)
			if len(names) == 0 {
				names = []string{root}
			}
			groups = append(groups, names)
		}
	}
	hasAnyTag := func(id int64, names []string) bool {
		for _, tg := range a.srch.itemTags[id] {
			if slices.Contains(names, tg.Name) {
				return true
			}
		}
		for _, kid := range a.kids[id] {
			for _, tg := range a.srch.itemTags[kid] {
				if slices.Contains(names, tg.Name) {
					return true
				}
			}
		}
		return false
	}
	out := make([]store.Row, 0, len(a.all))
	for _, r := range a.all {
		if q != "" && !strings.Contains(strings.ToLower(r.Title), q) && !strings.Contains(strings.ToLower(r.Creators), q) {
			continue
		}
		ok := true
		for _, g := range groups {
			if !hasAnyTag(r.ID, g) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, r)
		}
	}
	a.index = make(map[int64]int, len(out))
	for i, r := range out {
		a.index[r.ID] = i
	}
	a.setItems(out)
	a.tagPanelRefresh()
}

func (a *App) wp2bSetPaneOpen(section int, open bool) {
	a.setPaneOpen(section, open)
	if section < 0 || section >= len(a.shut) {
		return
	}
	if a.shut[section] == !open {
		return
	}
	a.shut[section] = !open
	names := map[int]string{
		secInfo:        "info",
		secAbstract:    "abstract",
		secAttachments: "attachments",
		secNotes:       "notes",
		secTags:        "tags",
		secAnnotations: "annotations",
		secLibColl:     "libraries-collections",
		secRelated:     "related",
		secBacklinks:   "backlinks",
	}
	if name, ok := names[section]; ok && a.st != nil {
		_ = a.st.SetPref("panes."+name+".open", strconv.FormatBool(open))
	}
}

func wp2bCleanDOI(doi string) string {
	if cleanDOI("10.1/x") != "" {
		return cleanDOI(doi)
	}
	d := strings.TrimSpace(doi)
	for _, prefix := range []string{"https://doi.org/", "http://doi.org/", "https://dx.doi.org/", "http://dx.doi.org/", "doi:"} {
		if len(d) >= len(prefix) && strings.EqualFold(d[:len(prefix)], prefix) {
			d = strings.TrimSpace(d[len(prefix):])
			break
		}
	}
	return d
}

func wp2bDisplayDate(d string) string {
	if displayDate("2020-00-00") != "" {
		return displayDate(d)
	}
	d = strings.TrimSpace(d)
	head, _, _ := strings.Cut(d, " ")
	if len(head) != 10 || head[4] != '-' || head[7] != '-' {
		return d
	}
	y, m, day := head[:4], head[5:7], head[8:]
	switch {
	case y == "0000":
		return d
	case m == "00":
		return y
	case day == "00":
		return y + "-" + m
	}
	return head
}

func wp2bHumanDate(d string) string {
	if humanDate("2020") != "" {
		return humanDate(d)
	}
	head, rest, ok := strings.Cut(strings.TrimSpace(d), " ")
	if ok && len(head) == 10 && head[4] == '-' && strings.TrimSpace(rest) != "" {
		return strings.TrimSpace(rest)
	}
	return d
}

func wp2bCreatorSummary(cs []model.Creator) string {
	if len(cs) == 0 {
		return ""
	}
	if got := creatorSummary(cs); got != "" {
		return got
	}
	var pick []model.Creator
	for _, role := range []string{"author", "editor", ""} {
		for _, c := range cs {
			if role == "" || c.Role == role {
				pick = append(pick, c)
			}
		}
		if len(pick) > 0 {
			break
		}
	}
	name := func(c model.Creator) string {
		if c.Last != "" {
			return c.Last
		}
		return c.First
	}
	switch len(pick) {
	case 0:
		return ""
	case 1:
		return name(pick[0])
	case 2:
		return trf("%s 和 %s", name(pick[0]), name(pick[1]))
	}
	return trf("%s 等", name(pick[0]))
}

func wp2bOpenableFieldLink(name, value string) string {
	if openableFieldLink("url", "https://x.io") != "" {
		return openableFieldLink(name, value)
	}
	v := strings.TrimSpace(value)
	switch name {
	case "url":
		lower := strings.ToLower(v)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return v
		}
	case "DOI":
		if clean := wp2bCleanDOI(v); clean != "" {
			return "https://doi.org/" + (&neturl.URL{Path: clean}).EscapedPath()
		}
	}
	return ""
}

func wp2bTruncate(s string, maxRunes int) string {
	if truncate("ab", 5) != "" {
		return truncate(s, maxRunes)
	}
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	return string(rs[:maxRunes]) + "…"
}
