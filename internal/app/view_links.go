//go:build mygo_v0_pending

package app

import (
	neturl "net/url"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

func openableFieldLink(name, value string) string {
	v := strings.TrimSpace(value)
	switch name {
	case "url":
		lower := strings.ToLower(v)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return v
		}
	case "DOI":
		if clean := cleanDOI(v); clean != "" {
			return "https://doi.org/" + (&neturl.URL{Path: clean}).EscapedPath()
		}
	}
	return ""
}

func fieldLinkButton(c *ui.Context, t *ui.Theme, key, label, link string, open func(string)) {
	if link == "" || open == nil {
		return
	}
	b := ui.ButtonBase(c.Key(key)).Size(18, 18).Shrink(0).Radius(4).Justify(ui.Center).AlignItems(ui.Center).
		Label("在线查看 " + label).Tooltip("在线查看")
	hovered := b.Hovered()
	hoverFade(b, hovered)
	if hovered {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, icons.Get("link")).FontSize(11).TextColor(t.TextMuted)
	})
	if b.Clicked() {
		open(link)
	}
}
