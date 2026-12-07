//go:build mygo_v0_pending

package app

import (
	"regexp"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

type locateEngine struct {
	Name        string
	Description string
	Template    string
}

var zoteroLocateEngines = []locateEngine{
	{
		Name:        "Google Scholar",
		Description: "Google Scholar Search",
		Template:    "https://scholar.google.com/scholar?as_q=&as_epq={z:title}&as_occt=title&as_sauthors={rft:aufirst?}+{rft:aulast?}&as_ylo={z:year?}&as_yhi={z:year?}&as_sdt=1.&as_sdtp=on&as_sdtf=&as_sdts=22&",
	},
}

var locateParamRe = regexp.MustCompile(`\{(?:([^}:]+):)?([^}:?]+)(\?)?\}`)

func locateItemField(d *store.Detail, name string) string {
	switch name {
	case "title":
		return d.Title
	}
	return fieldValue(d.Fields, name)
}

func locateParamValues(d *store.Detail, entries []openURLField, prefix, param string) []string {
	switch prefix {
	case "":
		if param == "searchTerms" && d.Title != "" {
			return []string{encodeURIComponent(d.Title)}
		}
		return nil
	case "rft":
		if param == "title" {
			if d.Title == "" {
				return nil
			}
			return []string{encodeURIComponent(d.Title)}
		}
		var out []string
		for _, e := range entries {
			if e.Tag == "rft."+param {
				out = append(out, encodeURIComponent(e.Value))
			}
		}
		return out
	case "z":
		switch param {
		case "openURL":
			co := openURLContextObject(d)
			if co == "" {
				return nil
			}
			return []string{co}
		case "year":
			for _, e := range entries {
				if e.Tag == "rft.date" || e.Tag == "rft.appldate" {
					if len(e.Value) >= 4 {
						return []string{e.Value[:4]}
					}
					return []string{e.Value}
				}
			}
			return nil
		}
		if v := locateItemField(d, param); v != "" {
			return []string{encodeURIComponent(v)}
		}
		return nil
	}
	return nil
}

func locateEngineURL(tmpl string, d *store.Detail) string {
	entries := openURLContextEntries(d)
	abort := false
	out := locateParamRe.ReplaceAllStringFunc(tmpl, func(all string) string {
		m := locateParamRe.FindStringSubmatch(all)
		vals := locateParamValues(d, entries, m[1], m[2])
		if len(vals) > 0 {
			return vals[0]
		}
		if m[3] == "" {
			abort = true
		}
		return ""
	})
	if abort {
		return ""
	}
	return out
}

func (a *App) locateDetail() *store.Detail {
	id := a.selectedID()
	if id == 0 {
		return nil
	}
	d, err := a.st.Detail(id)
	if err != nil {
		return nil
	}
	return d
}

func (a *App) locateLibraryLookup(d *store.Detail) {
	if a.openURLResolver() == "" {
		a.setStatus("请先在设置的「常规 > 图书馆定位」中填写 OpenURL 解析器网址。")
		return
	}
	a.openExternalURL(openURLResolve(a.openURLResolver(), d))
}

func (a *App) locateMenu(m *ui.Menu) {
	d := a.locateDetail()
	if d == nil || !a.isRegular(d.ID) {
		m.Item("未选择条目").Disabled(true)
		return
	}
	for _, eng := range zoteroLocateEngines {
		u := locateEngineURL(eng.Template, d)
		if u == "" {
			continue
		}
		if m.Item(eng.Name).Chosen() {
			a.afterBuild(func() { a.openExternalURL(u) })
		}
	}
	m.Separator()
	if m.Item("图书馆定位").Chosen() {
		a.afterBuild(func() { a.locateLibraryLookup(d) })
	}
}
