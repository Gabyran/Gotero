package app

import (
	"fmt"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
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

var wp2bSectionIcons = map[int]string{
	secInfo:        "info",
	secAbstract:    "align-left",
	secAttachments: "paperclip",
	secNotes:       "notebook-pen",
	secLibColl:     "library-big",
	secRelated:     "link",
	secBacklinks:   "corner-down-right",
	secTags:        "tag",
	secAnnotations: "highlighter",
}

type detailModeKey struct {
	kind     string
	id       int64
	selID    int64
	itemType string
	editable bool
}

func (a *App) wp2bPaneScroll() *ui.ScrollState {
	if a.pane.scroll == nil {
		a.pane.scroll = ui.NewScrollState()
	}
	return a.pane.scroll
}

func (a *App) resetPaneNav() {
	if len(sectionIcons) > 0 {
		a.paneSectionsReset()
		return
	}
	es := a.ed.sig()
	es.navSecs = es.navSecs[:0]
}

func (a *App) recordPaneSection(el ui.Element, sec int, title string) {
	if len(sectionIcons) > 0 {
		a.paneSectionWithID(el, sec, sectionIcons[sec], title)
		return
	}
	es := a.ed.sig()
	es.navSecs = append(es.navSecs, wp2bNavSec{sec: sec, icon: wp2bSectionIcons[sec], title: title, el: el})
}

func (a *App) renderPaneTail(scroll ui.Element) {
	if len(sectionIcons) > 0 {
		a.paneTail(scroll)
		return
	}
	sz := scroll.Size()
	ui.Box().Style(s.Height(func() float32 {
		if h := sz.Get().Height; h > 0 {
			return h
		}
		return 320
	}), s.NoShrink(true))
}

func (a *App) renderSectionNav(t *ui.Theme, scroll ui.Element) {
	if len(sectionIcons) > 0 {
		a.sectionNav(t, scroll)
		return
	}
	es := a.ed.sig()
	ui.Column().Style(
		s.Width(34), s.NoShrink(true), s.Padding(spacePair, 0, spaceGroup, 0), s.Gap(spaceTight), s.Align(s.Center),
		s.Background(marginStyle.Margin), s.BorderWidth(0, 0, 0, 1), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		secs := append([]wp2bNavSec(nil), es.navSecs...)
		for i, sec := range secs {
			i, sec := i, sec
			ui.ButtonBase().Key("nav:"+sec.title).
				Style(
					s.Width(26), s.Height(26), s.NoShrink(true), s.Radius(6), s.Justify(s.Center), s.Align(s.Center),
					s.TextColor(func() s.Color {
						y := a.wp2bPaneScroll().Y()
						viewY := scroll.Bounds().Y
						active := 0
						for j, cand := range secs {
							_ = y
							if cand.el.Valid() && cand.el.Bounds().Y-viewY <= 24 {
								active = j
							}
						}
						if active == i {
							return s.Palette.Accent
						}
						return s.Palette.TextMuted
					}),
					hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
				).
				Label("跳到" + sec.title).Tooltip(sec.title).
				OnClick(func() {
					if !sec.el.Valid() {
						return
					}
					viewY := scroll.Bounds().Y
					curY := a.wp2bPaneScroll().Y()
					a.wp2bPaneScroll().ScrollTo(0, max(0, curY+sec.el.Bounds().Y-viewY))
				}).
				Children(func() {
					ui.Icon(icons.Get(sec.icon)).Style(s.FontSize(14))
				})
		}
	})
}

