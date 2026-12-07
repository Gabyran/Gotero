//go:build mygo_v0_pending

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
				title = tr("笔记")
			}
		} else if title == "" {
			title = tr("附件")
		}
		b := ui.ButtonBase(c.Key(id)).FillWidth().Padding(6, 16, 6, 40).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(settingsRuleColor(t)).Label(title)
		switch {
		case a.srch.adv.selectedID == id:
			b.Background(margin(t).FillStrong)
		case b.Hovered():
			b.Background(t.SurfaceHover)
		}
		b.Children(func() {
			ui.Icon(c, icon).FontSize(13).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, title).FontSize(12).TextColor(t.Text).SingleLine().Grow(1).Shrink(1)
		})
		if b.Clicked() {
			a.srch.adv.selectedID = id
		}
		if b.DoubleClicked() {
			a.revealItem(id)
		}
	}
}
