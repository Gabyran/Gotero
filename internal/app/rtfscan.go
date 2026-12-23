package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/i18n"
	"gotero/internal/rtfscan"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

func odfText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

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

type rtfScanSignals struct {
	open      *ui.Signal[bool]
	step      *ui.Signal[int]
	inPath    *ui.Signal[string]
	outPath   *ui.Signal[string]
	pick      *ui.Signal[int]
	pickQuery *ui.Signal[string]
	style     *ui.Signal[string]
	locale    *ui.Signal[string]
	shownLoc  *ui.Signal[string]
	displayAs *ui.Signal[string]
	msg       *ui.Signal[string]
	err       *ui.Signal[string]
	busy      *ui.Signal[bool]
	mapsRev   *ui.Signal[int]
}

type rtfScanState struct {
	once sync.Once
	s    *rtfScanSignals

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

func (d *rtfScanState) sig() *rtfScanSignals {
	d.once.Do(func() {
		d.s = &rtfScanSignals{
			open:      ui.NewSignal(d.open),
			step:      ui.NewSignal(d.step),
			inPath:    ui.NewSignal(d.inPath),
			outPath:   ui.NewSignal(d.outPath),
			pick:      ui.NewSignal(d.pick),
			pickQuery: ui.NewSignal(d.pickQuery),
			style:     ui.NewSignal(d.style),
			locale:    ui.NewSignal(d.locale),
			shownLoc:  ui.NewSignal(d.shownLocale()),
			displayAs: ui.NewSignal(d.displayAs),
			msg:       ui.NewSignal(d.msg),
			err:       ui.NewSignal(d.err),
			busy:      ui.NewSignal(d.busy),
			mapsRev:   ui.NewSignal(0),
		}
	})
	return d.s
}

func (d *rtfScanState) shownLocale() string {
	styleID := d.styleIDs[d.style]
	if lock := d.locks[styleID]; lock != "" {
		return bibLocaleLabel(lock)
	}
	return bibLocaleLabel(d.locale)
}

func (d *rtfScanState) syncSignals() {
	rs := d.sig()
	rs.open.Set(d.open)
	rs.step.Set(d.step)
	rs.inPath.Set(d.inPath)
	rs.outPath.Set(d.outPath)
	rs.pick.Set(d.pick)
	rs.pickQuery.Set(d.pickQuery)
	rs.style.Set(d.style)
	rs.locale.Set(d.locale)
	rs.shownLoc.Set(d.shownLocale())
	rs.displayAs.Set(d.displayAs)
	rs.msg.Set(d.msg)
	rs.err.Set(d.err)
	rs.busy.Set(d.busy)
	bumpRev(rs.mapsRev)
}

func (a *App) openRTFScan() {
	if a.st == nil {
		return
	}
	d := &a.rtf
	d.open = false
	d.step = rtfStepIntro
	d.inPath = a.st.Pref(prefRTFScanInput, "")
	d.outPath = a.st.Pref(prefRTFScanOutput, "")
	d.content = ""
	d.citations = nil
	d.maps = nil
	d.links = nil
	d.titles = nil
	d.pick = -1
	d.pickQuery = ""
	d.styleNames = nil
	d.styleIDs = map[string]string{}
	d.classes = map[string]string{}
	d.style = ""
	d.locale = ""
	d.locks = nil
	d.displayAs = "footnotes"
	d.msg = ""
	d.err = ""
	d.busy = false

	if err := a.seedStyles(); err != nil {
		a.logf("rtfscan: %v", err)
	}
	list, err := a.st.List(context.Background())
	if err != nil {
		d.err = err.Error()
	} else {
		for _, st := range list {
			if st.Hidden {
				continue
			}
			d.styleNames = append(d.styleNames, st.Title)
			d.styleIDs[st.Title] = st.ID
			d.classes[st.ID] = st.Class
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
	a.syncUI(func() { d.syncSignals() })
}

func (a *App) rtfScanDialog() {
	d := &a.rtf
	rs := d.sig()
	ui.Watch(rs.open.Get, func(on, _ bool) {
		d.open = on
	})
	marginModal(rs.open, func() {
		ui.Column().Style(s.Width(620), s.Gap(spacePair)).Children(func() {
			ui.Text("RTF 扫描").Style(s.FontWeight(s.Bold))
			type rtfPageKey struct {
				step   int
				pickOn bool
			}
			ui.DynamicOn(func() rtfPageKey {
				return rtfPageKey{step: rs.step.Get(), pickOn: rs.pick.Get() >= 0}
			}, func(k rtfPageKey) {
				switch k.step {
				case rtfStepIntro:
					a.rtfIntroPage()
				case rtfStepCitations:
					if k.pickOn {
						a.rtfPickPage()
					} else {
						a.rtfCitationsPage()
					}
				case rtfStepStyle:
					a.rtfStylePage()
				case rtfStepDone:
					a.rtfDonePage()
				}
			})
		})
	})
}

func (a *App) rtfIntroPage() {
	d := &a.rtf
	rs := d.sig()
	ui.Text(odfText(
		"Gotero 可以自动提取、重新格式化引注，并将参考文献表插入 RTF 或 LibreOffice Writer（.odt）文件中。目前它支持以下格式的引注：",
		"Gotero can automatically extract and reformat citations and insert a bibliography into RTF or LibreOffice Writer (.odt) files. Supported citation formats:",
	)).Style(s.FontSize(12))
	for _, ex := range []string{"{Smith, 2009}", "Smith {2009}", "{Smith et al., 2009}", "{John Smith, 2009}", "{Smith, 2009, 10-14}", `{Smith, "Title," 2009}`, "{Jones, 2005; Smith, 2009}"} {
		ui.Text(ex).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	}
	ui.Text(odfText("如要开始，请选择 RTF 或 ODT 输入文件和输出文件：", "Select an RTF or ODT input file and output file to begin:")).Style(s.FontSize(12))
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text("输入文件：").Style(s.FontSize(12))
		ui.Text(func() string { return a.rtfPathLabel(rs.inPath.Get()) }).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.Shrink(1))
		ui.Button("选择输入文件…").OnClick(a.rtfChooseInput)
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text("输出文件：").Style(s.FontSize(12))
		ui.Text(func() string { return a.rtfPathLabel(rs.outPath.Get()) }).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.Shrink(1))
		ui.Button("选择输出文件…").OnClick(a.rtfChooseOutput)
	})
	ui.Show(func() bool { return rs.err.Get() != "" }, func() {
		ui.Text(rs.err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
		ui.Button("取消").OnClick(func() {
			d.open = false
			rs.open.Set(false)
		})
		ui.PrimaryButton("下一步").
			Disabled(func() bool { return rs.inPath.Get() == "" || rs.outPath.Get() == "" }).
			OnClick(a.rtfScanRun)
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
		Title: odfText("选择文件进行扫描", "Choose File to Scan"),
		Filters: []mygo.FileFilter{
			{Name: odfText("RTF / LibreOffice Writer（.rtf, .odt）", "RTF / LibreOffice Writer (.rtf, .odt)"), Extensions: []string{"rtf", "odt"}},
			{Name: odfText("富文本格式（.rtf）", "Rich Text Format (.rtf)"), Extensions: []string{"rtf"}},
			{Name: odfText("OpenDocument 文本文档（.odt）", "OpenDocument Text (.odt)"), Extensions: []string{"odt"}},
		},
	})
	if err != nil {
		d.err = err.Error()
		d.sig().err.Set(d.err)
		return
	}
	if len(paths) == 0 {
		return
	}
	d.inPath = paths[0]
	d.err = ""
	rs := d.sig()
	rs.inPath.Set(d.inPath)
	rs.err.Set("")
}

