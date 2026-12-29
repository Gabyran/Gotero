package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/icons"
)

type createBibSignals struct {
	open        *ui.Signal[bool]
	style       *ui.Signal[string]
	modeIdx     *ui.Signal[int]
	shown       *ui.Signal[string]
	loading     *ui.Signal[bool]
	previewText *ui.Signal[string]
	previewErr  *ui.Signal[string]
	rev         *ui.Signal[int]
}

type createBibState struct {
	once sync.Once
	s    *createBibSignals

	open        bool
	ids         []int64
	names       []string
	styleIDs    map[string]string
	style       string
	recent      []string
	mode        string
	method      string
	locale      string
	shown       string
	locks       map[string]string
	previewKey  string
	previewText string
	previewErr  string
	loading     bool
}

func (d *createBibState) sig() *createBibSignals {
	d.once.Do(func() {
		modeIdx := 0
		if d.mode == "bib" {
			modeIdx = 1
		}
		d.s = &createBibSignals{
			open:        ui.NewSignal(d.open),
			style:       ui.NewSignal(d.style),
			modeIdx:     ui.NewSignal(modeIdx),
			shown:       ui.NewSignal(d.shown),
			loading:     ui.NewSignal(d.loading),
			previewText: ui.NewSignal(d.previewText),
			previewErr:  ui.NewSignal(d.previewErr),
			rev:         ui.NewSignal(0),
		}
	})
	return d.s
}

func (d *createBibState) syncShown() {
	lock := d.locks[d.styleIDs[d.style]]
	if lock != "" {
		d.shown = bibLocaleLabel(lock)
	} else {
		d.shown = bibLocaleLabel(d.locale)
	}
	if d.s != nil {
		d.s.shown.Set(d.shown)
	}
}

func (d *createBibState) syncSignals() {
	bs := d.sig()
	bs.open.Set(d.open)
	bs.style.Set(d.style)
	if d.mode == "bib" {
		bs.modeIdx.Set(1)
	} else {
		bs.modeIdx.Set(0)
	}
	d.syncShown()
	bs.loading.Set(d.loading)
	bs.previewText.Set(d.previewText)
	bs.previewErr.Set(d.previewErr)
	bumpRev(bs.rev)
}

var (
	createBibCardLook = s.Of(
		s.Padding(0), s.Gap(0), s.Radius(12), s.Overflow(s.Clip),
		s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: s.RGBA(0, 0, 0, 0.28)}),
	)
	createBibSegShadow = s.LightDark(s.RGBA(17, 19, 24, 0.08), s.RGBA(0, 0, 0, 0.25))
)

const defaultBibLocale = "zh-CN"

func bibLocaleLabel(id string) string {
	for _, l := range createBibLocales {
		if l.id == id {
			return l.label
		}
	}
	return id
}

func bibLocaleID(label string) string {
	for _, l := range createBibLocales {
		if l.label == label {
			return l.id
		}
	}
	return ""
}

func (a *App) styleDefaultLocales(ctx context.Context) map[string]string {
	out := map[string]string{}
	list, err := a.st.List(ctx)
	if err != nil {
		return out
	}
	byID := make(map[string]*cite.Style, len(list))
	for _, st := range list {
		byID[st.ID] = st
	}
	for _, st := range list {
		loc := st.DefaultLocale
		if st.IsDependent() && loc == "" {
			if parent := byID[st.Parent]; parent != nil {
				loc = parent.DefaultLocale
			}
		}
		if loc != "" {
			out[st.ID] = loc
		}
	}
	return out
}

func createBibLocaleDefault(fallback string) string {
	for _, l := range createBibLocales {
		if l.id == fallback {
			return fallback
		}
	}
	return defaultBibLocale
}

func (a *App) regularIDs(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if a.isRegular(id) {
			out = append(out, id)
		}
	}
	return out
}

func mergeBibRecentStyles(prev []string, names []string, current string) []string {
	valid := make(map[string]bool, len(names))
	for _, n := range names {
		valid[n] = true
	}
	var out []string
	seen := map[string]bool{current: true}
	for _, n := range prev {
		if valid[n] && !seen[n] {
			seen[n] = true
			out = append(out, n)
			if len(out) >= 2 {
				return out
			}
		}
	}
	for _, pref := range []string{"APA", "Chicago", "GB/T 7714", "MLA"} {
		for _, n := range names {
			if !seen[n] && strings.Contains(n, pref) {
				seen[n] = true
				out = append(out, n)
				if len(out) >= 2 {
					return out
				}
				break
			}
		}
	}
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
			if len(out) >= 2 {
				return out
			}
		}
	}
	return out
}

