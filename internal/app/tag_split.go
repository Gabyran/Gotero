//go:build mygo_v0_pending

package app

import (
	"regexp"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

type tagSplitItem struct {
	name string
	on   bool
}

func splitTagNames(tag, delim string) []tagSplitItem {
	if delim == "" {
		return []tagSplitItem{{name: strings.TrimSpace(tag), on: true}}
	}
	re := regexp.MustCompile(`\s*` + regexp.QuoteMeta(delim) + `\s*`)
	seen := map[string]bool{}
	out := make([]tagSplitItem, 0, 2)
	for _, p := range re.Split(tag, -1) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, tagSplitItem{name: p, on: true})
	}
	sort.Slice(out, func(i, j int) bool {
		x, y := store.Fold(out[i].name), store.Fold(out[j].name)
		if x != y {
			return x < y
		}
		return out[i].name < out[j].name
	})
	return out
}

func (a *App) tagselOpenSplit(name string) {
	op := &a.srch.tagOp
	op.splitName = name
	op.splitDelim = a.st.Pref("lastLongTagDelimiter", "")
	op.splitUsed = "\x00"
	op.splitItems = nil
	op.splitting = true
}

func (a *App) tagselSplitRefresh() {
	op := &a.srch.tagOp
	if op.splitUsed == op.splitDelim {
		return
	}
	op.splitUsed = op.splitDelim
	op.splitItems = splitTagNames(op.splitName, op.splitDelim)
	if op.splitDelim != "" {
		a.st.SetPref("lastLongTagDelimiter", op.splitDelim)
	}
}

func (a *App) tagselSplitDialog(c *ui.Context) {
	op := &a.srch.tagOp
	if !op.splitting {
		return
	}
	t := c.Theme()
	marginModal(c, &op.splitting, func() {
		ui.Column(c).Width(360).Gap(10).Children(func() {
			ui.Text(c, "拆分标签").Bold()
			ui.Text(c, op.splitName).TextColor(t.TextMuted).SingleLine()
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "分割在").Shrink(0)
				ui.TextInput(c, &op.splitDelim).Grow(1).AutoFocus().Label("分割在")
				unit := "字符"
				if len(op.splitDelim) > 1 {
					unit = "字符串"
				}
				ui.Text(c, unit).TextColor(t.TextMuted).Shrink(0)
			})
			a.tagselSplitRefresh()
			ui.Column(c).Gap(2).Children(func() {
				for i := range op.splitItems {
					ui.Checkbox(c, &op.splitItems[i].on, op.splitItems[i].name)
				}
			})
			ui.Row(c).Gap(6).Children(func() {
				ui.Text(c, "未勾选的标签不会被保存.").FontSize(11.5).TextColor(t.TextMuted).Grow(1).Shrink(1)
				if ui.Button(c, "取消全选").Clicked() {
					for i := range op.splitItems {
						op.splitItems[i].on = false
					}
				}
				if ui.Button(c, "全选").Clicked() {
					for i := range op.splitItems {
						op.splitItems[i].on = true
					}
				}
			})
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					op.splitting = false
				}
				ui.Spacer(c)
				if ui.PrimaryButton(c, "保存标签").Disabled(len(op.splitItems) < 2).Clicked() {
					a.tagselSplitApply()
				}
			})
		})
	})
}

func (a *App) tagselSplitApply() {
	op := &a.srch.tagOp
	op.splitting = false
	names := make([]string, 0, len(op.splitItems))
	for _, it := range op.splitItems {
		if it.on && it.name != op.splitName {
			names = append(names, it.name)
		}
	}
	if err := a.st.SplitTag(op.splitName, names); err != nil {
		a.setStatus(err.Error())
		return
	}
	if a.srch.tags[op.splitName] {
		delete(a.srch.tags, op.splitName)
		for _, n := range names {
			a.srch.tags[n] = true
		}
	}
	a.tagselAfterWrite()
}