func (a *App) rtfChooseOutput() {
	d := &a.rtf
	filters := []mygo.FileFilter{{Name: odfText("富文本格式（.rtf）", "Rich Text Format (.rtf)"), Extensions: []string{"rtf"}}}
	if rtfscan.IsODFPath(d.inPath) {
		filters = []mygo.FileFilter{{Name: odfText("OpenDocument 文本文档（.odt）", "OpenDocument Text (.odt)"), Extensions: []string{"odt"}}}
	}
	path, err := a.saveDialog(mygo.SaveDialogOptions{
		Title:       odfText("选择保存格式化文件的存储位置", "Choose Output File Location"),
		DefaultPath: a.rtfScanSuggestion(d.inPath),
		Filters:     filters,
	})
	if err != nil {
		d.err = err.Error()
		d.sig().err.Set(d.err)
		return
	}
	if path == "" {
		return
	}
	d.outPath = path
	d.err = ""
	rs := d.sig()
	rs.outPath.Set(d.outPath)
	rs.err.Set("")
}

func (a *App) rtfScanSuggestion(in string) string {
	if in == "" {
		return "Untitled.rtf"
	}
	base := filepath.Base(in)
	if ext := filepath.Ext(base); ext != "" {
		base = base[:len(base)-len(ext)]
	}
	if rtfscan.IsODFPath(in) {
		return base + " (Cited).odt"
	}
	return base + " （已扫描）.rtf"
}