func (a *App) openCreateBib(ids []int64) {
	ids = a.regularIDs(ids)
	if len(ids) == 0 {
		a.setStatus(tr("先选一条条目"))
		return
	}
	if err := a.seedStyles(); err != nil {
		a.logf("bib: %v", err)
	}
	list, err := a.st.List(context.Background())
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	prevRecent := append([]string(nil), a.bib.recent...)
	d := &a.bib
	d.open = false
	d.ids = ids
	d.names = nil
	d.styleIDs = map[string]string{}
	d.style = ""
	d.recent = nil
	d.mode = "cite"
	d.method = "clip"
	d.locale = ""
	d.shown = ""
	d.locks = nil
	d.previewKey = ""
	d.previewText = ""
	d.previewErr = ""
	d.loading = false

	for _, st := range list {
		if st.Hidden {
			continue
		}
		d.names = append(d.names, st.Title)
		d.styleIDs[st.Title] = st.ID
	}
	if len(d.names) == 0 {
		a.setStatus(tr("没有装样式"))
		d.open = true
		d.syncSignals()
		return
	}
	f := a.quickCopyFormat(context.Background())
	for _, name := range d.names {
		if d.styleIDs[name] == f.style {
			d.style = name
		}
	}
	if d.style == "" {
		d.style = d.names[0]
	}
	d.recent = mergeBibRecentStyles(prevRecent, d.names, d.style)
	d.locks = a.styleDefaultLocales(context.Background())
	loc := a.st.Pref(prefExportLocale, "")
	if loc == "" {
		loc = f.locale
	}
	d.locale = createBibLocaleDefault(loc)
	d.open = true
	d.syncSignals()
	a.refreshCreateBibPreview()
}

func (a *App) refreshCreateBibPreview() {
	d := &a.bib
	if len(d.names) == 0 || len(d.ids) == 0 {
		return
	}
	styleID := d.styleIDs[d.style]
	if styleID == "" {
		return
	}
	locale := d.locale
	if d.locks[styleID] != "" {
		locale = ""
	}
	citation := d.mode == "cite"
	key := styleID + "|" + d.mode + "|" + locale + "|" + itoa(len(d.ids)) + "|" + strings.Join(a.hiddenCiteFields(styleID), ",")
	if d.previewKey == key {
		return
	}
	d.previewKey = key
	d.loading = true
	d.previewErr = ""
	bs := d.sig()
	bs.loading.Set(true)
	bs.previewErr.Set("")
	ids := append([]int64(nil), d.ids...)
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		content, err := a.createBibContent(ctx, ids, styleID, locale, citation)
		a.onUI(func() {
			if a.bib.previewKey != key {
				return
			}
			a.bib.loading = false
			bs := a.bib.sig()
			bs.loading.Set(false)
			if err != nil {
				a.bib.previewErr = err.Error()
				a.bib.previewText = ""
				bs.previewErr.Set(a.bib.previewErr)
				bs.previewText.Set("")
			} else {
				a.bib.previewErr = ""
				a.bib.previewText = strings.TrimSpace(content.Text)
				bs.previewErr.Set("")
				bs.previewText.Set(a.bib.previewText)
			}
		})
	})
}

func (a *App) createBibDialog() {
	c := ui.Current()
	size := c.Size()
	d := &a.bib
	bs := d.sig()
	ui.Watch(bs.open.Get, func(on, _ bool) {
		d.open = on
	})
	marginDialog(bs.open, 0.36, func(_, panel ui.Element) {
		panel.Style(createBibCardLook, s.Dynamic(func() s.Attr {
			sz := size.Get()
			cardW := float32(500)
			if sz.Width > 0 && sz.Width-40 < cardW {
				cardW = max(320, sz.Width-40)
			}
			maxH := float32(620)
			if sz.Height > 0 && sz.Height-40 < maxH {
				maxH = max(280, sz.Height-40)
			}
			return s.Of(s.Width(cardW), s.MaxHeight(maxH))
		}))
		a.createBibContentView()
	})
}

