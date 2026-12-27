package app

import (
	"regexp"
	"strings"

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
	id := a.wp2bSelectedID()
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
		a.setStatus(tr("请先在设置的「高级 › 联网查询 › 图书馆定位」中填写 OpenURL 解析器网址。"))
		return
	}
	a.openExternalURL(openURLResolve(a.openURLResolver(), d))
}

var (
	locatePMIDRe        = regexp.MustCompile(`(?i)(?:^|[\s;])pmid:\s*(\d+)\b`)
	locatePMCIDPrefixRe = regexp.MustCompile(`(?i)(?:^|[\s;])pmcid:\s*(?:pmc)?(\d+)\b`)
	locatePMCIDBareRe   = regexp.MustCompile(`(?im)^\s*pmc(\d+)\b`)
)

func locatePMID(d *store.Detail) string {
	if d == nil {
		return ""
	}
	extra := fieldValue(d.Fields, "extra")
	if m := locatePMIDRe.FindStringSubmatch(extra); m != nil {
		return m[1]
	}
	if v := strings.TrimSpace(fieldValue(d.Fields, "PMID")); v != "" {
		if m := locatePMIDRe.FindStringSubmatch(v); m != nil {
			return m[1]
		}
		for _, r := range v {
			if r < '0' || r > '9' {
				return ""
			}
		}
		return v
	}
	return ""
}

func locatePMCID(d *store.Detail) string {
	if d == nil {
		return ""
	}
	extra := fieldValue(d.Fields, "extra")
	if m := locatePMCIDPrefixRe.FindStringSubmatch(extra); m != nil {
		return "PMC" + m[1]
	}
	if m := locatePMCIDBareRe.FindStringSubmatch(extra); m != nil {
		return "PMC" + m[1]
	}
	if v := strings.TrimSpace(fieldValue(d.Fields, "PMCID")); v != "" {
		if m := locatePMCIDPrefixRe.FindStringSubmatch(v); m != nil {
			return "PMC" + m[1]
		}
		if m := locatePMCIDBareRe.FindStringSubmatch(v); m != nil {
			return "PMC" + m[1]
		}
		for _, r := range v {
			if r < '0' || r > '9' {
				return ""
			}
		}
		return "PMC" + v
	}
	return ""
}

func (a *App) locateMenu(m *ui.Menu) {
	d := a.locateDetail()
	if d == nil || !a.wp2bIsRegular(d.ID) {
		m.Item(tr("未选择条目")).Disabled(true)
		return
	}
	hasTop := false
	for _, eng := range zoteroLocateEngines {
		u := locateEngineURL(eng.Template, d)
		if u == "" {
			continue
		}
		m.Item(eng.Name).OnClick(func() { a.openExternalURL(u) })
		hasTop = true
	}
	if pmid := locatePMID(d); pmid != "" {
		u := "https://pubmed.ncbi.nlm.nih.gov/" + pmid + "/"
		m.Item(tr("在 PubMed 中查看")).OnClick(func() { a.openExternalURL(u) })
		hasTop = true
	}
	if pmcid := locatePMCID(d); pmcid != "" {
		u := "https://pmc.ncbi.nlm.nih.gov/articles/" + pmcid + "/"
		m.Item(tr("在 PubMed Central 中查看")).OnClick(func() { a.openExternalURL(u) })
		hasTop = true
	}
	if hasTop {
		m.Separator()
	}
	m.Item(tr("图书馆定位")).OnClick(func() { a.locateLibraryLookup(d) })
}