func (a *App) rtfScanRun() {
	d := &a.rtf
	if d.inPath == "" || d.outPath == "" {
		return
	}
	d.err = ""
	if rtfscan.IsODFPath(d.inPath) {
		citations, err := rtfscan.ScanODF(d.inPath)
		if err != nil {
			d.err = odfText("读取文件出错：", "Failed to read file: ") + err.Error()
			d.sig().err.Set(d.err)
			return
		}
		d.content = ""
		d.citations = citations
	} else {
		raw, err := os.ReadFile(d.inPath)
		if err != nil {
			d.err = "读取文件出错：" + err.Error()
			d.sig().err.Set(d.err)
			return
		}
		d.content = rtfscan.Decode(string(raw))
		d.citations = rtfscan.ParseCitations(d.content)
	}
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
				d.sig().err.Set(d.err)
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
	d.syncSignals()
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
			for _, cr := range detail.Creators {
				rc := rtfscan.Creator{First: cr.First, Last: cr.Last}
				all = append(all, rc)
				if cr.Role == primaryRole {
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

func (a *App) rtfCitationsPage() {
	d := &a.rtf
	rs := d.sig()
	ui.Text("校验已引用的条目").Style(s.FontWeight(s.Bold))
	ui.Text("请核查下面的已识别引文列表，以确保 Gotero 正确选择了相应的条目。在继续下一步之前，必须解决任何未映射或不明确的引用。").
		Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
		ui.Text("引注").Style(s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1))
		ui.Text("条目名称").Style(s.FontSize(12), s.FontWeight(s.Bold), s.Width(260))
	})
	ui.ScrollView().Style(s.Height(340), s.Grow(1)).Children(func() {
		ui.DynamicOn(rs.mapsRev.Get, func(int) {
			ui.Column().Style(s.Gap(spaceTight)).Children(func() {
				a.rtfGroup("未映射引注", rtfScanUnmapped)
				a.rtfGroup("含糊的引注", rtfScanAmbiguous)
				a.rtfGroup("已映射的引注", rtfScanMapped)
			})
		})
	})
	ui.Show(func() bool { return rs.err.Get() != "" }, func() {
		ui.Text(rs.err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
		ui.Button("取消").OnClick(func() {
			d.open = false
			rs.open.Set(false)
		})
		ui.Button("后退").OnClick(a.rtfRewind)
		ui.PrimaryButton("下一步").
			Disabled(func() bool {
				rs.mapsRev.Get()
				return !a.rtfMappingDone()
			}).
			OnClick(func() {
				d.step = rtfStepStyle
				rs.step.Set(rtfStepStyle)
			})
	})
}

func (a *App) rtfGroup(label string, kind int) {
	d := &a.rtf
	rs := d.sig()
	ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.Padding(spaceGroup, 0, 0, 0))
	for i := range d.maps {
		if d.maps[i].kind != kind {
			continue
		}
		idx := i
		m := d.maps[i]
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Text(m.text).Style(s.FontSize(12.5), s.SingleLine(true), s.Grow(1), s.Shrink(1))
			title := ""
			if m.id != 0 {
				title = a.rtfItemTitle(m.id)
			}
			ui.Text(title).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(240), s.SingleLine(true))
			ui.Button("选择…").OnClick(func() {
				d.pick = idx
				d.pickQuery = ""
				rs.pickQuery.Set("")
				rs.pick.Set(idx)
			})
		})
		if kind != rtfScanAmbiguous {
			continue
		}
		for _, id := range m.ids {
			itemID := id
			title := "　" + a.rtfItemTitle(itemID)
			ui.Button(title).OnClick(func() {
				a.rtfChoose(idx, itemID)
			})
		}
	}
}

