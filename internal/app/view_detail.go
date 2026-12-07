//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/zschema"
	"gotero/model"
)

const (
	secInfo = iota
	secAbstract
	secAttachments
	secNotes
	secTags
	secAnnotations
	secLibColl
	secRelated
	secBacklinks
)

const maxAnnotations = 200

func (a *App) detailPane(c *ui.Context) {
	a.ed.target = nil
	t := c.Theme()
	if a.mergePane(c) {
		return
	}
	if a.libMulti(c) || a.showNote(c) {
		return
	}
	if a.detail == nil {
		ui.Column(c).Fill().Center().Background(t.Background).Children(func() {
			ui.Text(c, tr("未选择条目")).TextColor(t.TextMuted)
		})
		return
	}
	a.syncEdit()
	d := a.detail
	if d.Type != "note" && d.Type != "annotation" && a.pv.mode == 1 {
		a.previewPane(c)
		return
	}
	if d.Type == "attachment" {
		a.attachmentPane(c)
		return
	}
	m := margin(t)
	editable := a.canEdit()
	ui.Row(c).Fill().MinWidth(0).Background(t.Background).AlignItems(ui.Stretch).Children(func() {
		a.paneSectionsReset()
		var scroll ui.Element
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
			ui.Row(c).Shrink(0).Padding(12, 14, 0, 18).Gap(8).AlignItems(ui.Center).Children(func() {
				a.paneModeTabs(c)
				ui.Spacer(c)
				a.trTitleButton(c, d.ID, titleTranslation(fieldValue(d.Fields, "extra")) != "")
			})
			ui.Column(c).Shrink(0).Padding(12, 18, 12, 18).Gap(0).
				BorderWidth(0, 0, 1, 0).BorderColor(m.Separator).Children(func() {
				kindParts := []string{typeName(d.Type)}
				if y := displayDate(d.Date); len(y) >= 4 {
					kindParts = append(kindParts, y[:4])
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.ItemType(d.Type)).FontSize(12).TextColor(t.TextMuted).Shrink(0)
					ui.Text(c, strings.Join(kindParts, " · ")).FontSize(11).FontWeight(500).LineHeight(1.3).TextColor(t.TextMuted).SingleLine()
				})
				if editable {
					a.headerTitle(c, t)
				} else {
					title := d.Title
					if title == "" {
						title = tr("(无标题)")
					}
					ui.Text(c, title).Font(settingsTitleFont).FontSize(19).FontWeight(600).LineHeight(1.3).
						Margin(8, 0, 6, 0).MaxLines(3).MinWidth(0)
				}
				a.trTitleLine(c, t, d)
				a.detailByline(c, t, d)
				a.quickActionRow(c, t, d.ID)
			})
			scroll = ui.Scroll(c).TrackScroll(&a.pane.scroll).Grow(1).Padding(4, 18, 16, 18)
			scroll.Children(func() {
				if editable {
					a.section(c, secInfo, tr("信息"), 0, func() {
						a.infoEdit(c, t)
						a.pluginInfoRows(c, t)
						a.heatInfoRow(c, t, a.detail)
					})
					a.abstractSection(c, t)
				} else {
					a.section(c, secInfo, tr("信息"), 0, func() {
						infoGrid(c, t, a.detail, a.openInBrowser, func(f string) { a.journalRankRow(c, t, f, false) })
						a.citedInfoRow(c, t)
						a.pluginInfoRows(c, t)
						a.heatInfoRow(c, t, a.detail)
					})
				}
				if abs := fieldValue(d.Fields, "abstractNote"); abs != "" && !editable {
					a.section(c, secAbstract, tr("摘要"), 0, func() {
						ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
							ui.Text(c, abs).FontSize(12.5).LineHeight(1.45).Selectable().Grow(1)
							a.trAbstractButton(c, d.ID, abstractTranslation(fieldValue(d.Fields, "extra")) != "")
						})
						a.trAbstractLine(c, t, d)
					})
				}
				if editable || len(d.Attachments) > 0 {
					a.section(c, secAttachments, tr("附件"), len(d.Attachments), func() {
						a.attachmentSectionPreview(c, t)
						a.attachmentRows(c, t)
					}, a.attachmentSectionAdd)
				}
				if editable || len(d.Notes) > 0 {
					a.section(c, secNotes, tr("笔记"), len(d.Notes), func() { a.noteRows(c, t) }, a.noteSectionAdd)
				}
				a.section(c, secLibColl, tr("文库和分类"), 0, func() { a.libCollSection(c, t) }, a.libCollSectionAdd)
				a.backlinksSection(c, t)
				a.relatedSection(c, t)
				if editable {
					a.tagSection(c, t)
				} else if len(d.Tags) > 0 {
					a.section(c, secTags, tr("标签"), len(d.Tags), func() {
						a.tagChips(c, t, d.Tags)
					})
				}
				if len(d.Annotations) > 0 {
					a.section(c, secAnnotations, tr("批注"), len(d.Annotations), func() { a.annotationRows(c, t) })
				}
				a.pluginSections(c, t)
				a.paneTail(c, scroll)
			})
		})
		a.sectionNav(c, t, scroll)
	})
	a.typeDialog(c)
	a.tagClearDialog(c)
	a.relatedDialog(c)
}