func (a *App) detailPane() {
	a.rememberClipContext()
	c := ui.Current()
	es := a.ed.sig()
	ps := a.pv.sig()

	modeFn := func() detailModeKey {
		d := a.sig().detail.Get()
		sel := a.sig().selID.Get()
		cur := a.sig().cur.Get()
		pvMode := ps.mode.Get()
		if d == nil {
			return detailModeKey{kind: "empty", selID: sel}
		}
		editable := a.st != nil && !d.Deleted && cur.id != store.CollTrash
		if nid := a.noteID(); nid != 0 {
			return detailModeKey{kind: "note", id: nid, selID: sel, itemType: "note", editable: editable}
		}
		if d.Type != "note" && d.Type != "annotation" && pvMode == 1 {
			return detailModeKey{kind: "preview", id: d.ID, selID: sel, itemType: d.Type}
		}
		if d.Type == "attachment" {
			return detailModeKey{kind: "att", id: d.ID, selID: sel, itemType: d.Type, editable: editable}
		}
		return detailModeKey{kind: "item", id: d.ID, selID: sel, itemType: d.Type, editable: editable}
	}

	ui.Watch(modeFn, func(mk, _ detailModeKey) {
		a.ed.target = nil
		for i := range es.paneOpen {
			es.paneOpen[i].Set(!a.shut[i])
		}
		if mk.kind == "item" || mk.kind == "att" {
			a.syncEdit()
		}
	})

	ui.DynamicOn(modeFn, func(mk detailModeKey) {
		t := themeSnap(c)
		if a.mergePane() {
			return
		}
		if a.libMulti() || a.showNote() {
			return
		}
		switch mk.kind {
		case "empty":
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(spaceTight), s.Background(s.Palette.Background)).Children(func() {
				ui.Text(tr("未选择条目")).Style(s.TextColor(s.Palette.TextMuted))
				ui.Text(tr("单击条目查看详情，双击打开阅读")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		case "preview":
			a.previewPane()
		case "att":
			a.attachmentPane()
		case "item":
			a.renderItemDetailPane(t, mk)
		}
	})

	a.typeDialog()
	a.tagClearDialog()
	a.relatedDialog()
}

func (a *App) renderItemDetailPane(t *ui.Theme, mk detailModeKey) {
	editable := mk.editable
	curD := func() *store.Detail {
		if d := a.sig().detail.Get(); d != nil && d.ID == mk.id {
			return d
		}
		return a.currentDetail(mk.id)
	}
	peekD := func() *store.Detail {
		if d := a.sig().detail.Peek(); d != nil && d.ID == mk.id {
			return d
		}
		return a.currentDetail(mk.id)
	}

	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Background(s.Palette.Background), s.Align(s.Stretch)).Children(func() {
		a.resetPaneNav()
		var scroll ui.Element
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			ui.Row().Style(s.NoShrink(true), s.Padding(spacePair, spaceInset, 0, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				a.paneModeTabs()
				ui.Spacer()
				d0 := peekD()
				if d0 != nil {
					a.trTitleButton(d0.ID, titleTranslation(fieldValue(d0.Fields, "extra")) != "")
				}
			})
			a.retractionBannerWithDismiss(curD)
			a.preprintBanner(curD)
			ui.Column().Style(
				s.NoShrink(true), s.Padding(spacePair, spaceInset, spacePair, spaceInset), s.Gap(0),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator),
			).Children(func() {
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Icon(icons.ItemType(mk.itemType)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					ui.Text(func() string {
						d := curD()
						if d == nil {
							return typeName(mk.itemType)
						}
						parts := []string{typeName(d.Type)}
						if y := wp2bDisplayDate(d.Date); len(y) >= 4 {
							parts = append(parts, y[:4])
						}
						return strings.Join(parts, " · ")
					}).Style(s.FontSize(11), s.FontWeight(500), s.LineHeight(1.3), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
				if editable {
					a.headerTitle(t)
				} else {
					ui.Text(func() string {
						d := curD()
						if d == nil || d.Title == "" {
							return tr("(无标题)")
						}
						return d.Title
					}).Style(s.Font(settingsTitleFont), s.FontSize(19), s.FontWeight(600), s.LineHeight(1.3),
						s.Margin(spaceGroup, 0, spaceTight, 0), s.MaxLines(3), s.MinWidth(0))
				}
				if d0 := peekD(); d0 != nil {
					a.trTitleLine(t, d0)
				}
				a.detailByline(curD)
				a.quickActionRow(mk.id)
			})
			scroll = ui.ScrollView().TrackScroll(a.wp2bPaneScroll()).Style(s.Grow(1), s.Padding(spaceTight, spaceInset, spaceInset, spaceInset))
			scroll.Children(func() {
				orderFn := func() []int {
					a.paneOrderSig().Get()
					return a.paneOrder()
				}
				ui.For(orderFn, func(sec int) int { return sec }, func(sec int) {
					ui.Column().Key(fmt.Sprintf("detail-sec-%d", sec)).Style(s.MinWidth(0)).Children(func() {
						a.renderDetailSection(t, mk, sec, curD, peekD)
					})
				})

				a.pluginSections(t)
				a.renderPaneTail(scroll)
			})
		})
		a.renderSectionNav(t, scroll)
	})
}