func (a *App) createBibView() {
	a.useTheme()
	a.langScope(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.RGBA(0, 0, 0, 0.28)),
		).Children(func() {
			ui.Column().Style(s.Width(500), createBibCardLook).Children(func() {
				a.createBibContentView()
			})
		})
	})
}

func (a *App) createBibContentView() {
	d := &a.bib
	bs := d.sig()

	ui.DynamicOn(bs.rev.Get, func(int) {

		ui.Column().Style(
			s.Width(s.Fill), s.Padding(spaceInset, spaceSection, spaceInset, spaceSection), s.Gap(spaceTight),
			s.BorderWidth(s.Edges{Bottom: 1}), s.BorderColor(marginStyle.Separator),
		).Children(func() {
			ui.Text(tr("生成参考文献")).Style(s.Font(settingsTitleFont), s.FontSize(19), s.FontWeight(600), s.LineHeight(1.3), s.TextColor(s.Palette.Text))
			ui.Text(trf("用选中的 %d 个条目。", len(d.ids))).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
		})

		if len(d.names) == 0 {
			a.createBibEmptyBody()
		} else {
			a.createBibFormBody()
		}

		a.createBibFooter()
	})
}

func (a *App) createBibEmptyBody() {
	d := &a.bib
	bs := d.sig()
	ui.Column().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceSection)).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10),
			s.Padding(spaceSection, spaceSection), s.Gap(spaceGroup), s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(icons.Get("square-dashed")).Style(s.FontSize(28), s.TextColor(marginStyle.InkQuaternary))
			ui.Text(tr("还没装引用样式")).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text), s.Margin(spaceTight, 0, 0, 0))
			ui.Text(tr("到「设置 › 引用」里装一个，\n常用的 GB/T 7714、APA、Chicago 都能一键装。")).
				Style(s.FontSize(12), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
			ui.Button(tr("打开设置")).Key("bib-open-settings").Style(s.Margin(spaceTight, 0, 0, 0)).OnClick(func() {
				d.open = false
				bs.open.Set(false)
				a.set.pane = paneCite
				if a.openSettingsFn != nil {
					a.openSettingsFn()
				}
			})
		})
	})
}

