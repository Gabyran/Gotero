package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

type viewAttachment struct {
	id    int64
	ct    string
	title string
}

func (a *App) viewableAttachments(id int64) []viewAttachment {
	if k, ok := a.kid[id]; ok {
		if k.Note {
			return nil
		}
		return []viewAttachment{{id: id, ct: k.ContentType, title: k.Title}}
	}
	var out []viewAttachment
	for _, kid := range a.kids[id] {
		c := a.kid[kid]
		if c.Note {
			continue
		}
		out = append(out, viewAttachment{id: kid, ct: c.ContentType, title: c.Title})
	}
	if len(out) > 0 {
		return out
	}
	items := a.sig().items.Peek()
	if i, ok := a.index[id]; ok && i >= 0 && i < len(items) && items[i].Type == "attachment" {
		if _, ct, err := a.st.AttachmentPath(id); err == nil {
			return []viewAttachment{{id: id, ct: ct, title: items[i].Title}}
		}
	}
	return nil
}

func attachmentViewLabel(ct string) string {
	switch {
	case ct == "application/pdf":
		return "查看 PDF"
	case ct == "application/caj":
		return "查看 CAJ"
	case ct == "application/epub+zip":
		return "查看 EPUB"
	case strings.HasPrefix(ct, "text/html"), ct == "application/xhtml+xml":
		return "查看快照"
	case strings.HasPrefix(ct, "image/"):
		return "查看图片"
	}
	return "查看附件"
}

func (a *App) viewAttachmentMenu(b *itemMenuBuild, id int64, single bool) {
	if !single {
		ids := a.wp2bTargetIDs(id)
		var pdfs []int64
		seen := make(map[int64]bool, len(ids))
		for _, itemID := range ids {
			for _, att := range a.viewableAttachments(itemID) {
				if att.ct == "application/pdf" || att.ct == "application/caj" {
					if !seen[att.id] {
						seen[att.id] = true
						pdfs = append(pdfs, att.id)
					}
					break
				}
			}
		}
		if len(pdfs) > 0 {
			label := trf("在标签页中打开 %d 篇 PDF", len(pdfs))
			b.Item(label).OnClick(func() { a.openTabs(pdfs) })
		}
		return
	}
	atts := a.viewableAttachments(id)
	if len(atts) == 1 {
		att := atts[0]
		b.Item(attachmentViewLabel(att.ct)).OnClick(func() {
			a.wp2bOpenAttachment(att.id, att.ct)
		})
		return
	}
	if len(atts) > 1 {
		b.Submenu("查看附件", func(m *ui.Menu) {
			for _, att := range atts {
				att := att
				title := att.title
				if title == "" {
					title = attKind(att.ct)
				}
				m.Item(title).OnClick(func() {
					a.wp2bOpenAttachment(att.id, att.ct)
				})
			}
		})
	}
}

func (a *App) showInLibraryResolved(id int64) {
	if id == 0 {
		return
	}
	ctx := context.Background()
	if lib, key, err := a.st.ItemLibrary(id); err == nil {
		if item, err := a.st.Item(ctx, lib, key); err == nil && item.Data.ParentItem != "" {
			if pid, err := a.st.ItemIDByKey(lib, item.Data.ParentItem); err == nil && pid != 0 {
				id = pid
			}
		}
	}
	a.showItemInLibrary(id)
	if len(sectionIcons) == 0 {
		a.sig().nav.Set("lib")
		a.selectScope("lib", store.CollAll, tr(libName))
		a.wp2bChoose(id)
	}
}

func (a *App) inMyLibrary() bool {
	cur := a.sig().cur.Peek()
	return cur.kind == "lib" && cur.id == store.CollAll
}