func detailLabelColWidth() float32 {
	if i18n.Current() == i18n.EnUS {
		return 92
	}
	return 72
}

func (a *App) detailByline(c *ui.Context, t *ui.Theme, d *store.Detail) {
	who := a.who[d.ID]
	if who == "" {
		who = creatorSummary(d.Creators)
	}
	pub := detailVenue(d)
	if who == "" && pub == "" {
		return
	}
	var spans []ui.Span
	if who != "" {
		spans = append(spans, ui.Span{Text: who})
	}
	if who != "" && pub != "" {
		spans = append(spans, ui.Span{Text: " · "})
	}
	if pub != "" {
		spans = append(spans, ui.Span{Text: pub, Italic: true})
	}
	ui.RichText(c, spans...).FontSize(12).LineHeight(1.4).TextColor(margin(t).InkSecondary).MaxLines(2)
}

func detailVenue(d *store.Detail) string {
	if d == nil {
		return ""
	}
	for _, name := range []string{
		"publicationTitle", "bookTitle", "proceedingsTitle", "conferenceName",
		"websiteTitle", "blogTitle", "encyclopediaTitle", "dictionaryTitle",
		"forumTitle", "programTitle", "seriesTitle", "publisher",
	} {
		if v := fieldValue(d.Fields, name); v != "" {
			return v
		}
	}
	return ""
}

func (a *App) section(c *ui.Context, i int, title string, count int, body func(), add ...func(c *ui.Context, t *ui.Theme, open *bool)) {
	t := c.Theme()
	open := !a.shut[i]
	var p ui.CollapsibleParts
	head := func(grow bool) {
		tr := p.Trigger
		if grow {
			tr.Grow(1)
		}
		tr.Padding(10, 0, 6, 0).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("chevron-right")).FontSize(11).TextColor(t.TextMuted).Rotate(90 * p.Progress())
			ui.Text(c, title).FontSize(11).FontWeight(500).LineHeight(1.3).TextColor(t.TextMuted)
			if count > 0 {
				ui.Text(c, fmt.Sprint(count)).FontSize(11).LineHeight(1.3).TextColor(t.TextMuted)
			}
		})
	}
	if len(add) > 0 {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			p = ui.CollapsibleBase(c.Key("sec"+fmt.Sprint(i)), &open)
			head(true)
			if add[0] != nil {
				add[0](c, t, &open)
			}
		})
	} else {
		p = ui.CollapsibleBase(c.Key("sec"+fmt.Sprint(i)), &open)
		head(false)
	}
	p.Panel(func() {
		ui.Column(c).Gap(4).Padding(0, 0, 8, 0).Children(body)
	})
	a.paneSection(p.Trigger, sectionIcons[i], title)
	a.setPaneOpen(i, open)
	ui.Box(c).FillWidth().Height(1).Background(margin(t).Separator)
}

func infoGrid(c *ui.Context, t *ui.Theme, d *store.Detail, open func(string), after func(string)) {
	ui.Grid(c).ColumnTracks(ui.Fixed(detailLabelColWidth()), ui.Fr(1)).GapX(14).GapY(0).Children(func() {
		row := func(label, value, link string, isDOI bool) {
			lblCol := t.TextMuted
			if strings.TrimSpace(value) == "" {
				lblCol = colorMix(t.TextMuted, t.Background, 0.5)
			}
			ui.Text(c, label).FontSize(12).LineHeight(1.4).TextColor(lblCol).
				TextAlign(ui.End).JustifySelf(ui.End).Padding(5, 0).SingleLine()
			if link == "" {
				tx := ui.Text(c, value).FontSize(12).LineHeight(1.4).Selectable().Padding(5, 0).MinHeight(26)
				if isDOI {
					tx.TextColor(t.Accent).SingleLine().MinWidth(0).Shrink(1)
				}
				return
			}
			ui.Row(c).MinWidth(0).Gap(4).AlignItems(ui.Center).MinHeight(26).Children(func() {
				tx := ui.Text(c, value).FontSize(12).LineHeight(1.4).Selectable().Padding(5, 0).MinWidth(0).Shrink(1)
				if isDOI {
					tx.TextColor(t.Accent).SingleLine()
				}
				fieldLinkButton(c, t, "info:"+label, label, link, open)
			})
		}
		row(fieldName("itemType"), typeName(d.Type), "", false)
		row(fieldName("title"), d.Title, "", false)
		for _, cr := range d.Creators {
			row(roleName(cr.Role), cr.Display(), "", false)
		}
		for _, f := range d.Fields {
			if f.Value == "" || f.Name == "title" || f.Name == "abstractNote" {
				continue
			}
			v := f.Value
			if f.Name == "date" {
				v = humanDate(v)
			}
			row(fieldName(f.Name), v, openableFieldLink(f.Name, f.Value), f.Name == "DOI")
			if after != nil {
				after(f.Name)
			}
		}
	})
}

