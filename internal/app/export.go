package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const rdfTranslator = "14763d24-8ba0-45df-8f52-b8d1108e7ac9"

type exportFormat struct {
	id      string
	label   string
	target  string
	options map[string]any
	config  map[string]any
}

var builtinFormats = []exportFormat{
	{id: "9cb70025-a888-4a29-a210-93ec52da40d4", label: "BibTeX", target: "bib", options: map[string]any{"exportCharset": "UTF-8", "exportNotes": true, "exportFileData": false, "useJournalAbbreviation": false, optOmitFields: ""}},
	{id: "bc03b4fe-436d-4a1f-ba59-de4d2d7a63f7", label: "CSL JSON", target: "json"},
	{id: "32d59d2d-b65a-4da4-b0a3-bdd3cfb979e7", label: "RIS", target: "ris", options: map[string]any{"exportCharset": "UTF-8", "exportNotes": true, "exportFileData": false}},
	{id: rdfTranslator, label: "Zotero RDF", target: "rdf", options: map[string]any{"exportNotes": true, "exportFileData": false}},
}

var exportPrimaryFormats = []struct {
	label string
	desc  string
}{
	{"BibTeX", "LaTeX、Overleaf 用"},
	{"RIS", "EndNote、NoteExpress 都读得懂"},
	{"CSL JSON", "Pandoc、Quarto 写作用"},
	{"Zotero RDF", "连笔记和附件一起，换电脑备份用"},
}

type exportSignals struct {
	choice       *ui.Signal[string]
	fmtMode      *ui.Signal[string]
	otherShown   *ui.Signal[string]
	moreOpen     *ui.Signal[bool]
	enc          *ui.Signal[string]
	includeColls *ui.Signal[bool]
	annot        *ui.Signal[bool]
	exporting    *ui.Signal[bool]
	errTitle     *ui.Signal[string]
	errMsg       *ui.Signal[string]
	lastPath     *ui.Signal[string]
	optRev       *ui.Signal[int]
}

type exportDialog struct {
	once sync.Once
	s    *exportSignals

	ids          []int64
	coll         int64
	colls        bool
	includeColls bool
	name         string
	formats      []exportFormat
	labels       []string
	choice       string
	otherChoice  string
	lastLabel    string
	saved        map[string]any
	checks       map[string]*bool
	enc          string
	omit         string
	annot        bool
	moreOpen     bool
	exporting    bool
	lastPath     string
	errTitle     string
	errMsg       string
	shown        string
	height       int
	msg          string
}

func (d *exportDialog) sig() *exportSignals {
	d.once.Do(func() {
		_, others := d.partitionFormats()
		fmtMode := d.choice
		if !isPrimaryExportFormat(d.choice) && len(others) > 0 {
			fmtMode = "other"
		}
		otherShown := tr("CSV、MODS...")
		if fmtMode == "other" && d.otherChoice != "" {
			otherShown = d.otherChoice
		}
		d.s = &exportSignals{
			choice:       ui.NewSignal(d.choice),
			fmtMode:      ui.NewSignal(fmtMode),
			otherShown:   ui.NewSignal(otherShown),
			moreOpen:     ui.NewSignal(d.moreOpen),
			enc:          ui.NewSignal(d.enc),
			includeColls: ui.NewSignal(d.includeColls),
			annot:        ui.NewSignal(d.annot),
			exporting:    ui.NewSignal(d.exporting),
			errTitle:     ui.NewSignal(d.errTitle),
			errMsg:       ui.NewSignal(d.errMsg),
			lastPath:     ui.NewSignal(d.lastPath),
			optRev:       ui.NewSignal(0),
		}
	})
	return d.s
}

func (d *exportDialog) syncErrAndBusy() {
	es := d.sig()
	es.exporting.Set(d.exporting)
	es.errTitle.Set(d.errTitle)
	es.errMsg.Set(d.errMsg)
	es.lastPath.Set(d.lastPath)
}

