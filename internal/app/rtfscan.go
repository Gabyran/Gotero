//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/rtfscan"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

const (
	rtfScanUnmapped = iota
	rtfScanAmbiguous
	rtfScanMapped
)

const (
	rtfStepIntro = iota
	rtfStepCitations
	rtfStepStyle
	rtfStepDone
)

const (
	prefRTFScanInput  = "rtfScan.lastInputFile"
	prefRTFScanOutput = "rtfScan.lastOutputFile"
)

type rtfScanMapping struct {
	text string
	kind int
	ids  []int64
	id   int64
}

type rtfScanState struct {
	open       bool
	step       int
	inPath     string
	outPath    string
	content    string
	citations  []rtfscan.Citation
	maps       []rtfScanMapping
	links      map[string]int64
	titles     map[int64]string
	pick       int
	pickQuery  string
	styleNames []string
	styleIDs   map[string]string
	classes    map[string]string
	style      string
	locale     string
	locks      map[string]string
	displayAs  string
	msg        string
	err        string
	busy       bool
}

func (a *App) openRTFScan() {
	if a.st == nil {
		return
	}
	d := &a.rtf
	*d = rtfScanState{step: rtfStepIntro, pick: -1, displayAs: "footnotes", styleIDs: map[string]string{}, classes: map[string]string{}}
	d.inPath = a.st.Pref(prefRTFScanInput, "")
	d.outPath = a.st.Pref(prefRTFScanOutput, "")
	if err := a.seedStyles(); err != nil {
		a.logf("rtfscan: %v", err)
	}
	list, err := a.st.List(context.Background())
	if err != nil {
		d.err = err.Error()
	} else {
		for _, s := range list {
			if s.Hidden {
				continue
			}
			d.styleNames = append(d.styleNames, s.Title)
			d.styleIDs[s.Title] = s.ID
			d.classes[s.ID] = s.Class
		}
	}
	f := a.quickCopyFormat(context.Background())
	for _, name := range d.styleNames {
		if d.styleIDs[name] == f.style {
			d.style = name
		}
	}
	if d.style == "" && len(d.styleNames) > 0 {
		d.style = d.styleNames[0]
	}
	d.locks = a.styleDefaultLocales(context.Background())
	loc := a.st.Pref(prefExportLocale, "")
	if loc == "" {
		loc = f.locale
	}
	d.locale = createBibLocaleDefault(loc)
	d.open = true
}

func (a *App) rtfScanDialog(c *ui.Context) {
	d := &a.rtf
	if !d.open {
		return
	}
	marginModal(c, &d.open, func() {
		ui.Column(c).Width(620).Gap(10).Children(func() {
			ui.Text(c, "RTF 扫描").Bold()
			switch d.step {
			case rtfStepIntro:
				a.rtfIntroPage(c)
			case rtfStepCitations:
				if d.pick >= 0 {
					a.rtfPickPage(c)
				} else {
					a.rtfCitationsPage(c)
				}
			case rtfStepStyle:
				a.rtfStylePage(c)
			case rtfStepDone:
				a.rtfDonePage(c)
			}
		})
	})
}

func (a *App) rtfIntroPage(c *ui.Context) {
	d := &a.rtf
	t := c.Theme()
	ui.Text(c, "gotero 可以自动提取、重新格式化引注，并将参考文献表插入 RTF 文件中。目前它支持以下格式的引注：").FontSize(12)
	for _, ex := range []string{"{Smith, 2009}", "Smith {2009}", "{Smith et al., 2009}", "{John Smith, 2009}", "{Smith, 2009, 10-14}", `{Smith, "Title," 2009}`, "{Jones, 2005; Smith, 2009}"} {
		ui.Text(c, ex).FontSize(12).TextColor(t.TextMuted)
	}
	ui.Text(c, "如要开始，请选择 RTF 输入文件和输出文件：").FontSize(12)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "输入文件：").FontSize(12)
		ui.Text(c, a.rtfPathLabel(d.inPath)).FontSize(12).SingleLine().Grow(1).Shrink(1)
		if ui.Button(c, "选择输入文件…").Clicked() {
			a.rtfChooseInput()
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "输出文件：").FontSize(12)
		ui.Text(c, a.rtfPathLabel(d.outPath)).FontSize(12).SingleLine().Grow(1).Shrink(1)
		if ui.Button(c, "选择输出文件…").Clicked() {
			a.rtfChooseOutput()
		}
	})
	if d.err != "" {
		ui.Text(c, d.err).FontSize(12).TextColor(t.Danger)
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, "取消").Clicked() {
			d.open = false
		}
		if ui.PrimaryButton(c, "下一步").Disabled(d.inPath == "" || d.outPath == "").Clicked() {
			a.rtfScanRun()
		}
	})
}

