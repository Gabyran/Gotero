//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

const (
	essTagTextKind  = "tagstext"
	essStatusKind   = "status"
	essRatingKind   = "rating"
	essRemarkKind   = "remark"
	essStatusPrefix = "/"
	essTagPrefix    = "#"
	essRatingMax    = 5
	essRatingStar   = "⭐"
	essRateKey      = "rate"
	essRemarkKey    = "remark"
	prefViewGroups  = "table.viewGroups"
)

type essState struct {
	statusOpen     bool
	statusFor      int64
	starRects      map[int64][]essStar
	cellDownID     int64
	cellDownCol    int
	cellDownX      float32
	cellDownY      float32
	cellDownClicks int
	filter         int
	remID          int64
	remDraft       string
	remSeen        bool
	skipOpen       bool
	vgs            []columnView
	vgCur          string
	vgEdit         bool
	vgName         string
	vgMode         string
	vgTarget       string
}

func essTagName(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		if s, ok := x["tag"].(string); ok {
			return s
		}
	}
	return ""
}

func essTagList(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

func essStatusLabel(tag string) string {
	return strings.TrimSpace(strings.TrimPrefix(tag, essStatusPrefix))
}

func (a *App) tagColor(name string) string {
	for _, c := range a.srch.colors {
		if c.Name == name {
			return c.Color
		}
	}
	return ""
}

func (a *App) statusOptions() []store.TagColor {
	out := make([]store.TagColor, 0, len(a.srch.colors))
	for _, c := range a.srch.colors {
		if strings.HasPrefix(c.Name, essStatusPrefix) && essStatusLabel(c.Name) != "" {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) itemTagNames(id int64) []string {
	if tags := a.columnExtra(id).Tags; len(tags) > 0 {
		return tags
	}
	list := a.srch.itemTags[id]
	out := make([]string, 0, len(list))
	for _, t := range list {
		out = append(out, t.Name)
	}
	return out
}

func (a *App) statusTagOf(id int64) string {
	if id == 0 {
		return ""
	}
	have := map[string]bool{}
	for _, name := range a.itemTagNames(id) {
		have[name] = true
	}
	for _, o := range a.statusOptions() {
		if have[o.Name] {
			return o.Name
		}
	}
	return ""
}

func (a *App) statusDerivedLabel(id int64) string {
	p := a.progressOf(id)
	switch {
	case p.Pct >= 100:
		return tr("已读")
	case p.Pct > 0:
		return tr("在读")
	}
	return ""
}

func (a *App) statusSortLabel(id int64) string {
	if tag := a.statusTagOf(id); tag != "" {
		return essStatusLabel(tag)
	}
	return a.statusDerivedLabel(id)
}

func statusTagsWith(list []any, tag string) []any {
	out := make([]any, 0, len(list)+1)
	for _, v := range list {
		name := essTagName(v)
		if strings.HasPrefix(name, essStatusPrefix) {
			continue
		}
		out = append(out, v)
	}
	if tag != "" {
		out = append(out, map[string]any{"tag": tag})
	}
	return out
}

func (a *App) setItemStatus(ids []int64, tag string) {
	ids = a.regularIDs(ids)
	if len(ids) == 0 {
		return
	}
	n := 0
	for _, id := range ids {
		id := id
		err := a.st.EditItem(id, func(d map[string]any) error {
			d["tags"] = statusTagsWith(essTagList(d["tags"]), tag)
			return nil
		})
		if err != nil {
			a.setStatus(err.Error())
			return
		}
		n++
	}
	a.essRefresh(ids)
	if tag == "" {
		a.setStatus(fmt.Sprintf("已清除 %d 个条目的状态", n))
		return
	}
	a.setStatus(fmt.Sprintf("已把 %d 个条目设为“%s”", n, essStatusLabel(tag)))
}

func (a *App) statusCreateDefaults() {
	add := []struct{ name, color string }{
		{"/unread", "#999999"},
		{"/reading", "#FF8C19"},
		{"/done", "#5FB236"},
	}
	added := 0
	for _, d := range add {
		if a.tagColor(d.name) != "" {
			continue
		}
		if err := a.st.SetTagColor(d.name, d.color, len(a.srch.colors)); err != nil {
			a.setStatus(err.Error())
			return
		}
		a.srch.colors, _ = a.st.TagColors()
		added++
	}
	if added == 0 {
		a.setStatus("常用状态标签都已经有了")
		return
	}
	a.setStatus("已建好未读、在读、已读三个状态标签，点状态格就能选")
	if a.win != nil {
		a.win.Update(func() {})
	}
}

var essDoneLabels = map[string]bool{
	"done": true, "read": true, "finished": true,
	"已读": true, "读完": true, "读完了": true, "已读完": true,
}

func (a *App) statusDoneTag() string {
	for _, o := range a.statusOptions() {
		if essDoneLabels[strings.ToLower(essStatusLabel(o.Name))] {
			return o.Name
		}
	}
	return ""
}

func (a *App) statusAutoDone(id int64) {
	if a.st == nil || id == 0 || !a.isRegular(id) {
		return
	}
	if a.progressOf(id).Pct < 100 {
		return
	}
	if a.statusTagOf(id) != "" {
		return
	}
	tag := a.statusDoneTag()
	if tag == "" {
		return
	}
	a.setItemStatus([]int64{id}, tag)
}

func parseExtraRating(extra string) int {
	v := strings.TrimSpace(extraValue(extra, essRateKey))
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > essRatingMax {
		return 0
	}
	return n
}

func legacyRatingTags(tags []string) []string {
	var out []string
	for _, name := range tags {
		rs := []rune(name)
		if len(rs) < 1 || len(rs) > essRatingMax {
			continue
		}
		ok := true
		for _, r := range rs {
			if string(r) != essRatingStar {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, name)
		}
	}
	return out
}

func (a *App) ratingOf(id int64) int {
	e := a.columnExtra(id)
	if n := parseExtraRating(e.Fields["extra"]); n > 0 {
		return n
	}
	for _, name := range legacyRatingTags(a.itemTagNames(id)) {
		if a.tagColor(name) != "" {
			continue
		}
		return len([]rune(name))
	}
	return 0
}

func ratingTagsRemoved(list []any, colored func(string) bool) []any {
	out := make([]any, 0, len(list))
	for _, v := range list {
		name := essTagName(v)
		if len(legacyRatingTags([]string{name})) > 0 && !colored(name) {
			continue
		}
		out = append(out, v)
	}
	return out
}

func (a *App) setItemRating(ids []int64, n int) {
	ids = a.regularIDs(ids)
	if len(ids) == 0 {
		return
	}
	if n < 0 {
		n = 0
	}
	if n > essRatingMax {
		n = essRatingMax
	}
	value := ""
	if n > 0 {
		value = strconv.Itoa(n)
	}
	colored := func(name string) bool { return a.tagColor(name) != "" }
	changed := 0
	for _, id := range ids {
		id := id
		err := a.st.EditItem(id, func(d map[string]any) error {
			extra, _ := d["extra"].(string)
			d["extra"] = setExtraValue(extra, essRateKey, value)
			d["tags"] = ratingTagsRemoved(essTagList(d["tags"]), colored)
			return nil
		})
		if err != nil {
			a.setStatus(err.Error())
			return
		}
		changed++
	}
	a.loadRowExtras(a.items)
	if a.sort == essRatingKind {
		keep := a.selID
		a.reload()
		if i, ok := a.index[keep]; ok {
			a.selectItem(i)
		}
	} else if a.ess.filter != 0 {
		a.runFilter()
	}
	a.invalidate()
	if n == 0 {
		a.setStatus(fmt.Sprintf("已清除 %d 个条目的评级", changed))
		return
	}
	a.setStatus(fmt.Sprintf("已把 %d 个条目评为 %d 星", changed, n))
}

func (a *App) clickRating(id int64, n int) {
	if a.ratingOf(id) == n {
		a.setItemRating([]int64{id}, 0)
		return
	}
	a.setItemRating([]int64{id}, n)
}

func (a *App) ratingMatch(id int64) bool {
	n := a.ratingOf(id)
	switch a.ess.filter {
	case 0:
		return true
	case -1:
		return n > 0
	case -2:
		return n == 0
	}
	return n == a.ess.filter
}

func (a *App) setRatingFilter(n int) {
	a.ess.filter = n
	a.loadRowExtras(a.items)
	a.runFilter()
	a.invalidate()
	a.viewMenuChanged()
}

func (a *App) ratingFilterMenu(m *ui.Menu) {
	for i := essRatingMax; i >= 1; i-- {
		n := i
		label := fmt.Sprintf("只显示 %d 星", n)
		if m.Item(label).Radio(a.ess.filter == n).Chosen() {
			a.afterBuild(func() { a.setRatingFilter(n) })
		}
	}
	m.Separator()
	if m.Item("只看已评级").Radio(a.ess.filter == -1).Chosen() {
		a.afterBuild(func() { a.setRatingFilter(-1) })
	}
	if m.Item("只看未评级").Radio(a.ess.filter == -2).Chosen() {
		a.afterBuild(func() { a.setRatingFilter(-2) })
	}
	if m.Item("不按评级筛选").Disabled(a.ess.filter == 0).Chosen() {
		a.afterBuild(func() { a.setRatingFilter(0) })
	}
}

func (a *App) remarkOf(id int64) string {
	return extraValue(a.columnExtra(id).Fields["extra"], essRemarkKey)
}

func (a *App) setRemark(id int64, text string) error {
	text = oneLine(text)
	extra := ""
	err := a.st.EditItem(id, func(d map[string]any) error {
		cur, _ := d["extra"].(string)
		extra = setExtraValue(cur, essRemarkKey, text)
		d["extra"] = extra
		return nil
	})
	if err != nil {
		return err
	}
	e := a.columnExtra(id)
	if e.Fields == nil {
		e.Fields = map[string]string{}
	}
	e.Fields["extra"] = extra
	if a.rowExtra == nil {
		a.rowExtra = map[int64]store.RowExtra{}
	}
	a.rowExtra[id] = e
	return nil
}

func (a *App) commitRemark(id int64) {
	text := a.ess.remDraft
	a.ess.remID, a.ess.remSeen = 0, false
	if err := a.setRemark(id, text); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.ess.skipOpen = true
	a.setStatus("简记已保存")
	a.invalidate()
}

func (a *App) essRefresh(ids []int64) {
	a.loadItemTags()
	a.refreshTags()
	a.loadRowExtras(a.items)
	for _, id := range ids {
		if a.detail != nil && a.detail.ID == id {
			if d, err := a.st.Detail(id); err == nil {
				a.detail = d
			}
		}
	}
	if len(a.srch.tags) > 0 {
		a.runFilter()
	}
	a.invalidate()
}

func (a *App) essMenuItems(b *itemMenuBuild, top []int64) {
	if len(top) == 0 {
		return
	}
	label := "状态"
	if len(top) > 1 {
		label = "状态（批量）"
	}
	b.Submenu(label, func(m *ui.Menu) { a.statusMenu(m, top) })
	label = "评级"
	if len(top) > 1 {
		label = "评级（批量）"
	}
	b.Submenu(label, func(m *ui.Menu) { a.ratingMenu(m, top) })
}

func (a *App) statusMenu(m *ui.Menu, ids []int64) {
	ids = a.regularIDs(ids)
	if len(ids) == 0 {
		m.Item("这些条目不能设状态").Disabled(true)
		return
	}
	opts := a.statusOptions()
	if len(opts) == 0 {
		m.Item("还没有状态标签").Disabled(true)
		if m.Item("建好常用的三个状态").Chosen() {
			a.afterBuild(func() { a.statusCreateDefaults() })
		}
		return
	}
	cur := ""
	if len(ids) == 1 {
		cur = a.statusTagOf(ids[0])
	}
	for _, o := range opts {
		tag := o.Name
		if m.Item(essStatusLabel(tag)).Radio(tag == cur).Chosen() {
			a.afterBuild(func() { a.setItemStatus(ids, tag) })
		}
	}
	m.Separator()
	if m.Item("清除状态").Chosen() {
		a.afterBuild(func() { a.setItemStatus(ids, "") })
	}
}

func (a *App) ratingMenu(m *ui.Menu, ids []int64) {
	ids = a.regularIDs(ids)
	if len(ids) == 0 {
		m.Item("这些条目不能评级").Disabled(true)
		return
	}
	cur := 0
	if len(ids) == 1 {
		cur = a.ratingOf(ids[0])
	}
	for i := essRatingMax; i >= 1; i-- {
		n := i
		if m.Item(fmt.Sprintf("%d 星", n)).Radio(cur == n).Chosen() {
			a.afterBuild(func() { a.setItemRating(ids, n) })
		}
	}
	m.Separator()
	if m.Item("清除评级").Disabled(cur == 0 && len(ids) == 1).Chosen() {
		a.afterBuild(func() { a.setItemRating(ids, 0) })
	}
}