func (a *App) attachmentRows(c *ui.Context, t *ui.Theme) {
	for _, att := range a.detail.Attachments {
		name := a.attachmentDisplayName(att.Title, att.File)
		if name == "" {
			name = attKind(att.Subtype)
		}
		row := ui.ButtonBase(c.Key("att"+fmt.Sprint(att.ID))).Padding(4, 6).Radius(5).AlignItems(ui.Center).Gap(7).Label(name)
		switch {
		case att.ID == a.focusKid:
			row.Background(t.Selection)
		case row.Hovered():
			row.Background(t.SurfaceHover)
		}
		row.Children(func() {
			a.attIcon(c, t, att.Subtype, false)
			ui.Text(c, name).FontSize(12.5).Grow(1).Shrink(1).SingleLine()
			ui.Text(c, attKind(att.Subtype)).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		if row.DoubleClicked() {
			a.openAttachment(att.ID, att.Subtype)
		}
	}
}

func (a *App) noteRows(c *ui.Context, t *ui.Theme) {
	for _, n := range a.detail.Notes {
		title := n.Title
		if title == "" {
			title = tr("笔记")
		}
		row := ui.ButtonBase(c.Key("note"+fmt.Sprint(n.ID))).Padding(4, 6).Radius(5).Gap(7).AlignItems(ui.Start).Label(title)
		switch {
		case n.ID == a.focusKid:
			row.Background(t.Selection)
		case row.Hovered():
			row.Background(t.SurfaceHover)
		}
		row.Children(func() {
			ui.Icon(c, icons.Get("notebook-pen")).FontSize(13).TextColor(t.TextMuted).Margin(1, 0, 0, 0)
			ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(12.5).Bold().SingleLine()
				if body := strings.TrimSpace(strings.TrimPrefix(n.Text, n.Title)); body != "" {
					lines := 2
					if n.ID == a.focusKid {
						lines = 12
					}
					ui.Text(c, body).FontSize(12).TextColor(t.TextMuted).MaxLines(lines)
				}
			})
		})
		if row.Clicked() {
			a.openChildNote(n.ID)
		}
	}
}

func (a *App) annotationRows(c *ui.Context, t *ui.Theme) {
	anns := a.detail.Annotations
	for i, an := range anns {
		if i >= maxAnnotations {
			ui.Text(c, trf("另有 %d 条批注，请在阅读器中查看", len(anns)-maxAnnotations)).FontSize(11.5).TextColor(t.TextMuted).Padding(4, 0)
			break
		}
		ui.Row(c).Gap(8).AlignItems(ui.Stretch).Padding(3, 0).Children(func() {
			ui.Box(c).Width(3).Shrink(0).Radius(2).Background(colorOf(an.Color))
			ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
				text, comment := strings.TrimSpace(an.Text), strings.TrimSpace(an.Comment)
				if text == "" && an.Type == 2 {
					text, comment = comment, ""
				}
				if text != "" {
					ui.Text(c, text).FontSize(12.5).MaxLines(6).Selectable()
				} else {
					ui.Text(c, annPlaceholder(an.Type)).FontSize(12).Italic().TextColor(t.TextMuted)
				}
				if comment != "" {
					ui.Text(c, comment).FontSize(12).TextColor(t.TextMuted).MaxLines(4).Selectable()
				}
			})
			ui.Column(c).Shrink(0).AlignItems(ui.End).Gap(1).Children(func() {
				if an.Page != "" {
					ui.Text(c, trf("第 %s 页", an.Page)).FontSize(11).TextColor(t.TextMuted).SingleLine()
				}
				if an.Type != 1 {
					ui.Text(c, annKind(an.Type)).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				}
			})
		})
	}
}