func (a *App) createBibFormBody() {
	d := &a.bib
	bs := d.sig()
	const labelW float32 = 54

	localeLabels := make([]string, 0, len(createBibLocales))
	for _, l := range createBibLocales {
		localeLabels = append(localeLabels, l.label)
	}

	styleLock := func() string {
		st := bs.style.Get()
		return d.locks[d.styleIDs[st]]
	}

	ui.Column().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceSection, spaceInset, spaceSection), s.Gap(spacePair)).Children(func() {

		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
			ui.Box().Style(s.Width(labelW), s.Padding(spaceGroup, 0, 0, 0), s.NoShrink(true)).Children(func() {
				ui.Text(tr("样式")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceGroup)).Children(func() {
				marginSelect(bs.style, d.names).Key("bib-style").Style(s.Width(s.Fill)).Label(tr("参考文献样式")).OnChange(func() {
					d.style = bs.style.Peek()
					d.syncShown()
					a.refreshCreateBibPreview()
				})
				ui.DynamicOn(bs.style.Get, func(curStyle string) {
					var links []string
					for _, rname := range d.recent {
						if rname != "" && rname != curStyle && d.styleIDs[rname] != "" {
							links = append(links, rname)
						}
					}
					if len(links) == 0 {
						return
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						ui.Text(tr("最近用过：")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
						for i, rname := range links {
							rname := rname
							if i > 0 {
								ui.Text("·").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
							}
							ui.ButtonBase().Key("bib-recent-"+itoa(i)).
								Style(s.Cursor(s.CursorPointer), s.MaxWidth(155), s.Shrink(1), s.MinWidth(0)).
								OnClick(func() {
									d.style = rname
									bs.style.Set(rname)
									d.syncShown()
									a.refreshCreateBibPreview()
								}).Children(func() {
								ui.Text(rname).Style(s.FontSize(11.5), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
							})
						}
					})
				})
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(labelW), s.NoShrink(true)).Children(func() {
				ui.Text(tr("生成")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			parts := ui.SegmentedBase(bs.modeIdx)
			parts.Group.Key("bib-mode").
				Style(s.Align(s.Stretch), s.Padding(spaceHair), s.Gap(spaceTight), s.Radius(7), s.Background(marginStyle.Fill), s.NoShrink(true)).
				Label(tr("生成")).
				OnChange(func() {
					if bs.modeIdx.Peek() == 1 {
						d.mode = "bib"
					} else {
						d.mode = "cite"
					}
					a.refreshCreateBibPreview()
				}).Children(func() {
				segLabels := []string{tr("正文引注"), tr("参考文献表")}
				for i, label := range segLabels {
					i, label := i, label
					on := func() bool { return bs.modeIdx.Get() == i }
					parts.Segment().Label(label).Style(
						s.Padding(spaceTight, spacePair), s.Radius(5),
						s.Checked(
							s.Background(s.Palette.Surface),
							s.BorderWidth(0.5), s.BorderColor(marginStyle.Separator),
							s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: createBibSegShadow}),
						),
						s.When(func() bool { return !on() }, s.Hover(s.Background(marginStyle.Fill))),
					).Children(func() {
						ui.Text(label).Style(
							s.FontSize(12.5), s.SingleLine(true),
							s.When(on, s.FontWeight(500), s.TextColor(s.Palette.Text)),
							s.When(func() bool { return !on() }, s.TextColor(marginStyle.InkSecondary)),
						)
					})
				}
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(labelW), s.NoShrink(true)).Children(func() {
				ui.Text(tr("语言")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			marginSelect(bs.shown, localeLabels).Key("bib-locale").
				Style(s.MinWidth(185)).Label(tr("语言")).
				Disabled(func() bool { return styleLock() != "" }).
				OnChange(func() {
					if d.locks[d.styleIDs[d.style]] != "" {
						return
					}
					d.shown = bs.shown.Peek()
					if id := bibLocaleID(d.shown); id != "" {
						d.locale = id
						a.refreshCreateBibPreview()
					}
				})
			ui.Show(func() bool { return styleLock() != "" }, func() {
				ui.Text(func() string {
					lock := styleLock()
					if strings.HasPrefix(lock, "zh") {
						return tr("这个样式固定用中文")
					}
					return trf("这个样式固定用 %s", bibLocaleLabel(lock))
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
		})

		a.createBibFieldsRow(labelW)

		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Margin(spaceHair, 0, 0, 0)).Children(func() {
			ui.Text(tr("预览")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			ui.Column().Style(
				s.Width(s.Fill), s.Background(s.Palette.Surface),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(spacePair, spaceInset),
				s.Dynamic(func() s.Attr {
					if bs.modeIdx.Get() == 1 {
						return s.Of(s.MinHeight(110), s.MaxHeight(168))
					}
					return s.Of(s.MinHeight(46), s.MaxHeight(120))
				}),
			).Children(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
					ui.DynamicOn(func() int {
						loading := bs.loading.Get()
						text := bs.previewText.Get()
						perr := bs.previewErr.Get()
						switch {
						case loading && text == "":
							return 1
						case perr != "":
							return 2
						case text != "":
							return 3
						default:
							return 0
						}
					}, func(kind int) {
						switch kind {
						case 1:
							ui.Text(tr("正在生成预览…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
						case 2:
							ui.Text(bs.previewErr).Style(s.FontSize(12.5), s.TextColor(marginStyle.Mark))
						case 3:
							ui.Text(bs.previewText).Style(s.Font(settingsTitleFont), s.FontSize(13), s.LineHeight(1.6), s.TextColor(s.Palette.Text)).Selectable()
						default:
							ui.Text(tr("暂无预览")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
						}
					})
				})
			})
		})
	})
}

func (a *App) createBibFooter() {
	d := &a.bib
	bs := d.sig()
	ui.Row().Style(
		s.Width(s.Fill), s.Padding(spacePair, spaceSection), s.Gap(spaceGroup), s.Align(s.Center),
		s.Background(s.Palette.Background),
		s.BorderWidth(s.Edges{Top: 1}), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		ui.Text(func() string {
			if len(d.names) == 0 {
				return ""
			}
			if bs.modeIdx.Get() == 1 {
				return tr("复制后可以直接粘贴进 Word")
			}
			return tr("引注粘贴到正文，参考文献表放文末")
		}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
		ui.Button(tr("取消")).Key("bib-cancel").OnClick(func() {
			d.open = false
			bs.open.Set(false)
		})
		if len(d.names) == 0 {
			ui.PrimaryButton(tr("复制")).Key("bib-copy").Disabled(true)
			return
		}
		ui.Button(tr("存成 HTML...")).Key("bib-save-html").OnClick(func() {
			d.method = "html"
			a.confirmCreateBib()
		})
		ui.PrimaryButton(tr("复制")).Key("bib-copy").OnClick(func() {
			d.method = "clip"
			a.confirmCreateBib()
		})
	})
}

func (a *App) confirmCreateBib() {
	d := &a.bib
	if !d.open || len(d.ids) == 0 {
		return
	}
	ids := d.ids
	styleID := d.styleIDs[d.style]
	if d.style != "" {
		d.recent = mergeBibRecentStyles(append([]string{d.style}, d.recent...), d.names, "")
	}
	mode := d.mode
	locale := d.locale
	if d.locks[styleID] != "" {
		locale = ""
	}
	save := d.method == "html"
	d.open = false
	d.sig().open.Set(false)
	if styleID == "" {
		a.setStatus(tr("先选一个样式"))
		return
	}
	if err := a.st.SetPref(prefExportLocale, d.locale); err != nil {
		a.logf("bib: %v", err)
	}
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var path string
		if save {
			p, err := a.saveDialog(mygo.SaveDialogOptions{
				Title:       tr("另存为 HTML"),
				DefaultPath: createBibName(mode),
				Filters:     []mygo.FileFilter{{Name: "HTML", Extensions: []string{"html"}}},
			})
			if err != nil {
				a.setStatus(err.Error())
				return
			}
			if p == "" {
				return
			}
			path = p
		}
		a.setStatus(tr("正在生成…"))
		content, err := a.createBibContent(ctx, ids, styleID, locale, mode == "cite")
		if err != nil {
			a.logf("bib: %v", err)
			a.setStatus(tr("引文出错：") + err.Error())
			return
		}
		label := tr("参考文献表")
		if mode == "cite" {
			label = tr("引注")
		}
		if save {
			if err := os.WriteFile(path, []byte(createBibHTML(content.HTML)), 0o644); err != nil {
				a.setStatus(tr("保存出错：") + err.Error())
				return
			}
			a.setStatus(trf("已保存%s到 %s", label, filepath.Base(path)))
			return
		}
		if err := a.writeClipboard(*content); err != nil {
			a.setStatus(tr("剪贴板出错：") + err.Error())
			return
		}
		a.setStatus(trf("已复制%s：%s", label, truncate(content.Text, 80)))
	})
}

func (a *App) createBibContent(ctx context.Context, ids []int64, styleID, locale string, citation bool) (*cite.Content, error) {
	items, err := a.copyItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("没有可复制的文献")
	}
	if a.imp.bibQuote != nil {
		return a.imp.bibQuote(ctx, items, styleID, citation)
	}
	svc, err := a.citeRuntime()
	if err != nil {
		return nil, err
	}
	return a.createBibWith(ctx, svc, items, styleID, locale, citation)
}

func (a *App) createBibWith(ctx context.Context, svc *cite.Service, items []map[string]any, styleID, locale string, citation bool) (*cite.Content, error) {
	if a.styleDefaultLocales(ctx)[styleID] != "" {
		locale = ""
	}
	conv, err := cite.NewConverter(locale)
	if err != nil {
		return nil, err
	}
	qc := cite.NewQuickCopy(svc, conv)
	qc.DefaultLocale = locale
	content, err := qc.Content(ctx, "bibliography="+styleID, items, citation)
	if err != nil {
		return nil, err
	}
	if content.Text == "" && content.HTML == "" {
		return nil, errors.New("样式没有输出")
	}
	return content, nil
}

func createBibName(mode string) string {
	if mode == "cite" {
		return "引注.html"
	}
	return "参考文献表.html"
}

func createBibHTML(body string) string {
	if !strings.Contains(body, "csl-bib-body") {
		body = `<div class="csl-bib-body">` + body + `</div>`
	}
	return "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n</head>\n<body>\n" + body + "\n</body>\n</html>\n"
}