func (a *App) exportFormats() []exportFormat {
	var out []exportFormat
	for _, f := range native.Formats() {
		if f.Export == nil || f.Label == "" {
			continue
		}
		out = append(out, exportFormat{id: f.ID, label: f.Label, target: f.Target, options: f.DisplayOptions, config: f.ConfigOptions})
	}
	if len(out) == 0 {
		return builtinFormats
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].label) < strings.ToLower(out[j].label) })
	return out
}

func (d *exportDialog) format() exportFormat {
	for _, f := range d.formats {
		if f.label == d.choice {
			return f
		}
	}
	return d.formats[0]
}

func isPrimaryExportFormat(label string) bool {
	for _, p := range exportPrimaryFormats {
		if p.label == label {
			return true
		}
	}
	return false
}

func (d *exportDialog) partitionFormats() ([]exportFormat, []exportFormat) {
	byLabel := make(map[string]exportFormat, len(d.formats))
	for _, f := range d.formats {
		byLabel[f.label] = f
	}
	var primary []exportFormat
	used := map[string]bool{}
	for _, p := range exportPrimaryFormats {
		if f, ok := byLabel[p.label]; ok {
			primary = append(primary, f)
			used[f.label] = true
		}
	}
	var others []exportFormat
	for _, f := range d.formats {
		if !used[f.label] {
			others = append(others, f)
		}
	}
	return primary, others
}

func defaultOtherFormat(labels []string) string {
	for _, want := range []string{"CSV", "MODS", "BibLaTeX"} {
		for _, l := range labels {
			if l == want {
				return l
			}
		}
	}
	if len(labels) > 0 {
		return labels[0]
	}
	return ""
}

func (a *App) exportIDs(ids []int64, name string) {
	a.exportScope(ids, name, 0, false)
}

func (a *App) exportScope(ids []int64, name string, coll int64, withColls bool) {
	formats := a.exportFormats()
	d := &exportDialog{
		ids:          ids,
		coll:         coll,
		colls:        withColls,
		includeColls: true,
		name:         name,
		formats:      formats,
		saved:        a.exportSettings(),
	}
	if len(ids) == 0 {
		a.setStatus(tr("没有可导出的条目"))
	}
	last := a.st.Pref("export.translator", rdfTranslator)
	for _, f := range formats {
		d.labels = append(d.labels, f.label)
		if f.id == last {
			d.choice = f.label
			d.lastLabel = f.label
		}
	}
	if d.choice == "" {
		d.choice = formats[0].label
	}
	if !isPrimaryExportFormat(d.choice) {
		d.otherChoice = d.choice
	}
	f := d.format()
	d.height = exportDialogHeight(f)
	a.syncExportFormat(d, f)
	a.imp.exp = d
	bumpRev(a.imp.sig(a).expRev)
	if a.win == nil {
		return
	}
	if a.imp.expWin != nil {
		a.imp.expWin.Focus()
		return
	}
	a.imp.expWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("导出…"),
		Width:     480,
		Height:    600,
		MinWidth:  420,
		MinHeight: 420,
		Content:   ui.View(a.exportView),
	})
	a.imp.expWin.OnClosed(func() { a.imp.expWin = nil })
	a.imp.expWin.Show()
	a.imp.expWin.Focus()
}

func (a *App) exportItem(id int64) {
	a.exportIDs([]int64{id}, "导出的条目")
}

func (a *App) exportColl(id int64, name string) {
	ids, err := a.st.TopItemIDs(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.exportScope(ids, name, id, true)
}

func (a *App) exportSelectFormat(d *exportDialog, label string) {
	d.choice = label
	f := d.format()
	a.syncExportFormat(d, f)
	es := d.sig()
	es.choice.Set(label)
	if isPrimaryExportFormat(label) {
		es.fmtMode.Set(label)
		es.otherShown.Set(tr("CSV、MODS..."))
	} else {
		d.otherChoice = label
		es.fmtMode.Set("other")
		es.otherShown.Set(label)
	}
	es.enc.Set(d.enc)
	es.annot.Set(d.annot)
	bumpRev(es.optRev)
}

func (a *App) exportView() {
	a.useTheme()
	a.langScope(func() {
		ui.DynamicOn(a.imp.sig(a).expRev.Get, func(int) {
			d := a.imp.exp
			if d == nil {
				return
			}
			f := d.format()
			a.syncExportFormat(d, f)
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
				a.exportHeaderView(d)
				if len(d.ids) == 0 {
					a.exportEmptyView()
				} else {
					a.exportBodyView(d)
				}
				a.exportFooterView(d)
			})
		})
	})
}

