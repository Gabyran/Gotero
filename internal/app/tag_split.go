package app

import (
	"regexp"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

type tagSplitItem struct {
	name  string
	on    bool
	onSig *ui.Signal[bool]
}

func splitTagNames(tag, delim string) []tagSplitItem {
	if delim == "" {
		name := strings.TrimSpace(tag)
		return []tagSplitItem{{name: name, on: true, onSig: ui.NewSignal(true)}}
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
		out = append(out, tagSplitItem{name: p, on: true, onSig: ui.NewSignal(true)})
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
	ops := op.sig()
	op.splitName = name
	op.splitDelim = a.st.Pref("lastLongTagDelimiter", "")
	op.splitUsed = "\x00"
	op.splitItems = nil
	ops.splitDelim.Set(op.splitDelim)
	a.tagselSplitRefresh()
	op.splitting = true
	ops.splitting.Set(true)
}

func (a *App) tagselSplitRefresh() {
	op := &a.srch.tagOp
	ops := op.sig()
	if op.splitUsed == op.splitDelim {
		return
	}
	op.splitUsed = op.splitDelim
	op.splitItems = splitTagNames(op.splitName, op.splitDelim)
	if op.splitDelim != "" && a.st != nil {
		_ = a.st.SetPref("lastLongTagDelimiter", op.splitDelim)
	}
	bumpRev(ops.rev)
}

func (a *App) tagselSplitDialog() {
	op := &a.srch.tagOp
	ops := op.sig()
	ui.Watch(ops.splitting.Get, func(on, _ bool) {
		op.splitting = on
		if on {
			a.tagselSplitRefresh()
		}
	})
	marginModal(ops.splitting, func() {
		ui.Column().Style(s.Width(360), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("拆分标签")).Style(s.FontWeight(s.Bold))
			ui.Text(func() string { ops.rev.Get(); return op.splitName }).
				Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("分割在")).Style(s.NoShrink(true))
				ui.TextInput(ops.splitDelim).
					OnChange(func() {
						op.splitDelim = ops.splitDelim.Peek()
						a.tagselSplitRefresh()
					}).
					Style(s.Grow(1)).AutoFocus().Label(tr("分割在"))
				ui.Text(func() string {
					if len(ops.splitDelim.Get()) > 1 {
						return tr("字符串")
					}
					return tr("字符")
				}).Style(s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
			ui.Column().Style(s.Gap(spaceTight)).Children(func() {
				ui.Dynamic(func() {
					ops.rev.Get()
					for i := range op.splitItems {
						idx := i
						it := &op.splitItems[idx]
						if it.onSig == nil {
							it.onSig = ui.NewSignal(it.on)
						}
						ui.Checkbox(it.onSig, it.name).OnChange(func() {
							op.splitItems[idx].on = op.splitItems[idx].onSig.Peek()
						})
					}
				})
			})
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("未勾选的标签不会被保存.")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1))
				ui.Button(tr("取消全选")).OnClick(func() {
					for i := range op.splitItems {
						op.splitItems[i].on = false
						if op.splitItems[i].onSig != nil {
							op.splitItems[i].onSig.Set(false)
						}
					}
				})
				ui.Button(tr("全选")).OnClick(func() {
					for i := range op.splitItems {
						op.splitItems[i].on = true
						if op.splitItems[i].onSig != nil {
							op.splitItems[i].onSig.Set(true)
						}
					}
				})
			})
			ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
				ui.Button(tr("取消")).OnClick(func() {
					op.splitting = false
					ops.splitting.Set(false)
				})
				ui.Spacer()
				ui.PrimaryButton(tr("保存标签")).
					Disabled(func() bool {
						ops.rev.Get()
						return len(op.splitItems) < 2
					}).
					OnClick(a.tagselSplitApply)
			})
		})
	})
}

func (a *App) tagselSplitApply() {
	op := &a.srch.tagOp
	ops := op.sig()
	op.splitting = false
	ops.splitting.Set(false)
	names := make([]string, 0, len(op.splitItems))
	for _, it := range op.splitItems {
		on := it.on
		if it.onSig != nil {
			on = it.onSig.Peek()
		}
		if on && it.name != op.splitName {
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
