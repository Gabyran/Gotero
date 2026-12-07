//go:build mygo_v0_pending

package app

import (
	neturl "net/url"
	"strings"

	"github.com/egoist/mygo"
)

func (a *App) onlineURLFor(id int64) string {
	d, err := a.st.Detail(id)
	if err != nil {
		return ""
	}
	if u := strings.TrimSpace(fieldValue(d.Fields, "url")); u != "" {
		return u
	}
	doi := strings.TrimSpace(fieldValue(d.Fields, "DOI"))
	if doi == "" {
		return ""
	}
	if clean := cleanDOI(doi); clean != "" {
		return "https://doi.org/" + (&neturl.URL{Path: clean}).EscapedPath()
	}
	return ""
}

func cleanDOI(doi string) string {
	d := strings.TrimSpace(doi)
	for _, prefix := range []string{"https://doi.org/", "http://doi.org/", "https://dx.doi.org/", "http://dx.doi.org/", "doi:"} {
		if len(d) >= len(prefix) && strings.EqualFold(d[:len(prefix)], prefix) {
			d = strings.TrimSpace(d[len(prefix):])
			break
		}
	}
	return d
}

func (a *App) openOnline(id int64) {
	url := a.onlineURLFor(id)
	if url == "" {
		return
	}
	open := mygo.Shell.OpenExternal
	if a.openURL != nil {
		open = a.openURL
	}
	if err := open(url); err != nil {
		a.setStatus(err.Error())
	}
}