func (a *App) exportHeaderView(d *exportDialog) {
	title := tr("导出")
	subtitle := tr("导出选中的条目。")
	if len(d.ids) > 0 {
		title = trf("导出 %d 个条目", len(d.ids))
		if d.colls && d.name != "" {
			subtitle = trf("来自「%s」。", d.name)
		}
	}
	ui.Column().Style(
		s.Width(s.Fill), s.NoShrink(true), s.Padding(spaceInset, spaceEdge, spaceInset, spaceEdge), s.Gap(spaceTight),
		s.BorderWidth(s.Edges{Bottom: 1}), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		ui.Text(title).Style(s.Font(settingsTitleFont), s.FontSize(19), s.FontWeight(600), s.LineHeight(1.3), s.TextColor(s.Palette.Text))
		ui.Text(subtitle).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) exportEmptyView() {
	ui.Column().Style(
		s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill),
		s.Align(s.Center), s.Justify(s.Center), s.Padding(spaceSection), s.Gap(spaceGroup),
	).Children(func() {
		ui.Icon(icons.Get("inbox")).Style(s.FontSize(34), s.TextColor(marginStyle.InkQuaternary))
		ui.Text(tr("现在没有选中条目")).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text), s.Margin(spaceTight, 0, 0, 0))
		ui.Text(tr("先在列表里选几条再导出；\n想导出整个分类，在左边右键它，选「导出分类…」。")).
			Style(s.FontSize(12), s.LineHeight(1.55), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
	})
}

func (a *App) exportBodyView(d *exportDialog) {
	es := d.sig()
	ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(spaceInset, spaceEdge, spaceInset, spaceEdge), s.Gap(spacePair)).Children(func() {
		ui.Show(func() bool { return es.errTitle.Get() != "" || es.errMsg.Get() != "" }, func() {
			a.exportErrorBanner(d)
		})
		a.exportFormatSection(d)
		a.exportOptionsSection(d)
		a.exportMoreOptionsSection(d)
	})
}

func (a *App) exportErrorBanner(d *exportDialog) {
	es := d.sig()
	ui.Row().Style(
		s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Radius(10),
		s.Background(marginStyle.MarkSoft),
		s.BorderWidth(1), s.BorderColor(marginStyle.Mark.Alpha(0.35)),
		s.Align(s.Start),
	).Children(func() {
		ui.Icon(icons.Get("circle-alert")).Style(s.FontSize(16), s.TextColor(marginStyle.Mark), s.Margin(spaceHair, 0, 0, 0), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
			ui.Show(func() bool { return es.errTitle.Get() != "" }, func() {
				ui.Text(es.errTitle).Style(s.FontSize(13), s.FontWeight(600), s.LineHeight(1.3), s.TextColor(marginStyle.Mark))
			})
			ui.Show(func() bool { return es.errMsg.Get() != "" }, func() {
				ui.Text(es.errMsg).Style(s.FontSize(12), s.LineHeight(1.45), s.TextColor(s.Palette.Text))
			})
		})
	})
}