func (a *App) renderDetailSection(t *ui.Theme, mk detailModeKey, sec int, curD, peekD func() *store.Detail) {
	editable := mk.editable
	switch sec {
	case secInfo:
		if editable {
			a.section(secInfo, tr("信息"), 0, func() {
				a.infoEdit(t)
				a.pluginInfoRows(t)
				if d := peekD(); d != nil {
					a.heatInfoRow(t, d)
				}
			})
			return
		}
		a.section(secInfo, tr("信息"), 0, func() {
			ui.Dynamic(func() {
				d := curD()
				if d == nil {
					return
				}
				infoGrid(t, d, a.wp2bOpenInBrowser, func(f string) { a.journalRankRow(t, f, false) })
			})
			a.citedInfoRow(t)
			a.pluginInfoRows(t)
			if d := peekD(); d != nil {
				a.heatInfoRow(t, d)
			}
		})
	case secAbstract:
		if editable {
			a.abstractSection(t)
			return
		}
		ui.Show(func() bool {
			d := curD()
			return d != nil && fieldValue(d.Fields, "abstractNote") != ""
		}, func() {
			a.section(secAbstract, tr("摘要"), 0, func() {
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
					ui.Text(func() string {
						d := curD()
						if d == nil {
							return ""
						}
						return fieldValue(d.Fields, "abstractNote")
					}).Selectable().Style(s.FontSize(12.5), s.LineHeight(1.45), s.Grow(1))
					if d := peekD(); d != nil {
						a.trAbstractButton(d.ID, abstractTranslation(fieldValue(d.Fields, "extra")) != "")
					}
				})
				if d := peekD(); d != nil {
					a.trAbstractLine(t, d)
				}
			})
		})
	case secAttachments:
		attCountFn := func() int {
			d := curD()
			if d == nil {
				return 0
			}
			return len(d.Attachments)
		}
		if editable {
			attDrop := ui.Column().Style(s.MinWidth(0))
			a.detailAttachmentDrop(attDrop)
			attDrop.Children(func() {
				a.sectionWithCount(secAttachments, tr("附件"), attCountFn, func() {
					a.attachmentSectionPreview(t)
					a.attachmentRows(t)
					ui.Show(func() bool { return attCountFn() == 0 }, func() {
						ui.Row().Style(
							s.Padding(spacePair, spaceGroup), s.Radius(6), s.Gap(spaceGroup), s.Align(s.Center), s.Justify(s.Center),
							s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
						).Children(func() {
							ui.Icon(icons.Get("paperclip")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							ui.Text(tr("拖放文件到此处添加附件")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						})
					})
				}, a.attachmentSectionAdd)
			})
			return
		}
		ui.Show(func() bool { return attCountFn() > 0 }, func() {
			a.sectionWithCount(secAttachments, tr("附件"), attCountFn, func() {
				a.attachmentSectionPreview(t)
				a.attachmentRows(t)
			})
		})
	case secNotes:
		noteCountFn := func() int {
			d := curD()
			if d == nil {
				return 0
			}
			return len(d.Notes)
		}
		if editable {
			a.sectionWithCount(secNotes, tr("笔记"), noteCountFn, func() { a.noteRows(t) }, a.noteSectionAdd)
			return
		}
		ui.Show(func() bool { return noteCountFn() > 0 }, func() {
			a.sectionWithCount(secNotes, tr("笔记"), noteCountFn, func() { a.noteRows(t) })
		})
	case secLibColl:
		a.section(secLibColl, tr("文库和分类"), 0, func() { a.libCollSection(t) }, a.libCollSectionAdd)
	case secBacklinks:
		a.backlinksSection(t)
	case secRelated:
		a.relatedSection(t)
	case secTags:
		if editable {
			a.tagSection(t)
			return
		}
		ui.Show(func() bool {
			d := curD()
			return d != nil && len(d.Tags) > 0
		}, func() {
			a.sectionWithCount(secTags, tr("标签"), func() int {
				if d := curD(); d != nil {
					return len(d.Tags)
				}
				return 0
			}, func() {
				ui.Dynamic(func() {
					if d := curD(); d != nil {
						a.tagChips(t, d.Tags)
					}
				})
			})
		})
	case secAnnotations:
		annCountFn := func() int {
			d := curD()
			if d == nil {
				return 0
			}
			return len(d.Annotations)
		}
		ui.Show(func() bool { return annCountFn() > 0 }, func() {
			a.sectionWithCount(secAnnotations, tr("批注"), annCountFn, func() { a.annotationRows(t) })
		})
	}
}