func (a *App) rtfPickPage() {
	d := &a.rtf
	rs := d.sig()
	rows := ui.NewMemoFunc(func() []store.Row {
		return a.rtfScanChoices(rs.pickQuery.Get())
	}, nil)
	ui.Text("选择匹配的条目").Style(s.FontWeight(s.Bold))
	ui.TextInput(rs.pickQuery).Placeholder("搜索条目").
		OnChange(func() { d.pickQuery = rs.pickQuery.Peek() }).
		AutoFocus().Label("搜索条目")
	ui.ScrollView().Style(s.Height(320), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(spaceTight)).Children(func() {
			ui.For(rows, func(r store.Row) int64 { return r.ID }, func(row store.Row) {
				itemID := row.ID
				title := row.Title
				if title == "" {
					title = "(无标题)"
				}
				ui.Button("　" + title).OnClick(func() {
					a.rtfChoose(d.pick, itemID)
				})
			})
		})
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
		ui.Button("后退").OnClick(func() {
			d.pick = -1
			rs.pick.Set(-1)
		})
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
	d.syncSignals()
}

func (a *App) rtfRewind() {
	d := &a.rtf
	d.step = rtfStepIntro
	d.maps = nil
	d.links = nil
	d.pick = -1
	d.pickQuery = ""
	d.err = ""
	d.syncSignals()
}

