package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

const (
	prefQuickActions  = "detail.quickActions"
	quickActionsNone  = "none"
	quickActionButton = 22
)

type quickAction struct {
	Key   string
	Label string
	Icon  string
	Tip   string
}

var quickActionDefs = []quickAction{
	{Key: "open", Label: "打开 PDF", Icon: "file-text", Tip: "打开附件"},
	{Key: "reveal", Label: "在文件夹中显示", Icon: "folder-open", Tip: "在文件夹中显示"},
	{Key: "cite", Label: "复制引用", Icon: "quote", Tip: "复制引文"},
	{Key: "tag", Label: "加标签", Icon: "tag", Tip: "添加标签"},
	{Key: "collection", Label: "添加到分类", Icon: "folder-plus", Tip: "添加到分类"},
	{Key: "graph", Label: "查看关系图谱", Icon: "map", Tip: "查看关系图谱"},
	{Key: "online", Label: "在线查找", Icon: "globe", Tip: "在线查看 DOI 页面"},
}

func quickActionKeys() []string {
	out := make([]string, 0, len(quickActionDefs))
	for _, d := range quickActionDefs {
		out = append(out, d.Key)
	}
	return out
}

func quickActionDef(key string) (quickAction, bool) {
	for _, d := range quickActionDefs {
		if d.Key == key {
			return d, true
		}
	}
	return quickAction{}, false
}

func (a *App) quickActionEnabled() []string {
	raw := strings.TrimSpace(a.st.Pref(prefQuickActions, ""))
	if raw == "" {
		return quickActionKeys()
	}
	if raw == quickActionsNone {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(quickActionDefs))
	for _, part := range strings.Split(raw, ",") {
		key := strings.TrimSpace(part)
		if _, ok := quickActionDef(key); !ok || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	if len(out) == 0 {
		return quickActionKeys()
	}
	return out
}

func (a *App) quickActionOn(key string) bool {
	raw := strings.TrimSpace(a.st.Pref(prefQuickActions, ""))
	if raw == "" {
		return true
	}
	if raw == quickActionsNone {
		return false
	}
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) == key {
			return true
		}
	}
	return false
}

func (a *App) setQuickAction(key string, on bool) {
	if _, ok := quickActionDef(key); !ok {
		return
	}
	cur := a.quickActionEnabled()
	next := make([]string, 0, len(cur)+1)
	for _, k := range cur {
		if k != key {
			next = append(next, k)
		}
	}
	if on {
		next = append(next, key)
	}
	order := map[string]int{}
	for i, k := range quickActionKeys() {
		order[k] = i
	}
	for i := 1; i < len(next); i++ {
		for j := i; j > 0 && order[next[j]] < order[next[j-1]]; j-- {
			next[j], next[j-1] = next[j-1], next[j]
		}
	}
	value := strings.Join(next, ",")
	if len(next) == 0 {
		value = quickActionsNone
	}
	if err := a.st.SetPref(prefQuickActions, value); err != nil {
		a.setStatus(err.Error())
	}
	a.prefsChanged()
}

func (a *App) quickActionRow(id int64) {
	ui.Dynamic(func() {
		a.sig().prefsRev.Get()
		a.sig().detail.Get()
		shown := a.quickActionEnabled()
		if len(shown) == 0 {
			return
		}
		on := map[string]bool{}
		for _, k := range shown {
			on[k] = true
		}
		hasFile := a.best[id] != "" || a.filePathOfID(id) != ""
		url := a.wp2bOnlineURLFor(id)
		ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center), s.Margin(spaceGroup, 0, 0, -(spaceTight+spaceHair))).Children(func() {
			for _, d := range quickActionDefs {
				d := d
				if !on[d.Key] {
					continue
				}
				switch d.Key {
				case "open":
					if !hasFile {
						continue
					}
				case "graph":
					if !a.graphOn() {
						continue
					}
				case "online":
					if url == "" {
						continue
					}
				}
				b := ui.ButtonBase().Key("qa:"+d.Key).
					Style(s.Width(28), s.Height(26), s.NoShrink(true), s.Radius(6),
						s.Justify(s.Center), s.Align(s.Center),
						s.TextColor(s.Palette.TextMuted),
						hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text))).
					Label(tr(d.Label)).Tooltip(tr(d.Tip))
				b.Children(func() {
					ui.Icon(icons.Get(d.Icon)).Style(s.FontSize(15))
				})
				if d.Key == "collection" {
					b.PopoverMenu(func(m *ui.Menu) { a.addToCollMenu(m, a.wp2bTopIDs([]int64{id})) })
					continue
				}
				b.OnClick(func() { a.runQuickAction(d.Key, id) })
			}
		})
	})
}

func (a *App) wp2bOnlineURLFor(id int64) string {
	if u := a.onlineURLFor(id); u != "" {
		return u
	}
	d := a.currentDetail(id)
	if d == nil {
		return ""
	}
	if u := wp2bOpenableFieldLink("url", fieldValue(d.Fields, "url")); u != "" {
		return u
	}
	return wp2bOpenableFieldLink("DOI", fieldValue(d.Fields, "DOI"))
}

func (a *App) filePathOfID(id int64) string {
	if _, kid := a.kid[id]; kid {
		return ""
	}
	if first, err := a.st.FirstAttachment(id); err == nil && first != 0 {
		if p, err := a.wp2bFilePathOf(first); err == nil {
			return p
		}
	}
	return ""
}

func (a *App) runQuickAction(key string, id int64) {
	switch key {
	case "open":
		a.openFile(id)
	case "reveal":
		a.revealFile(id)
	case "cite":
		a.copyCitation(false)
	case "tag":
		a.expandPaneSection(secTags, nil)
		a.beginEdit("t:+", "")
	case "graph":
		a.openGraph(id)
	case "online":
		a.openOnline(id)
		if len(sectionIcons) == 0 {
			a.openExternalURL(a.wp2bOnlineURLFor(id))
		}
	}
}
