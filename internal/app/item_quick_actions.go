//go:build mygo_v0_pending

package app

import (
	"strings"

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
	{Key: "collection", Label: "加到集合", Icon: "folder-plus", Tip: "添加到分类"},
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
	a.invalidate()
}

func (a *App) quickActionRow(c *ui.Context, t *ui.Theme, id int64) {
	shown := a.quickActionEnabled()
	if len(shown) == 0 {
		return
	}
	on := map[string]bool{}
	for _, k := range shown {
		on[k] = true
	}
	m := margin(t)
	hasFile := a.best[id] != "" || a.filePathOfID(id) != ""
	url := a.onlineURLFor(id)
	ui.Row(c).Gap(2).AlignItems(ui.Center).Margin(10, 0, 0, -6).Children(func() {
		for _, d := range quickActionDefs {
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
			b := ui.ButtonBase(c.Key("qa:"+d.Key)).Size(28, 26).Shrink(0).Radius(6).
				Justify(ui.Center).AlignItems(ui.Center).Label(tr(d.Label)).Tooltip(tr(d.Tip))
			iconCol := t.TextMuted
			hovered := b.Hovered()
			if hovered {
				b.Background(m.Fill)
				iconCol = t.Text
			}
			hoverFade(b, hovered)
			b.Children(func() {
				ui.Icon(c, icons.Get(d.Icon)).FontSize(15).TextColor(iconCol)
			})
			if d.Key == "collection" {
				b.PopoverMenu(func(m *ui.Menu) { a.addToCollMenu(m, a.topIDs([]int64{id})) })
				continue
			}
			if b.Clicked() {
				key := d.Key
				a.afterBuild(func() { a.runQuickAction(key, id) })
			}
		}
	})
}

func (a *App) filePathOfID(id int64) string {
	if _, kid := a.kid[id]; kid {
		return ""
	}
	if first, err := a.st.FirstAttachment(id); err == nil && first != 0 {
		if p, err := a.filePathOf(first); err == nil {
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
		a.setPaneOpen(secTags, true)
		a.beginEdit("t:+", "")
	case "graph":
		a.openGraph(id)
	case "online":
		a.openOnline(id)
	}
	a.invalidate()
}
