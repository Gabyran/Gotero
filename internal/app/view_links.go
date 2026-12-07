package app

import (
	neturl "net/url"
	"strings"

	s "github.com/egoist/mygo/style"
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

var fieldLinkLook = s.Of(s.Width(18), s.Height(18), s.NoShrink(true), s.Radius(4), s.Justify(s.Center), s.Align(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover)))

func fieldLinkButton(_ *ui.Theme, key, label, link string, open func(string)) {
	if link == "" || open == nil {
		return
	}
	b := ui.ButtonBase().Key(key).Style(fieldLinkLook).Label("在线查看 " + label).Tooltip("在线查看")
	b.Children(func() {
		ui.Icon(icons.Get("link")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
	b.OnClick(func() {
		open(link)
	})
}