func (a *App) rtfPathLabel(path string) string {
	if path == "" {
		return "未选定文件"
	}
	return path
}

func (a *App) rtfChooseInput() {
	d := &a.rtf
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Title:   "选择文件进行扫描",
		Filters: []mygo.FileFilter{{Name: "富文本格式（.rtf）", Extensions: []string{"rtf"}}},
	})
	if err != nil {
		d.err = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	d.inPath = paths[0]
	d.err = ""
}

func (a *App) rtfChooseOutput() {
	d := &a.rtf
	path, err := a.saveDialog(mygo.SaveDialogOptions{
		Title:       "选择保存格式化文件的存储位置",
		DefaultPath: a.rtfScanSuggestion(d.inPath),
		Filters:     []mygo.FileFilter{{Name: "富文本格式（.rtf）", Extensions: []string{"rtf"}}},
	})
	if err != nil {
		d.err = err.Error()
		return
	}
	if path == "" {
		return
	}
	d.outPath = path
	d.err = ""
}

func (a *App) rtfScanSuggestion(in string) string {
	if in == "" {
		return "Untitled.rtf"
	}
	base := filepath.Base(in)
	if ext := filepath.Ext(base); ext != "" {
		base = base[:len(base)-len(ext)]
	}
	return base + " （已扫描）.rtf"
}

func (a *App) rtfScanRun() {
	d := &a.rtf
	if d.inPath == "" || d.outPath == "" {
		return
	}
	raw, err := os.ReadFile(d.inPath)
	if err != nil {
		d.err = "读取文件出错：" + err.Error()
		return
	}
	d.err = ""
	d.content = rtfscan.Decode(string(raw))
	d.citations = rtfscan.ParseCitations(d.content)
	d.maps = nil
	d.links = map[string]int64{}
	d.titles = map[int64]string{}
	seen := map[string]bool{}
	for _, citation := range d.citations {
		for i, text := range citation.Strings {
			if text == "" || seen[text] {
				continue
			}
			seen[text] = true
			data := citation.Data[i]
			ids, titles, err := a.rtfScanCandidates(data.Creators, data.Title, data.Date)
			if err != nil {
				d.err = "匹配出错：" + err.Error()
				return
			}
			m := rtfScanMapping{text: text}
			switch {
			case len(ids) == 0:
				m.kind = rtfScanUnmapped
			case len(ids) == 1:
				m.kind = rtfScanMapped
				m.id = ids[0]
				d.titles[ids[0]] = titles[0]
			default:
				m.kind = rtfScanAmbiguous
				m.ids = ids
				for j, id := range ids {
					d.titles[id] = titles[j]
				}
			}
			if m.id != 0 {
				d.links[m.text] = m.id
			}
			d.maps = append(d.maps, m)
		}
	}
	d.step = rtfStepCitations
}

func (a *App) rtfScanCandidates(creators, title, date string) ([]int64, []string, error) {
	var conds []store.Condition
	var names []string
	etAl := false
	if creators != "" {
		names, etAl = rtfscan.SplitCreatorNames(creators)
		for _, name := range names {
			last := rtfscan.LastName(name)
			if last == "" {
				continue
			}
			conds = append(conds, store.Condition{Condition: "lastName", Operator: "contains", Value: last})
		}
		if title != "" {
			conds = append(conds, store.Condition{Condition: "title", Operator: "contains", Value: title})
		}
	}
	conds = append(conds, store.Condition{Condition: "date", Operator: "is", Value: date})
	res, err := a.st.Find(conds, store.FindOptions{})
	if err != nil {
		return nil, nil, err
	}
	var ids []int64
	var titles []string
	for _, id := range res.Top {
		detail, err := a.st.Detail(id)
		if err != nil {
			continue
		}
		switch detail.Type {
		case "note", "attachment", "annotation":
			continue
		}
		ids = append(ids, id)
		titles = append(titles, detail.Title)
	}
	if len(ids) > 1 && len(names) > 0 {
		var keepIDs []int64
		var keepTitles []string
		for i, id := range ids {
			detail, err := a.st.Detail(id)
			if err != nil {
				continue
			}
			primaryRole := "author"
			if sc, err := zschema.Load(); err == nil {
				primaryRole = sc.PrimaryCreatorType(detail.Type)
			}
			var all, primary []rtfscan.Creator
			for _, c := range detail.Creators {
				rc := rtfscan.Creator{First: c.First, Last: c.Last}
				all = append(all, rc)
				if c.Role == primaryRole {
					primary = append(primary, rc)
				}
			}
			if rtfscan.MatchesCreators(names, all, primary, etAl) {
				keepIDs = append(keepIDs, id)
				keepTitles = append(keepTitles, titles[i])
			}
		}
		if len(keepIDs) > 0 {
			ids, titles = keepIDs, keepTitles
		}
	}
	return ids, titles, nil
}

