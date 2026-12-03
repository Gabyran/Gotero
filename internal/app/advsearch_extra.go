package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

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

func (a *App) advChildRows(c *ui.Context, t *ui.Theme, parent int64) {
	if a.srch.adv.match == nil {
		return
	}
	for _, id := range a.kids[parent] {
		if !a.srch.adv.match[id] {
			continue
		}
		k, ok := a.kid[id]
		if !ok {
			continue
		}
		icon, title := icons.Attachment(k.ContentType), k.Title
		if k.Note {
			icon = icons.Get("notebook-pen")
			if title == "" {
				title = "笔记"
			}
		} else if title == "" {
			title = "附件"
		}
		b := ui.ButtonBase(c.Key(id)).Padding(3, 10).Gap(8).AlignItems(ui.Center).Margin(0, 0, 0, 20).Label(title)
		if b.Hovered() {
			b.Background(t.SurfaceHover)
		}
		b.Children(func() {
			ui.Icon(c, icon).FontSize(13).TextColor(t.TextMuted)
			ui.Text(c, title).TextColor(t.Text).SingleLine().Grow(1).Shrink(1)
		})
		if b.Clicked() {
			a.revealItem(id)
		}
	}
}