func (a *App) exportFormatSection(d *exportDialog) {
	es := d.sig()
	ui.Text(tr("格式")).Style(s.FontSize(12), s.FontWeight(600), s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted), s.Padding(spaceHair, spaceTight, 0, spaceTight))
	primary, others := d.partitionFormats()
	otherLabels := make([]string, 0, len(others))
	for _, o := range others {
		otherLabels = append(otherLabels, o.label)
	}

	descByLabel := make(map[string]string, len(exportPrimaryFormats))
	for _, p := range exportPrimaryFormats {
		descByLabel[p.label] = p.desc
	}

	ui.Column().Style(
		s.Width(s.Fill), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Overflow(s.Clip),
	).Children(func() {
		for i, pf := range primary {
			pf := pf
			if i > 0 {
				a.settingsRowSep()
			}
			on := func() bool { return es.fmtMode.Get() == pf.label }
			ui.RadioBase(es.fmtMode, pf.label).Key("exp-fmt-"+pf.id).
				Style(
					s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spacePair),
					s.Align(s.Center), s.Cursor(s.CursorPointer),
					s.When(on, s.Background(marginStyle.Fill)),
					s.When(func() bool { return !on() }, s.Hover(s.Background(s.Palette.SurfaceHover))),
				).
				OnChange(func() {
					a.exportSelectFormat(d, pf.label)
				}).
				Children(func() {
					exportRadioDot(on)
					ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						ui.Text(pf.label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true), s.NoShrink(true))
						if desc := descByLabel[pf.label]; desc != "" {
							ui.Text(tr(desc)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
						}
					})
				})
		}

		if len(otherLabels) > 0 {
			if len(primary) > 0 {
				a.settingsRowSep()
			}
			onOther := func() bool { return es.fmtMode.Get() == "other" }
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
				s.When(onOther, s.Background(marginStyle.Fill)),
			).Children(func() {
				ui.RadioBase(es.fmtMode, "other").Key("exp-fmt-other").
					Style(s.Direction(s.Horizontal), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceGroup), s.Align(s.Center), s.Cursor(s.CursorPointer)).
					OnChange(func() {
						if d.otherChoice == "" {
							d.otherChoice = defaultOtherFormat(otherLabels)
						}
						if d.otherChoice != "" {
							a.exportSelectFormat(d, d.otherChoice)
						}
					}).
					Children(func() {
						exportRadioDot(onOther)
						ui.Text(tr("其他格式")).Style(
							s.FontSize(13), s.SingleLine(true),
							s.TextColor(func() s.Color {
								if onOther() {
									return s.Palette.Text
								}
								return s.Palette.TextMuted
							}),
						)
					})
				marginSelect(es.otherShown, otherLabels).Key("exp-fmt-other-sel").
					Style(s.MinWidth(164), s.FontSize(12.5)).Label(tr("其他格式")).
					OnChange(func() {
						chosen := es.otherShown.Peek()
						if chosen != "" {
							a.exportSelectFormat(d, chosen)
						}
					})
			})
		}
	})
}

func exportRadioDot(on func() bool) {
	ui.Box().Style(
		s.Width(16), s.Height(16), s.Radius(8), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.When(on, s.Background(s.Palette.Accent)),
		s.When(func() bool { return !on() }, s.Background(s.Palette.Background), s.BorderWidth(1.5), s.BorderColor(marginStyle.SeparatorStrong)),
	).Children(func() {
		ui.Show(on, func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.AccentText))
		})
	})
}

