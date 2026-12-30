package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
)

const (
	customStyleBase     = "https://gotero.org/styles/"
	customizerCardWidth = 340
	customizerNameWidth = 260
)

var (
	authorLimitChoices = []int{1, 2, 3, 4, 5, 6, 8, 10, 15, 20, cite.NoAuthorLimit}
	styleSlugRe        = regexp.MustCompile(`[^a-z0-9]+`)
)

type styleCustomizer struct {
	styleID  string
	sourceID string
	title    string
	xml      string
	have     cite.StyleOptions
	win      *mygo.Window
	seq      int

	limit    *ui.Signal[string]
	upper    *ui.Signal[bool]
	journals *ui.Signal[bool]
	doi      *ui.Signal[bool]
	url      *ui.Signal[bool]
	name     *ui.Signal[string]
	preview  *ui.Signal[string]
	failure  *ui.Signal[string]
}

func (a *App) openStyleCustomizer(styleID string) {
	if open := a.set.customizers[styleID]; open != nil {
		a.set.customizer = open
		if open.win != nil {
			open.win.Focus()
		}
		return
	}
	d, err := a.newStyleCustomizer(styleID)
	if err != nil {
		a.setSig().styleMsg.Set(tr("无法打开样式：") + err.Error())
		return
	}
	a.set.customizer = d
	if a.set.customizers == nil {
		a.set.customizers = map[string]*styleCustomizer{}
	}
	a.set.customizers[styleID] = d
	a.refreshStylePreview(d)
	if a.settingsWin == nil && a.win == nil {
		return
	}
	d.win = mygo.NewWindow(a.styleCustomizerWindow(d))
	d.win.OnClosed(func() { a.forgetStyleCustomizer(d) })
	d.win.Show()
	d.win.Focus()
}

func (a *App) styleCustomizerWindow(d *styleCustomizer) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:     tr("自定义样式"),
		Width:     820,
		Height:    580,
		MinWidth:  760,
		MinHeight: 460,
		Content:   ui.View(func() { a.styleCustomizerView(d) }),
	}
}

func (a *App) closeStyleCustomizer(d *styleCustomizer) {
	a.forgetStyleCustomizer(d)
	if d.win != nil {
		d.win.Close()
	}
}

func (a *App) forgetStyleCustomizer(d *styleCustomizer) {
	if a.set.customizer == d {
		a.set.customizer = nil
	}
	if a.set.customizers[d.styleID] == d {
		delete(a.set.customizers, d.styleID)
	}
}

func (a *App) newStyleCustomizer(styleID string) (*styleCustomizer, error) {
	ctx := context.Background()
	style, err := a.st.Get(ctx, styleID)
	if err != nil {
		return nil, err
	}
	base := style
	if style.IsDependent() {
		if base, err = a.st.Get(ctx, style.Parent); err != nil {
			return nil, err
		}
	}
	xml, err := cite.StandaloneXML(style, base)
	if err != nil {
		return nil, err
	}
	have, err := cite.ReadStyleOptions(xml)
	if err != nil {
		return nil, err
	}
	hidden := a.hiddenCiteFields(styleID)
	return &styleCustomizer{
		styleID:  styleID,
		sourceID: base.ID,
		title:    style.Title,
		xml:      xml,
		have:     have,
		limit:    ui.NewSignal(defaultAuthorLimitLabel(have)),
		upper:    ui.NewSignal(have.UppercaseFamily),
		journals: ui.NewSignal(have.ShortJournals),
		doi:      ui.NewSignal(have.DOI && !slices.Contains(hidden, "DOI")),
		url:      ui.NewSignal(have.URL && !slices.Contains(hidden, "URL")),
		name:     ui.NewSignal(a.freshStyleTitle(style.Title)),
		preview:  ui.NewSignal(""),
		failure:  ui.NewSignal(""),
	}, nil
}

func (a *App) styleTitleTaken(title string) bool {
	list, err := a.st.List(context.Background())
	if err != nil {
		return false
	}
	return slices.ContainsFunc(list, func(style *cite.Style) bool { return strings.EqualFold(style.Title, title) })
}

func (a *App) freshStyleTitle(title string) string {
	name := trf("%s（自定义）", title)
	for n := 2; a.styleTitleTaken(name); n++ {
		name = trf("%s（自定义 %d）", title, n)
	}
	return name
}

func authorLimitLabel(limit int) string {
	if limit == cite.NoAuthorLimit {
		return tr("不限制")
	}
	return trf("%d 位", limit)
}

func defaultAuthorLimitLabel(have cite.StyleOptions) string {
	label := authorLimitLabel(have.AuthorLimit)
	if have.AuthorLimit != have.AuthorsAfter {
		label = trf("%d 位，超出时列 %d 位", have.AuthorLimit, have.AuthorsAfter)
	}
	return trf("默认：%s", label)
}

func (d *styleCustomizer) limitLabels() []string {
	labels := []string{defaultAuthorLimitLabel(d.have)}
	for _, limit := range authorLimitChoices {
		if limit != d.have.AuthorLimit || limit != d.have.AuthorsAfter {
			labels = append(labels, authorLimitLabel(limit))
		}
	}
	return labels
}

func (d *styleCustomizer) wanted() (cite.StyleOptions, []string) {
	want := d.have
	for _, limit := range authorLimitChoices {
		if d.limit.Peek() == authorLimitLabel(limit) {
			want.AuthorLimit, want.AuthorsAfter = limit, limit
		}
	}
	want.UppercaseFamily = d.upper.Peek()
	want.ShortJournals = d.journals.Peek()
	want.DOI = want.DOI || d.doi.Peek()
	want.URL = want.URL || d.url.Peek()
	var hidden []string
	if want.DOI && !d.doi.Peek() {
		hidden = append(hidden, "DOI")
	}
	if want.URL && !d.url.Peek() {
		hidden = append(hidden, "URL")
	}
	return want, hidden
}