func (a *App) wp2bOpenInBrowser(u string) {
	a.openInBrowser(u)
	if len(condDefs()) == 0 {
		a.openExternalURL(u)
	}
}

func wp2bFieldLinkButton(t *ui.Theme, key, label, link string, open func(string)) {
	if openableFieldLink("url", "https://x.io") != "" {
		fieldLinkButton(t, key, label, link, open)
		return
	}
	if link == "" || open == nil {
		return
	}
	ui.ButtonBase().Key(key).
		Style(s.Width(18), s.Height(18), s.NoShrink(true), s.Radius(4), s.Justify(s.Center), s.Align(s.Center),
			hoverFade(s.Background(s.Palette.SurfaceHover))).
		Label("在线查看 " + label).Tooltip("在线查看").
		OnClick(func() { open(link) }).
		Children(func() {
			ui.Icon(icons.Get("link")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
}

func detailLabelColWidth() float32 {
	if i18n.Current() == i18n.EnUS {
		return 92
	}
	return 72
}

func (a *App) detailByline(curD func() *store.Detail) {
	whoOf := func() string {
		d := curD()
		if d == nil {
			return ""
		}
		if w := a.who[d.ID]; w != "" {
			return w
		}
		return wp2bCreatorSummary(d.Creators)
	}
	pubOf := func() string {
		return detailVenue(curD())
	}
	ui.Show(func() bool { return whoOf() != "" || pubOf() != "" }, func() {
		ui.RichText(func() {
			ui.Show(func() bool { return whoOf() != "" }, func() {
				ui.Text(whoOf)
			})
			ui.Show(func() bool { return whoOf() != "" && pubOf() != "" }, func() {
				ui.Text(" · ")
			})
			ui.Show(func() bool { return pubOf() != "" }, func() {
				ui.Text(pubOf).Style(s.Italic(true))
			})
		}).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(marginStyle.InkSecondary), s.MaxLines(2))
	})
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

func (a *App) section(i int, title string, count int, body func(), add ...func(*ui.Theme, *bool)) {
	a.sectionWithCount(i, title, func() int { return count }, body, add...)
}

func (a *App) sectionWithCount(i int, title string, countFn func() int, body func(), add ...func(*ui.Theme, *bool)) {
	c := ui.Current()
	t := themeSnap(c)
	openSig := a.paneOpenSig(i)
	ui.Watch(openSig.Get, func(on, _ bool) {
		a.wp2bSetPaneOpen(i, on)
	})
	var p *ui.CollapsibleParts
	head := func(grow bool) {
		trEl := p.Trigger.Key("sec"+fmt.Sprint(i)).
			Style(s.Padding(spacePair, 0, spaceGroup, 0), s.Gap(spaceGroup), s.Align(s.Center))
		if grow {
			trEl.Style(s.Grow(1))
		}
		trEl.Children(func() {
			ui.Icon(icons.Get("chevron-right")).Style(
				s.FontSize(11), s.TextColor(s.Palette.TextMuted),
				s.When(openSig, s.Rotate(90)),
				ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}}),
			)
			ui.Text(title).Style(s.FontSize(11), s.FontWeight(500), s.LineHeight(1.3), s.TextColor(s.Palette.TextMuted))
			ui.Show(func() bool { return countFn() > 0 }, func() {
				ui.Text(func() string { return fmt.Sprint(countFn()) }).
					Style(s.FontSize(11), s.LineHeight(1.3), s.TextColor(s.Palette.TextMuted))
			})
		})
	}
	if len(add) > 0 {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			p = ui.CollapsibleBase(openSig)
			head(true)
			if add[0] != nil {
				openVal := openSig.Peek()
				add[0](t, &openVal)
			}
		})
	} else {
		p = ui.CollapsibleBase(openSig)
		head(false)
	}
	p.Panel(func(ui.Element) {
		ui.Column().Style(s.Gap(spaceTight), s.Padding(0, 0, spaceGroup, 0)).Children(body)
	})
	a.recordPaneSection(p.Trigger, i, title)
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(marginStyle.Separator))
}