func (a *App) exportOptionsSection(d *exportDialog) {
	es := d.sig()
	ui.DynamicOn(es.optRev.Get, func(int) {
		f := d.format()
		ui.Text(trf("%s 选项", f.label)).Style(s.FontSize(12), s.FontWeight(600), s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted), s.Padding(spaceGroup, spaceTight, 0, spaceTight))

		names := exportOptionOrder(f)
		var boolOpts []string
		for _, name := range names {
			if name == optExportCharset || name == optIncludeAnnotations {
				continue
			}
			if _, ok := d.checks[name]; ok {
				boolOpts = append(boolOpts, name)
			}
		}
		showColls := d.colls && formatExportsCollections(f)

		a.settingsCard(func() {
			if len(boolOpts) == 0 && !showColls {
				ui.Row().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset)).Children(func() {
					ui.Text(tr("这个格式没有选项")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			wrote := false
			for _, name := range boolOpts {
				name := name
				check := d.checks[name]
				sig := ui.NewSignal(*check)
				if wrote {
					a.settingsRowSep()
				}
				wrote = true
				a.settingsSwitchRow(exportOptionLabel(name), exportOptionDesc(name, f), sig, func(on bool) {
					*check = on
				}).Key("exp-opt-" + name)
				if name == optExportFileData {
					ui.Show(sig, func() {
						a.settingsRowSep()
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair), s.Padding(spaceGroup, spaceInset, spaceGroup, spaceZone), s.MinHeight(40)).Children(func() {
							a.settingsRowText(exportOptionLabel(optIncludeAnnotations), "").
								Style(s.Cursor(s.CursorPointer)).
								OnClick(func() {
									next := !es.annot.Peek()
									d.annot = next
									es.annot.Set(next)
								})
							ui.Switch(es.annot, "").Key("exp-opt-"+optIncludeAnnotations).
								Label(exportOptionLabel(optIncludeAnnotations)).
								OnChange(func() { d.annot = es.annot.Peek() })
						})
					})
				}
			}
			if _, ok := f.options[optOmitFields]; ok {
				if wrote {
					a.settingsRowSep()
				}
				wrote = true
				fields := newBibFieldPicker(d.omit, func(omit string) { d.omit = omit })
				ui.Row().Style(settingsRowStyle).Children(func() {
					ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						ui.Text(tr("导出字段")).Style(s.FontSize(settingsRowLabel), s.LineHeight(1.23))
						ui.Show(fields.byType, func() {
							ui.Text(a.bibFieldsSummary).Style(settingsDescStyle)
						})
					})
					ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						ui.Show(fields.byType, func() { ui.Button(tr("编辑…")).Key("exp-fields-edit").OnClick(a.openBibFields) })
						fields.selectBox().Key("exp-fields").Style(s.MinWidth(140), s.FontSize(12.5))
					})
				})
				ui.Show(fields.custom, func() {
					ui.Box().Style(s.Width(s.Fill), s.Padding(spaceTight, spaceInset, spaceInset, spaceInset)).Children(fields.grid)
				})
			}
			if showColls {
				if wrote {
					a.settingsRowSep()
				}
				a.settingsSwitchRow(tr("带上所在分类"), "", es.includeColls, func(on bool) {
					d.includeColls = on
				}).Key("exp-opt-colls")
			}
		})
	})
}