func (a *App) refreshStylePreview(d *styleCustomizer) {
	d.seq++
	seq := d.seq
	want, hidden := d.wanted()
	a.bg(func() {
		text := ""
		xml, err := cite.CustomizeStyle(d.xml, want)
		if err == nil {
			var preview cite.PreviewResult
			if preview, err = cite.PreviewStyleWith(xml, hidden); err == nil {
				if text = preview.Bibliography; text == "" {
					text = preview.Citation
				}
			}
		}
		a.onUI(func() {
			if seq != d.seq {
				return
			}
			d.failure.Set("")
			if err != nil {
				d.failure.Set(err.Error())
				return
			}
			d.preview.Set(strings.ReplaceAll(text, "\n", "\n\n"))
		})
	})
}

func customStyleID(sourceID string) string {
	slug := sourceID[strings.LastIndex(sourceID, "/")+1:]
	slug = strings.Trim(styleSlugRe.ReplaceAllString(strings.ToLower(slug), "-"), "-")
	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	return customStyleBase + slug + "-custom-" + hex.EncodeToString(suffix[:])
}

func (a *App) saveCustomStyle(d *styleCustomizer) {
	title := strings.TrimSpace(d.name.Peek())
	if title == "" {
		return
	}
	if a.styleTitleTaken(title) {
		d.failure.Set(tr("已有同名样式，请换一个名称"))
		return
	}
	if err := a.storeCustomStyle(d, title); err != nil {
		d.failure.Set(err.Error())
		return
	}
	a.loadStyles()
	a.setSig().styleMsg.Set(trf("已保存样式“%s”", title))
	a.closeStyleCustomizer(d)
}

func (a *App) storeCustomStyle(d *styleCustomizer, title string) error {
	want, hidden := d.wanted()
	xml, err := cite.CustomizeStyle(d.xml, want)
	if err != nil {
		return err
	}
	id := customStyleID(d.sourceID)
	if xml, err = cite.RenameStyle(xml, id, title); err != nil {
		return err
	}
	style, err := cite.ParseStyle(xml)
	if err != nil {
		return err
	}
	style.FileName = strings.TrimPrefix(id, customStyleBase) + ".csl"
	for _, variable := range hidden {
		if err := a.setCiteFieldHidden(id, variable, true); err != nil {
			return err
		}
	}
	return a.st.Put(context.Background(), style)
}

func (a *App) styleCustomizerView(d *styleCustomizer) {
	a.useTheme()
	a.langScope(func() {
		ui.Shortcut(0, ui.KeyEscape, func() { a.closeStyleCustomizer(d) })
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceEdge), s.Gap(spaceTight), s.NoShrink(true),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
				ui.Text(tr("自定义样式")).Style(s.Font(settingsTitleFont), s.FontSize(17), s.FontWeight(600))
				ui.Text(d.title).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(spaceEdge), s.Gap(spaceEdge), s.Align(s.Start)).Children(func() {
				ui.Box().Style(s.Width(customizerCardWidth), s.NoShrink(true)).Children(func() { a.styleCustomizerOptions(d) })
				a.styleCustomizerPreview(d)
			})
			a.styleCustomizerFooter(d)
		})
	})
}

func (a *App) styleCustomizerOptions(d *styleCustomizer) {
	refresh := func(bool) { a.refreshStylePreview(d) }
	a.settingsCard(func() {
		a.settingsRow(tr("作者显示上限"), "", func() {
			marginSelect(d.limit, d.limitLabels()).Label(tr("作者显示上限")).OnChange(func() { a.refreshStylePreview(d) })
		})
		a.settingsRowSep()
		a.settingsSwitchRow(tr("姓氏全大写"), "", d.upper, refresh)
		a.settingsRowSep()
		a.settingsSwitchRow(tr("期刊名缩写"), tr("使用条目的「刊名简称」字段"), d.journals, refresh)
		a.settingsRowSep()
		a.settingsSwitchRow(tr("显示 DOI"), "", d.doi, refresh)
		a.settingsRowSep()
		a.settingsSwitchRow(tr("显示网址"), tr("网页类条目始终显示网址"), d.url, refresh)
	})
}

func (a *App) styleCustomizerPreview(d *styleCustomizer) {
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill), s.Background(s.Palette.Surface), s.BorderWidth(1),
		s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(spaceInset), s.Gap(spacePair)).Children(func() {
		ui.Text(tr("预览")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Text(d.preview).Selectable().Style(s.FontSize(12.5), s.LineHeight(1.6), s.Width(s.Fill))
		})
	})
}

func (a *App) styleCustomizerFooter(d *styleCustomizer) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(spacePair, spaceEdge), s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true),
		s.Background(marginStyle.Margin), s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
		ui.Text(tr("样式名称")).Style(s.FontSize(12.5), s.NoShrink(true))
		ui.TextInput(d.name).OnChange(func() { d.failure.Set("") }).
			OnSubmit(func() { a.saveCustomStyle(d) }).Label(tr("样式名称")).Style(s.Width(customizerNameWidth), s.NoShrink(true))
		ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Show(func() bool { return d.failure.Get() != "" }, func() {
				ui.Text(d.failure).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.SingleLine(true))
			}, func() {
				ui.Text(tr("原样式保持不变")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
		})
		ui.Button(tr("取消")).OnClick(func() { a.closeStyleCustomizer(d) })
		ui.PrimaryButton(tr("另存为新样式")).Disabled(func() bool { return strings.TrimSpace(d.name.Get()) == "" }).
			OnClick(func() { a.saveCustomStyle(d) })
	})
}