func (a *App) rtfStylePage() {
	d := &a.rtf
	rs := d.sig()
	localeLabels := make([]string, 0, len(createBibLocales))
	for _, l := range createBibLocales {
		localeLabels = append(localeLabels, l.label)
	}
	styleLock := func() string {
		st := rs.style.Get()
		return d.locks[d.styleIDs[st]]
	}
	isNoteStyle := func() bool {
		st := rs.style.Get()
		return d.classes[d.styleIDs[st]] == "note"
	}

	ui.Text("文档格式化").Style(s.FontWeight(s.Bold))
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text("参考文献样式:").Style(s.FontSize(12))
		marginSelect(rs.style, func() []string { return d.styleNames }).
			Style(s.Grow(1)).Label("参考文献样式").OnChange(func() {
			d.style = rs.style.Peek()
			rs.shownLoc.Set(d.shownLocale())
		})
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text("语言：").Style(s.FontSize(12))
		marginSelect(rs.shownLoc, localeLabels).
			Style(s.Grow(1)).Label("语言").
			Disabled(func() bool { return styleLock() != "" }).
			OnChange(func() {
				if d.locks[d.styleIDs[d.style]] != "" {
					return
				}
				if id := bibLocaleID(rs.shownLoc.Peek()); id != "" {
					d.locale = id
					rs.locale.Set(id)
				}
			})
	})
	ui.Show(isNoteStyle, func() {
		ui.Row().Style(s.Gap(spacePair), s.Align(s.Center)).Children(func() {
			ui.Text("引注显示为:").Style(s.FontSize(12))
			ui.Radio(rs.displayAs, "footnotes", "脚注").OnChange(func() { d.displayAs = rs.displayAs.Peek() })
			ui.Radio(rs.displayAs, "endnotes", "尾注").OnChange(func() { d.displayAs = rs.displayAs.Peek() })
		})
	})
	ui.Show(func() bool { return rs.msg.Get() != "" }, func() {
		ui.Text(rs.msg).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	ui.Show(func() bool { return rs.err.Get() != "" }, func() {
		ui.Text(rs.err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
		ui.Button("取消").OnClick(func() {
			d.open = false
			rs.open.Set(false)
		})
		ui.Button("后退").OnClick(a.rtfRewind)
		ui.PrimaryButton("完成").Disabled(rs.busy).OnClick(a.rtfScanWrite)
	})
}

func (a *App) rtfDonePage() {
	d := &a.rtf
	rs := d.sig()
	title := "RTF 扫描完成"
	if rtfscan.IsODFPath(d.inPath) {
		title = odfText("ODF 扫描完成", "ODF Scan Complete")
	}
	ui.Text(title).Style(s.FontWeight(s.Bold))
	ui.Text("您的文档扫描和处理完成。请检查确保其格式正确。").Style(s.FontSize(12))
	ui.Text(rs.outPath).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	ui.Show(func() bool { return rs.err.Get() != "" }, func() {
		ui.Text(rs.err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
		ui.PrimaryButton("完成").OnClick(func() {
			d.open = false
			rs.open.Set(false)
		})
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
		d.sig().err.Set(d.err)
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
			d.sig().err.Set(d.err)
			return
		}
		_, key, err := a.st.ItemLibrary(m.id)
		if err != nil {
			d.err = err.Error()
			d.sig().err.Set(d.err)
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
	inPath := d.inPath
	isODF := rtfscan.IsODFPath(inPath)
	out := d.outPath
	displayAs := d.displayAs
	content := d.content
	citations := d.citations
	note := d.classes[styleID] == "note"
	d.busy = true
	if isODF {
		d.msg = odfText("正在格式化 ODF 文档…", "Formatting ODF document…")
	} else {
		d.msg = "正在格式化 RTF 文档…"
	}
	d.err = ""
	d.syncSignals()
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if isODF {
			if err := a.rtfScanODF(ctx, styleID, locale, displayAs, ids, keys, inPath, out); err != nil {
				a.onUI(func() {
					d.busy = false
					d.msg = ""
					d.err = odfText("格式化出错：", "Formatting error: ") + err.Error()
					d.syncSignals()
				})
				return
			}
			a.onUI(func() {
				d.busy = false
				d.msg = ""
				d.step = rtfStepDone
				d.syncSignals()
			})
			return
		}
		doc, err := a.rtfScanDocument(ctx, styleID, locale, displayAs, ids, citations, keys, note, content)
		if err != nil {
			a.onUI(func() {
				d.busy = false
				d.msg = ""
				d.err = "格式化出错：" + err.Error()
				d.syncSignals()
			})
			return
		}
		if err := os.WriteFile(out, []byte(rtfscan.Encode(doc)), 0o644); err != nil {
			a.onUI(func() {
				d.busy = false
				d.msg = ""
				d.err = "保存出错：" + err.Error()
				d.syncSignals()
			})
			return
		}
		a.onUI(func() {
			d.busy = false
			d.msg = ""
			d.step = rtfStepDone
			d.syncSignals()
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

func (a *App) rtfScanODF(ctx context.Context, styleID, locale, displayAs string, ids []int64, keys map[string]string, inPath, outPath string) error {
	if len(ids) == 0 {
		return rtfscan.FormatODF(inPath, outPath, nil, rtfscan.FormatOptions{DisplayAs: displayAs})
	}
	items, err := a.copyItems(ctx, ids)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return errors.New("没有可格式化的文献")
	}
	if a.styleDefaultLocales(ctx)[styleID] != "" {
		locale = ""
	}
	svc, err := a.citeRuntime()
	if err != nil {
		return err
	}
	engine, err := svc.Acquire(ctx, styleID, locale, "text")
	if err != nil {
		return err
	}
	conv, err := cite.NewConverter(locale)
	if err != nil {
		return err
	}
	cslItems := make([]map[string]any, 0, len(items))
	for _, item := range items {
		csl, err := conv.ItemToCSL(item)
		if err != nil {
			return err
		}
		cslItems = append(cslItems, csl)
	}
	if err := engine.Put(ctx, cslItems...); err != nil {
		return err
	}
	renderer := &rtfScanRenderer{ctx: ctx, engine: engine, keys: keys, note: engine.Class() == "note", format: "text"}
	return rtfscan.FormatODF(inPath, outPath, renderer, rtfscan.FormatOptions{DisplayAs: displayAs})
}

type rtfScanRenderer struct {
	ctx    context.Context
	engine *cite.Engine
	keys   map[string]string
	note   bool
	format string
}

func (r *rtfScanRenderer) outFormat() string {
	if r.format != "" {
		return r.format
	}
	return "rtf"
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
	return r.engine.Citation(r.ctx, items, r.outFormat())
}

func (r *rtfScanRenderer) Bibliography() (string, error) {
	res, err := r.engine.Bibliography(r.ctx, nil, r.outFormat())
	if err != nil {
		return "", err
	}
	if res == nil || res.Kind != "bibliography" {
		return "", nil
	}
	return res.Output, nil
}
