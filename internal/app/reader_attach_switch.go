//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type readerAttachItem struct {
	ID    int64
	Key   string
	Kind  string
	Title string
	Pages int
	Size  int64
}

func attachKindName(contentType string) string {
	switch contentType {
	case "application/epub+zip":
		return "EPUB"
	case "application/pdf":
		return "PDF"
	case "application/caj":
		return "CAJ"
	}
	return "附件"
}

func (a *App) readerAttachments(key string) []readerAttachItem {
	if a.st == nil || key == "" {
		return nil
	}
	list, err := a.st.ReaderAttachments(context.Background(), key)
	if err != nil {
		return nil
	}
	out := make([]readerAttachItem, 0, len(list))
	for _, it := range list {
		item := readerAttachItem{ID: it.ID, Key: it.Key, Kind: attachKindName(it.ContentType), Pages: it.Pages, Title: strings.TrimSpace(it.Title)}
		if item.Title == "" {
			item.Title = attachmentBaseName(it.Path)
		}
		if item.Title == "" || item.Title == "." {
			item.Title = it.Key
		}
		if p, err := a.st.AttachmentStoragePath(it.ID); err == nil {
			if fi, err := os.Stat(p); err == nil {
				item.Size = fi.Size()
			}
		}
		out = append(out, item)
	}
	return out
}

func humanSize(n int64) string {
	if n <= 0 {
		return ""
	}
	units := []string{"字节", "KB", "MB", "GB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d 字节", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func readerAttachLabel(it readerAttachItem) string {
	parts := []string{clipText(it.Title, 46), it.Kind}
	if it.Pages > 0 {
		parts = append(parts, fmt.Sprintf("%d 页", it.Pages))
	}
	if s := humanSize(it.Size); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, " · ")
}

func (r *nativeReader) currentAttachment() (readerAttachItem, bool) {
	for _, it := range r.attachments {
		if it.Key == r.opts.Key {
			return it, true
		}
	}
	return readerAttachItem{}, false
}

func (r *nativeReader) attachMenu(c *ui.Context) {
	if len(r.attachments) < 2 || r.opts.OnSwitchAttachment == nil {
		return
	}
	t := c.Theme()
	cur, ok := r.currentAttachment()
	if !ok {
		return
	}
	btn := ui.Button(c.Key("reader-attach"), "").Label("切换附件版本").Tooltip("同一本书的其它版本").Padding(2, 6).Radius(4)
	hovered := btn.Hovered()
	if hovered {
		btn.Background(t.SurfaceHover)
	}
	hoverFade(btn, hovered)
	btn.Children(func() {
		ui.Icon(c, icons.Get("paperclip")).FontSize(13).TextColor(t.TextMuted)
		ui.Text(c, clipText(cur.Title, 14)).FontSize(11).SingleLine()
		ui.Icon(c, icons.Get("chevron-down")).FontSize(9).TextColor(t.TextMuted)
	})
	if btn.Clicked() {
		r.attachOpen = !r.attachOpen
	}
	marginPopover(c, btn, &r.attachOpen, func() { r.attachPanel(c) })
}

func (r *nativeReader) attachPanel(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(320).Gap(2).Padding(4).Children(func() {
		for _, it := range r.attachments {
			row := ui.ButtonBase(c).Key("attach-"+it.Key).Padding(4, 6).Radius(5).Label(readerAttachLabel(it))
			if it.Key == r.opts.Key {
				row.Background(t.SurfaceHover)
			} else if row.Hovered() {
				row.Background(t.SurfaceHover)
			}
			row.Children(func() {
				if it.Key == r.opts.Key {
					ui.Icon(c, icons.Get("check")).FontSize(12).TextColor(t.Accent)
				}
				ui.Column(c).Gap(1).Grow(1).Children(func() {
					ui.Text(c, clipText(it.Title, 42)).FontSize(12).SingleLine()
					ui.Text(c, readerAttachMeta(it)).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				})
			})
			id := it.ID
			if row.Clicked() {
				r.attachOpen = false
				r.switchTo = id
			}
		}
	})
}

func readerAttachMeta(it readerAttachItem) string {
	parts := []string{it.Kind}
	if it.Pages > 0 {
		parts = append(parts, fmt.Sprintf("%d 页", it.Pages))
	}
	if s := humanSize(it.Size); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, " · ")
}

func (a *App) switchTabAttachment(att int64) {
	tab := a.tabs().cur
	if a.st == nil || tab == nil || att == 0 || tab.att == att {
		return
	}
	key, err := a.st.ItemKey(att)
	if err != nil {
		a.setStatus("切换附件失败：" + err.Error())
		return
	}
	tab.closeReader()
	a.pluginReaderChanged(tab.att, "close")
	tab.att, tab.key, tab.page = att, key, 0
	tab.title = a.tabTitle(att, key)
	if err := a.loadTab(tab); err != nil {
		a.setStatus("阅读器打不开：" + err.Error())
		return
	}
	if tab.r != nil {
		tab.r.focusCanvas = true
	}
	if a.win != nil {
		a.win.SetTitle(tab.title)
	}
	a.startPDFAnnotationImport(att)
	a.pluginReaderChanged(att, "open")
	a.saveTabSession()
	a.invalidate()
}