func emptyFieldLabelColor(c *ui.Context) s.Color {
	t := c.Theme()
	return colorMix(t.Resolve(t.TextMuted), t.Resolve(t.Background), 0.5)
}

func infoGrid(t *ui.Theme, d *store.Detail, open func(string), after func(string)) {
	c := ui.Current()
	if d == nil {
		return
	}
	ui.Box().Style(s.Columns(s.Tracks(s.Fixed(detailLabelColWidth()), s.Fr(1))), s.GapX(spacePair), s.GapY(0)).Children(func() {
		row := func(label, value, link string, isDOI bool) {
			empty := strings.TrimSpace(value) == ""
			ui.Text(label).Style(
				s.FontSize(12), s.LineHeight(1.4),
				s.TextColor(func() s.Color {
					if empty {
						return emptyFieldLabelColor(c)
					}
					return s.Palette.TextMuted
				}),
				s.TextAlign(s.End), s.JustifySelf(s.End), s.Padding(spaceTight, 0), s.SingleLine(true),
			)
			if link == "" {
				tx := ui.Text(value).Selectable().Style(s.FontSize(12), s.LineHeight(1.4), s.Padding(spaceTight, 0), s.MinHeight(26))
				if isDOI {
					tx.Style(s.TextColor(s.Palette.Accent), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				}
				return
			}
			ui.Row().Style(s.MinWidth(0), s.Gap(spaceTight), s.Align(s.Center), s.MinHeight(26)).Children(func() {
				tx := ui.Text(value).Selectable().Style(s.FontSize(12), s.LineHeight(1.4), s.Padding(spaceTight, 0), s.MinWidth(0), s.Shrink(1))
				if isDOI {
					tx.Style(s.TextColor(s.Palette.Accent), s.SingleLine(true))
				}
				wp2bFieldLinkButton(t, "info:"+label, label, link, open)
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
				v = wp2bHumanDate(v)
			}
			row(fieldName(f.Name), v, wp2bOpenableFieldLink(f.Name, f.Value), f.Name == "DOI")
			if after != nil {
				after(f.Name)
			}
		}
	})
}

func (a *App) wp2bAttachmentDisplayName(title, file string) string {
	if got := a.attachmentDisplayName(title, file); got != "" {
		return got
	}
	if a.st != nil && a.st.Pref("showAttachmentFilenames", "false") == "true" {
		if name := attachmentBaseName(file); name != "" {
			return name
		}
	}
	return title
}

func (a *App) attachmentRows(t *ui.Theme) {
	attsFn := func() []store.Child {
		d := a.sig().detail.Get()
		if d == nil {
			return nil
		}
		return d.Attachments
	}
	ui.For(attsFn, func(att store.Child) int64 { return att.ID }, func(att store.Child) {
		name := a.wp2bAttachmentDisplayName(att.Title, att.File)
		if name == "" {
			name = attKind(att.Subtype)
		}
		focused := att.ID == a.focusKid
		row := ui.ButtonBase().Key("att"+fmt.Sprint(att.ID)).
			Style(
				s.Padding(spaceTight, spaceGroup), s.Radius(5), s.Align(s.Center), s.Gap(spaceGroup),
				s.When(focused, s.Background(s.Palette.Selection)),
				s.When(!focused, s.Hover(s.Background(s.Palette.SurfaceHover))),
			).
			Label(name).
			OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
					a.wp2bOpenAttachment(att.ID, att.Subtype)
				}
			})
		row.Children(func() {
			if len(sectionIcons) > 0 {
				a.attIcon(t, att.Subtype, false)
			} else {
				ui.Icon(icons.Attachment(att.Subtype)).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
			}
			ui.Text(name).Style(s.FontSize(12.5), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			ui.Text(attKind(att.Subtype)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	})
}

func (a *App) noteRows(t *ui.Theme) {
	_ = t
	notesFn := func() []store.Child {
		d := a.sig().detail.Get()
		if d == nil {
			return nil
		}
		return d.Notes
	}
	ui.For(notesFn, func(n store.Child) int64 { return n.ID }, func(n store.Child) {
		title := n.Title
		if title == "" {
			title = tr("笔记")
		}
		focused := n.ID == a.focusKid
		ui.ButtonBase().Key("note"+fmt.Sprint(n.ID)).
			Style(
				s.Padding(spaceTight, spaceGroup), s.Radius(5), s.Gap(spaceGroup), s.Align(s.Start),
				s.When(focused, s.Background(s.Palette.Selection)),
				s.When(!focused, s.Hover(s.Background(s.Palette.SurfaceHover))),
			).
			Label(title).
			OnClick(func() { a.openChildNote(n.ID) }).
			Children(func() {
				ui.Icon(icons.Get("notebook-pen")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, 0, 0))
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
					ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.SingleLine(true))
					if body := strings.TrimSpace(strings.TrimPrefix(n.Text, n.Title)); body != "" {
						lines := 2
						if focused {
							lines = 12
						}
						ui.Text(body).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(lines))
					}
				})
			})
	})
}