func (a *App) exportMoreOptionsSection(d *exportDialog) {
	es := d.sig()
	ui.Row().Key("exp-more-toggle").
		Style(s.Width(s.Fill), s.Padding(spaceTight, spaceTight), s.Gap(spaceGroup), s.Align(s.Center), s.Cursor(s.CursorPointer)).
		OnClick(func() {
			next := !es.moreOpen.Peek()
			d.moreOpen = next
			es.moreOpen.Set(next)
		}).Children(func() {
		ui.Icon(func() *ui.SVG {
			if es.moreOpen.Get() {
				return icons.Get("chevron-down")
			}
			return icons.Get("chevron-right")
		}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(tr("更多选项")).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true))
		ui.Text("·").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		ui.Text(func() string {
			es.choice.Get()
			f := d.format()
			if _, hasCharset := f.options[optExportCharset]; hasCharset {
				return trf("字符编码 %s", exportCharsetShortLabel(exportCharsetValue(es.enc.Get())))
			}
			return trf("字符编码 %s", "UTF-8")
		}).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
	ui.Show(es.moreOpen, func() {
		ui.DynamicOn(es.optRev.Get, func(int) {
			f := d.format()
			_, hasCharset := f.options[optExportCharset]
			a.settingsCard(func() {
				if hasCharset {
					a.settingsRow(tr("字符编码"), "", func() {
						marginSelect(es.enc, exportCharsetLabels()).Key("exp-charset").
							Style(s.MinWidth(210), s.FontSize(12.5)).Label(tr("字符编码")).
							OnChange(func() { d.enc = es.enc.Peek() })
					})
				} else {
					fixed := ui.NewSignal(exportCharsetLabels()[0])
					a.settingsRow(tr("字符编码"), tr("此格式固定使用 UTF-8"), func() {
						marginSelect(fixed, []string{exportCharsetLabels()[0]}).Key("exp-charset-fixed").
							Style(s.MinWidth(210), s.FontSize(12.5)).Disabled(true).Label(tr("字符编码"))
					})
				}
			})
		})
	})
}

func (a *App) exportFooterView(d *exportDialog) {
	es := d.sig()
	ui.Row().Style(
		s.Width(s.Fill), s.NoShrink(true), s.Padding(spacePair, spaceEdge), s.Gap(spaceGroup), s.Align(s.Center),
		s.Background(s.Palette.Background),
		s.BorderWidth(s.Edges{Top: 1}), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		ui.Text(func() string {
			es.choice.Get()
			f := d.format()
			hint := d.msg
			if len(d.ids) > 0 {
				if es.errTitle.Get() != "" || es.errMsg.Get() != "" {
					fileName := d.name + "." + f.target
					if lp := es.lastPath.Get(); lp != "" {
						fileName = filepath.Base(lp)
					}
					hint = trf("文件名：%s", fileName)
				} else if d.lastLabel != "" {
					if f.label == d.lastLabel {
						hint = trf("上次用的也是 %s", d.lastLabel)
					} else {
						hint = trf("上次用的是 %s", d.lastLabel)
					}
				}
			}
			return hint
		}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
		ui.Button(tr("取消")).Key("exp-cancel").OnClick(a.closeExport)
		ui.PrimaryButton(tr("导出...")).Key("exp-confirm").
			Disabled(func() bool { return len(d.ids) == 0 || es.exporting.Get() }).
			OnClick(a.confirmExport)
	})
}

func (a *App) closeExport() {
	a.imp.exp = nil
	bumpRev(a.imp.sig(a).expRev)
	if w := a.imp.expWin; w != nil {
		a.imp.expWin = nil
		w.Close()
	}
}

func exportErrMessage(err error, path string) string {
	if err == nil {
		return ""
	}
	if os.IsPermission(err) && path != "" {
		dir := filepath.Base(filepath.Dir(path))
		if dir != "" && dir != "." {
			return trf("「%s」文件夹没有写入权限（%s）。换个文件夹再点一次导出。", dir, err.Error())
		}
	}
	return err.Error()
}

func (a *App) confirmExport() {
	d := a.imp.exp
	if d == nil || len(d.ids) == 0 || d.exporting {
		return
	}
	f := d.format()
	options := d.displayOptions(f)
	a.st.SetPref("export.translator", f.id)
	a.saveExportSettings(options)
	d.errTitle = ""
	d.errMsg = ""
	d.exporting = true
	d.syncErrAndBusy()
	ids := d.ids
	coll := d.coll
	withColls := d.colls && d.includeColls
	name := d.name
	hasWin := a.imp.expWin != nil

	a.bg(func() {
		defName := name + "." + f.target
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       tr("导出"),
			DefaultPath: defName,
			Filters:     []mygo.FileFilter{{Name: f.label, Extensions: []string{f.target}}},
		})
		if err != nil {
			a.onUI(func() {
				if cur := a.imp.exp; cur == d {
					d.exporting = false
					d.errTitle = tr("没写进去")
					d.errMsg = err.Error()
					d.syncErrAndBusy()
				}
			})
			return
		}
		if path == "" {
			a.onUI(func() {
				if cur := a.imp.exp; cur == d {
					d.exporting = false
					d.syncErrAndBusy()
				}
			})
			return
		}
		a.setStatus(tr("正在导出…"))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		var colls []translate.Collection
		if withColls && formatExportsCollections(f) {
			colls, err = a.exportCollections(coll)
			if err != nil {
				a.logf("export collections: %v", err)
				a.setStatus(tr("导出出错：") + err.Error())
				a.onUI(func() {
					if cur := a.imp.exp; cur == d {
						d.exporting = false
						d.lastPath = path
						d.errTitle = tr("没写进去")
						d.errMsg = exportErrMessage(err, path)
						d.syncErrAndBusy()
					}
				})
				return
			}
		}
		n, err := a.runExportWith(ctx, ids, colls, f, options, path)
		if err != nil {
			a.logf("export: %v", err)
			a.setStatus(tr("导出出错：") + err.Error())
			a.onUI(func() {
				if cur := a.imp.exp; cur == d {
					d.exporting = false
					d.lastPath = path
					d.errTitle = tr("没写进去")
					d.errMsg = exportErrMessage(err, path)
					d.syncErrAndBusy()
				}
			})
			return
		}
		a.setStatus(trf("已导出 %d 个条目到 %s", n, filepath.Base(path)))
		if hasWin {
			a.onUI(a.closeExport)
		} else {
			a.onUI(func() {
				if cur := a.imp.exp; cur == d {
					d.exporting = false
					d.syncErrAndBusy()
				}
			})
		}
	})
}