func (a *App) rtfItemTitle(id int64) string {
	if a.rtf.titles == nil {
		a.rtf.titles = map[int64]string{}
	}
	if title, ok := a.rtf.titles[id]; ok {
		return title
	}
	title := ""
	if detail, err := a.st.Detail(id); err == nil {
		title = detail.Title
	}
	a.rtf.titles[id] = title
	return title
}

func (a *App) rtfMappingDone() bool {
	for _, m := range a.rtf.maps {
		if m.id == 0 {
			return false
		}
	}
	return true
}

func (a *App) rtfCitationsPage(c *ui.Context) {
	d := &a.rtf
	t := c.Theme()
	ui.Text(c, "校验已引用的条目").Bold()
	ui.Text(c, "请核查下面的已识别引文列表，以确保 gotero 正确选择了相应的条目。在继续下一步之前，必须解决任何未映射或不明确的引用。").FontSize(12).TextColor(t.TextMuted)
	ui.Row(c).Gap(8).Children(func() {
		ui.Text(c, "引注").FontSize(12).Bold().Grow(1)
		ui.Text(c, "条目名称").FontSize(12).Bold().Width(260)
	})
	ui.Scroll(c).Height(340).Grow(1).Children(func() {
		ui.Column(c).Gap(3).Children(func() {
			a.rtfGroup(c, "未映射引注", rtfScanUnmapped)
			a.rtfGroup(c, "含糊的引注", rtfScanAmbiguous)
			a.rtfGroup(c, "已映射的引注", rtfScanMapped)
		})
	})
	if d.err != "" {
		ui.Text(c, d.err).FontSize(12).TextColor(t.Danger)
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, "取消").Clicked() {
			d.open = false
		}
		if ui.Button(c, "后退").Clicked() {
			a.rtfRewind()
		}
		if ui.PrimaryButton(c, "下一步").Disabled(!a.rtfMappingDone()).Clicked() {
			d.step = rtfStepStyle
		}
	})
}

func (a *App) rtfGroup(c *ui.Context, label string, kind int) {
	d := &a.rtf
	t := c.Theme()
	ui.Text(c, label).FontSize(12).Bold().TextColor(t.TextMuted).Padding(8, 0, 0, 0)
	for i := range d.maps {
		if d.maps[i].kind != kind {
			continue
		}
		idx := i
		m := d.maps[i]
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, m.text).FontSize(12.5).SingleLine().Grow(1).Shrink(1)
			title := ""
			if m.id != 0 {
				title = a.rtfItemTitle(m.id)
			}
			ui.Text(c, title).FontSize(12).TextColor(t.TextMuted).Width(240).SingleLine()
			if ui.Button(c, "选择…").Clicked() {
				d.pick = idx
				d.pickQuery = ""
			}
		})
		if kind != rtfScanAmbiguous {
			continue
		}
		for _, id := range m.ids {
			itemID := id
			title := "　" + a.rtfItemTitle(itemID)
			if ui.Button(c, title).Clicked() {
				a.rtfChoose(idx, itemID)
			}
		}
	}
}

func (a *App) rtfPickPage(c *ui.Context) {
	d := &a.rtf
	ui.Text(c, "选择匹配的条目").Bold()
	ui.TextInput(c, &d.pickQuery).AutoFocus().Label("搜索条目").Placeholder("搜索条目")
	rows := a.rtfScanChoices(d.pickQuery)
	ui.Scroll(c).Height(320).Grow(1).Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			for _, row := range rows {
				itemID := row.ID
				title := row.Title
				if title == "" {
					title = "(无标题)"
				}
				if ui.Button(c, "　"+title).Clicked() {
					a.rtfChoose(d.pick, itemID)
				}
			}
		})
	})
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, "后退").Clicked() {
			d.pick = -1
		}
	})
}

