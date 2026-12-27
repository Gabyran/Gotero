package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

var advDateFields = []string{
	"date", "originalDate", "accessDate", "filingDate", "issueDate",
}

var advExtraFields = []string{
	"abstractNote", "publisher", "place", "language", "extra", "DOI", "ISBN", "url",
	"volume", "issue", "pages", "series", "edition", "ISSN", "shortTitle",
	"archive", "archiveLocation", "callNumber", "rights",
}

var fileTypeLabels = map[string]string{
	"webpage":      "网页",
	"image":        "图片",
	"pdf":          "PDF",
	"audio":        "音频",
	"video":        "视频",
	"document":     "文档",
	"presentation": "演示文档",
	"ebook":        "电子书",
}

func (a *App) advChildRows(parent int64) {
	ad := &a.srch.adv
	if ad.match == nil {
		return
	}
	c := ui.Current()
	as := ad.sig()
	for _, id := range a.kids[parent] {
		if !ad.match[id] {
			continue
		}
		k, ok := a.kid[id]
		if !ok {
			continue
		}
		id := id
		icon, title := icons.Attachment(k.ContentType), k.Title
		if k.Note {
			icon = icons.Get("notebook-pen")
			if title == "" {
				title = tr("笔记")
			}
		} else if title == "" {
			title = tr("附件")
		}
		selected := func() bool { return as.selectedID.Get() == id }
		ui.ButtonBase().Key(id).
			Style(
				s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(spaceGroup, spaceInset, spaceGroup, spaceInset+spaceSection), s.Gap(spaceGroup), s.Align(s.Center),
				s.BorderWidth(s.Edges{Bottom: 1}),
				s.BorderColor(func() s.Color { return settingsRuleColor(c.Theme()) }),
				s.When(selected, s.Background(marginStyle.FillStrong)),
				s.When(func() bool { return !selected() }, s.Hover(s.Background(s.Palette.SurfaceHover))),
			).
			Label(title).
			OnClick(func() {
				ad.selectedID = id
				as.selectedID.Set(id)
			}).
			OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
					a.revealItem(id)
				}
			}).
			Children(func() {
				ui.Icon(icon).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text(title).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1))
			})
	}
}