func (a *App) annotationRows(t *ui.Theme) {
	_ = t
	ui.Dynamic(func() {
		d := a.sig().detail.Get()
		if d == nil {
			return
		}
		anns := d.Annotations
		for i, an := range anns {
			if i >= maxAnnotations {
				ui.Text(trf("另有 %d 条批注，请在阅读器中查看", len(anns)-maxAnnotations)).
					Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(spaceTight, 0))
				break
			}
			an := an
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Stretch), s.Padding(spaceTight, 0)).Children(func() {
				ui.Box().Style(s.Width(3), s.NoShrink(true), s.Radius(2), s.Background(colorOf(an.Color)))
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
					text, comment := strings.TrimSpace(an.Text), strings.TrimSpace(an.Comment)
					if text == "" && an.Type == 2 {
						text, comment = comment, ""
					}
					if text != "" {
						ui.Text(text).Selectable().Style(s.FontSize(12.5), s.MaxLines(6))
					} else {
						ui.Text(annPlaceholder(an.Type)).Style(s.FontSize(12), s.Italic(true), s.TextColor(s.Palette.TextMuted))
					}
					if comment != "" {
						ui.Text(comment).Selectable().Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(4))
					}
				})
				ui.Column().Style(s.NoShrink(true), s.Align(s.End), s.Gap(0)).Children(func() {
					if an.Page != "" {
						ui.Text(trf("第 %s 页", an.Page)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					}
					if an.Type != 1 {
						ui.Text(annKind(an.Type)).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					}
				})
			})
		}
	})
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

func colorOf(c string) s.Color {
	switch c {
	case "#ffd400":
		return s.Hex("#e0b000")
	case "#5fb236", "#a28ae5":
		return s.Hex("#4a9a2c")
	case "#ff6666", "#e56eee":
		return s.Hex("#c0507a")
	case "#2ea8e5":
		return s.Hex("#2a86b8")
	}
	if strings.HasPrefix(c, "#") && len(c) == 7 {
		return s.Hex(c)
	}
	return s.RGBA(153, 153, 153, 1)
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
				if str, ok := v.(string); ok {
					dst[k] = str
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