func (a *App) rtfScanChoices(q string) []store.Row {
	var conds []store.Condition
	if strings.TrimSpace(q) != "" {
		conds = append(conds, store.Condition{Condition: "quicksearch-titleCreatorYear", Operator: "contains", Value: q})
	}
	res, err := a.st.Find(conds, store.FindOptions{})
	if err != nil {
		return nil
	}
	ids := res.Top
	if len(ids) > 50 {
		ids = ids[:50]
	}
	rows, err := a.st.RowsByIDs(ids, "title", false)
	if err != nil {
		return nil
	}
	out := make([]store.Row, 0, len(rows))
	for _, row := range rows {
		switch row.Type {
		case "note", "attachment", "annotation":
			continue
		}
		out = append(out, row)
	}
	return out
}

func (a *App) rtfChoose(index int, id int64) {
	d := &a.rtf
	if index < 0 || index >= len(d.maps) {
		return
	}
	m := &d.maps[index]
	delete(d.links, m.text)
	m.id = id
	m.kind = rtfScanMapped
	m.ids = nil
	d.links[m.text] = id
	d.pick = -1
	d.pickQuery = ""
}

func (a *App) rtfRewind() {
	d := &a.rtf
	d.step = rtfStepIntro
	d.maps = nil
	d.links = nil
	d.pick = -1
	d.pickQuery = ""
	d.err = ""
}

func (a *App) rtfStylePage(c *ui.Context) {
	d := &a.rtf
	t := c.Theme()
	ui.Text(c, "文档格式化").Bold()
	styleID := d.styleIDs[d.style]
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "参考文献样式:").FontSize(12)
		marginSelect(c, &d.style, d.styleNames).Grow(1).Label("参考文献样式")
	})
	lock := d.locks[styleID]
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "语言：").FontSize(12)
		labels := make([]string, 0, len(createBibLocales))
		shown := bibLocaleLabel(d.locale)
		if lock != "" {
			shown = bibLocaleLabel(lock)
		}
		for _, l := range createBibLocales {
			labels = append(labels, l.label)
		}
		sel := marginSelect(c, &shown, labels).Grow(1).Label("语言")
		sel.Disabled(lock != "")
		if lock == "" && sel.Changed() {
			if id := bibLocaleID(shown); id != "" {
				d.locale = id
			}
		}
	})
	if d.classes[styleID] == "note" {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "引注显示为:").FontSize(12)
			ui.Radio(c, &d.displayAs, "footnotes", "脚注")
			ui.Radio(c, &d.displayAs, "endnotes", "尾注")
		})
	}
	if d.msg != "" {
		ui.Text(c, d.msg).FontSize(12).TextColor(t.TextMuted)
	}
	if d.err != "" {
		ui.Text(c, d.err).FontSize(12).TextColor(t.Danger)
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, "取消").Clicked() {
			d.open = false
		}
		if ui.Button(c, "后退").Clicked() {
			a.rtfRewind()
		}
		if ui.PrimaryButton(c, "完成").Disabled(d.busy).Clicked() {
			a.rtfScanWrite()
		}
	})
}

func (a *App) rtfDonePage(c *ui.Context) {
	d := &a.rtf
	t := c.Theme()
	ui.Text(c, "RTF 扫描完成").Bold()
	ui.Text(c, "您的文档扫描和处理完成。请检查确保其格式正确。").FontSize(12)
	ui.Text(c, d.outPath).FontSize(12).TextColor(t.TextMuted).SingleLine()
	if d.err != "" {
		ui.Text(c, d.err).FontSize(12).TextColor(t.Danger)
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.PrimaryButton(c, "完成").Clicked() {
			d.open = false
		}
	})
}