func boolPref(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func (a *App) runExport(ctx context.Context, ids []int64, colls []translate.Collection, f exportFormat, notes, abbrev, fileData bool, path string) (int, error) {
	opts := map[string]any{}
	for k, v := range f.options {
		opts[k] = v
	}
	if _, ok := opts[optExportNotes]; ok {
		opts[optExportNotes] = notes
	}
	if _, ok := opts["useJournalAbbreviation"]; ok {
		opts["useJournalAbbreviation"] = abbrev
	}
	if _, ok := opts[optExportFileData]; ok {
		opts[optExportFileData] = fileData
	}
	return a.runExportWith(ctx, ids, colls, f, opts, path)
}

func (a *App) itemJSON(ctx context.Context, lib int, item connector.Item) (translate.Item, error) {
	raw, err := json.Marshal(item.Data)
	if err != nil {
		return nil, err
	}
	var m translate.Item
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	m["key"] = item.Key
	m["uri"] = "http://zotero.org/users/local/gotero/items/" + item.Key
	if item.Data.ItemType == "attachment" {
		a.attachmentJSON(m, item)
	}
	return m, nil
}

func (a *App) attachmentJSON(m translate.Item, item connector.Item) {
	m["mimeType"] = item.Data.ContentType
	var path string
	switch item.Data.LinkMode {
	case "imported_file", "imported_url":
		if item.Data.Filename != "" {
			path = a.st.StoragePath(item.Key, item.Data.Filename)
		}
	case "linked_file":
		path, _ = item.Data.Extra["path"].(string)
	}
	if path != "" && filepath.IsAbs(path) {
		m["localPath"] = path
		m["path"] = path
	}
}

func (a *App) exportData(ctx context.Context, ids []int64, notes bool) ([]translate.Item, error) {
	var out []translate.Item
	for _, id := range ids {
		lib, key, err := a.st.ItemLibrary(id)
		if err != nil {
			return nil, err
		}
		item, err := a.st.Item(ctx, lib, key)
		if err != nil {
			return nil, err
		}
		if item.Data.ItemType == "note" && !notes {
			continue
		}
		m, err := a.itemJSON(ctx, lib, item)
		if err != nil {
			return nil, err
		}
		if item.Data.ItemType != "attachment" && item.Data.ItemType != "note" {
			kids, err := a.st.Children(ctx, lib, key)
			if err != nil {
				return nil, err
			}
			var atts, ns []any
			for _, k := range kids {
				switch k.Data.ItemType {
				case "attachment", "note":
					if k.Data.ItemType == "note" && !notes {
						continue
					}
					km, err := a.itemJSON(ctx, lib, k)
					if err != nil {
						return nil, err
					}
					kid, _ := a.st.ItemIDByKey(lib, k.Key)
					legacyChild(km, kid)
					if k.Data.ItemType == "note" {
						ns = append(ns, km)
					} else {
						atts = append(atts, km)
					}
				}
			}
			m["attachments"] = orEmpty(atts)
			m["notes"] = orEmpty(ns)
		}
		out = append(out, m)
	}
	return out, nil
}

func legacyChild(m translate.Item, id int64) {
	uf := map[string]any{}
	for _, f := range []string{"title", "url", "accessDate", "note"} {
		if v, ok := m[f]; ok && v != "" {
			uf[f] = v
		}
	}
	if ct, ok := m["contentType"]; ok {
		uf["mimeType"] = ct
	}
	m["uniqueFields"] = uf
	m["itemID"] = strconv.FormatInt(id, 10)
	if _, ok := m["tags"]; !ok {
		m["tags"] = []any{}
	}
	m["seeAlso"] = []any{}
	m["sourceItemKey"] = m["parentItem"]
}

func orEmpty(v []any) []any {
	if v == nil {
		return []any{}
	}
	return v
}

func (a *App) exportLibrary() {
	a.exportColl(store.CollAll, libName)
}