func annKind(typ int) string {
	switch typ {
	case 1:
		return tr("高亮")
	case 2:
		return tr("笔记")
	case 3:
		return tr("图片")
	case 4:
		return tr("墨迹")
	case 5:
		return tr("下划线")
	case 6:
		return tr("文本")
	}
	return tr("批注")
}

func annPlaceholder(typ int) string {
	switch typ {
	case 3:
		return tr("[图片区域]")
	case 4:
		return tr("[墨迹]")
	case 2:
		return tr("[空笔记]")
	case 5:
		return tr("[下划线区域]")
	}
	return tr("[高亮区域]")
}

func attKind(ct string) string {
	switch {
	case ct == "application/pdf":
		return "PDF"
	case ct == "application/caj":
		return "CAJ"
	case ct == "application/epub+zip":
		return "EPUB"
	case strings.HasPrefix(ct, "text/html"):
		return tr("网页快照")
	case strings.Contains(ct, "wordprocessingml"), ct == "application/msword":
		return tr("Word 文档")
	case strings.Contains(ct, "presentation"), ct == "application/vnd.ms-powerpoint":
		return tr("演示文稿")
	case ct == "text/markdown":
		return "Markdown"
	case ct == "text/rtf":
		return "RTF"
	case strings.HasPrefix(ct, "image/"):
		return tr("图片")
	case ct == "":
		return tr("链接")
	}
	return ct
}

func fieldValue(fs []model.Field, name string) string {
	for _, f := range fs {
		if f.Name == name {
			return strings.TrimSpace(f.Value)
		}
	}
	return ""
}

func colorOf(c string) ui.Color {
	switch c {
	case "#ffd400":
		return ui.Hex("#e0b000")
	case "#5fb236", "#a28ae5":
		return ui.Hex("#4a9a2c")
	case "#ff6666", "#e56eee":
		return ui.Hex("#c0507a")
	case "#2ea8e5":
		return ui.Hex("#2a86b8")
	}
	if strings.HasPrefix(c, "#") && len(c) == 7 {
		return ui.Hex(c)
	}
	return ui.RGBA(153, 153, 153, 1)
}

type schemaLocaleData struct {
	types  map[string]string
	fields map[string]string
	roles  map[string]string
}

var (
	schemaLocaleMu    sync.RWMutex
	schemaLocaleCache = map[string]*schemaLocaleData{}
)

var fieldOverridesZhCN = map[string]string{
	"rights": "版权",
}

func schemaLocaleFor(code string) *schemaLocaleData {
	if code == "" {
		code = i18n.DefaultLocale
	}
	schemaLocaleMu.RLock()
	d, ok := schemaLocaleCache[code]
	schemaLocaleMu.RUnlock()
	if ok {
		return d
	}
	d = &schemaLocaleData{
		types:  map[string]string{},
		fields: map[string]string{},
		roles:  map[string]string{},
	}
	if sc, err := zschema.Load(); err == nil {
		loc, _ := sc.Locales[code].(map[string]any)
		if loc == nil {
			loc, _ = sc.Locales[i18n.EnUS].(map[string]any)
		}
		if loc == nil {
			loc, _ = sc.Locales[i18n.ZhCN].(map[string]any)
		}
		fill := func(dst map[string]string, key string) {
			m, _ := loc[key].(map[string]any)
			for k, v := range m {
				if s, ok := v.(string); ok {
					dst[k] = s
				}
			}
		}
		fill(d.types, "itemTypes")
		fill(d.fields, "fields")
		fill(d.roles, "creatorTypes")
		if code == i18n.ZhCN {
			for k, v := range fieldOverridesZhCN {
				d.fields[k] = v
			}
		}
	}
	schemaLocaleMu.Lock()
	schemaLocaleCache[code] = d
	schemaLocaleMu.Unlock()
	return d
}

func zhLocale() {
	schemaLocaleFor(i18n.Current())
}

func typeName(t string) string {
	d := schemaLocaleFor(i18n.Current())
	if v, ok := d.types[t]; ok {
		return v
	}
	return t
}

func fieldName(f string) string {
	d := schemaLocaleFor(i18n.Current())
	if v, ok := d.fields[f]; ok {
		return v
	}
	return f
}

func roleName(r string) string {
	d := schemaLocaleFor(i18n.Current())
	if v, ok := d.roles[r]; ok {
		return v
	}
	if r == "" {
		if v, ok := d.roles["author"]; ok {
			return v
		}
	}
	return r
}
