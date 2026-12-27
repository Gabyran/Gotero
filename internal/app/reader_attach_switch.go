package app

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo/style"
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

func (r *nativeReader) attachMenu() {
	sg := r.sig()
	ui.Show(func() bool {
		sg.rev.Get()
		_, ok := r.currentAttachment()
		return ok && len(r.attachments) >= 2 && r.opts.OnSwitchAttachment != nil
	}, func() {
		open := bind(r, &r.attachOpen)
		btn := ui.Button("").Key("reader-attach").Label("切换附件版本").Tooltip("同一本书的其它版本").
			Style(style.Padding(spaceHair, spaceGroup), style.Radius(4), readerHoverBg)
		btn.Children(func() {
			ui.Icon(icons.Get("paperclip")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
			ui.Text(func() string {
				sg.rev.Get()
				cur, _ := r.currentAttachment()
				return clipText(cur.Title, 14)
			}).Style(style.FontSize(11), style.SingleLine(true))
			ui.Icon(icons.Get("chevron-down")).Style(style.FontSize(9), style.TextColor(style.Palette.TextMuted))
		})
		btn.OnClick(r.do(func() { r.attachOpen = !r.attachOpen }))
		marginPopover(btn, open, r.attachPanel)
	})
}

var attachRowLook = style.Of(style.Padding(spaceTight, spaceGroup), style.Radius(5), readerHoverBg)

func (r *nativeReader) attachPanel() {
	sg := r.sig()
	ui.Column().Style(style.Width(320), style.Gap(spaceTight), style.Padding(spaceTight)).Children(func() {
		ui.For(func() []readerAttachItem {
			sg.rev.Get()
			return r.attachments
		}, func(it readerAttachItem) int64 { return it.ID }, func(it readerAttachItem) {
			current := it.Key == r.opts.Key
			ui.ButtonBase().Key("attach-"+it.Key).
				Style(attachRowLook, style.When(current, style.Background(style.Palette.SurfaceHover))).
				Label(readerAttachLabel(it)).
				Children(func() {
					if current {
						ui.Icon(icons.Get("check")).Style(style.FontSize(12), style.TextColor(style.Palette.Accent))
					}
					ui.Column().Style(style.Gap(0), style.Grow(1)).Children(func() {
						ui.Text(clipText(it.Title, 42)).Style(style.FontSize(12), style.SingleLine(true))
						ui.Text(readerAttachMeta(it)).Style(style.FontSize(10.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					})
				}).
				OnClick(r.do(func() {
					r.attachOpen = false
					r.switchTo = it.ID
				}))
		})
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
	if a.st == nil || tab == nil || tab.kind != tabReader || att == 0 || tab.att == att {
		return
	}
	if owner, existing := a.findAttachmentTab(att); owner != nil && existing != nil && existing != tab {
		owner.selectTab(existing)
		owner.focusMainWindow()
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