func (a *App) rtfScanWrite() {
	d := &a.rtf
	if d.busy {
		return
	}
	styleID := d.styleIDs[d.style]
	if styleID == "" {
		d.err = "先选一个样式"
		return
	}
	locale := d.locale
	if d.locks[styleID] != "" {
		locale = ""
	}
	keys := map[string]string{}
	ids := make([]int64, 0, len(d.maps))
	seen := map[int64]bool{}
	for _, m := range d.maps {
		if m.id == 0 {
			d.err = "先为每条引注选择条目"
			return
		}
		_, key, err := a.st.ItemLibrary(m.id)
		if err != nil {
			d.err = err.Error()
			return
		}
		keys[m.text] = key
		if !seen[m.id] {
			seen[m.id] = true
			ids = append(ids, m.id)
		}
	}
	if err := a.st.SetPref(prefRTFScanInput, d.inPath); err != nil {
		a.logf("rtfscan: %v", err)
	}
	if err := a.st.SetPref(prefRTFScanOutput, d.outPath); err != nil {
		a.logf("rtfscan: %v", err)
	}
	if d.locks[styleID] == "" && d.locale != "" {
		if err := a.st.SetPref(prefExportLocale, d.locale); err != nil {
			a.logf("rtfscan: %v", err)
		}
	}
	out := d.outPath
	displayAs := d.displayAs
	content := d.content
	citations := d.citations
	note := d.classes[styleID] == "note"
	d.busy = true
	d.msg = "正在格式化 RTF 文档…"
	d.err = ""
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		doc, err := a.rtfScanDocument(ctx, styleID, locale, displayAs, ids, citations, keys, note, content)
		if err != nil {
			a.onUI(func() {
				d.busy = false
				d.msg = ""
				d.err = "格式化出错：" + err.Error()
				a.invalidate()
			})
			return
		}
		if err := os.WriteFile(out, []byte(rtfscan.Encode(doc)), 0o644); err != nil {
			a.onUI(func() {
				d.busy = false
				d.msg = ""
				d.err = "保存出错：" + err.Error()
				a.invalidate()
			})
			return
		}
		a.onUI(func() {
			d.busy = false
			d.msg = ""
			d.step = rtfStepDone
			a.invalidate()
		})
	})
}

func (a *App) rtfScanDocument(ctx context.Context, styleID, locale, displayAs string, ids []int64, citations []rtfscan.Citation, keys map[string]string, note bool, content string) (string, error) {
	if len(ids) == 0 {
		return content, nil
	}
	items, err := a.copyItems(ctx, ids)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "", errors.New("没有可格式化的文献")
	}
	if a.imp.rtfDoc != nil {
		return a.imp.rtfDoc(ctx, styleID, locale, displayAs, items, citations, keys, note, content)
	}
	if a.styleDefaultLocales(ctx)[styleID] != "" {
		locale = ""
	}
	svc, err := a.citeRuntime()
	if err != nil {
		return "", err
	}
	engine, err := svc.Acquire(ctx, styleID, locale, "rtf")
	if err != nil {
		return "", err
	}
	conv, err := cite.NewConverter(locale)
	if err != nil {
		return "", err
	}
	cslItems := make([]map[string]any, 0, len(items))
	for _, item := range items {
		csl, err := conv.ItemToCSL(item)
		if err != nil {
			return "", err
		}
		cslItems = append(cslItems, csl)
	}
	if err := engine.Put(ctx, cslItems...); err != nil {
		return "", err
	}
	renderer := &rtfScanRenderer{ctx: ctx, engine: engine, keys: keys, note: engine.Class() == "note"}
	return rtfscan.ReplaceCitations(content, citations, renderer, rtfscan.FormatOptions{DisplayAs: displayAs})
}

type rtfScanRenderer struct {
	ctx    context.Context
	engine *cite.Engine
	keys   map[string]string
	note   bool
}

func (r *rtfScanRenderer) NoteStyle() bool { return r.note }

func (r *rtfScanRenderer) Citation(c rtfscan.Citation) (string, error) {
	items := make([]cite.CitationItem, 0, len(c.Strings))
	for i, text := range c.Strings {
		key := r.keys[text]
		if key == "" {
			return "", fmt.Errorf("引注未映射：%s", text)
		}
		item := cite.CitationItem{ID: key, SuppressAuthor: c.SuppressAuthor && !r.note}
		if i < len(c.Pages) && c.Pages[i] != "" {
			item.Locator = c.Pages[i]
			item.Label = "page"
		}
		items = append(items, item)
	}
	return r.engine.Citation(r.ctx, items, "rtf")
}

func (r *rtfScanRenderer) Bibliography() (string, error) {
	res, err := r.engine.Bibliography(r.ctx, nil, "rtf")
	if err != nil {
		return "", err
	}
	if res == nil || res.Kind != "bibliography" {
		return "", nil
	}
	return res.Output, nil
}
