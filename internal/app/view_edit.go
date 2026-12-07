//go:build mygo_v0_pending

package app

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/unicode/norm"
	"gotero/internal/icons"
	"gotero/internal/zschema"
)

type valueOpts struct {
	label       string
	placeholder string
	size        float32
	bold        bool
	weight      int
	font        string
	lineHeight  float32
	color       ui.Color
	hasColor    bool
	singleLine  bool
	minH        float32
	area        bool
	newline     bool
	suggest     []string
	src         suggFunc
	pick        func(suggItem)
	shiftAdd    func()
	fit         bool
	max         float32
}

var noColor = ui.RGBA(0, 0, 0, 0)

var (
	creatorHoverMu  sync.Mutex
	creatorHoverRow = map[*App]int{}
)

func getHoverCreator(a *App) int {
	creatorHoverMu.Lock()
	defer creatorHoverMu.Unlock()
	if idx, ok := creatorHoverRow[a]; ok {
		return idx
	}
	return -1
}

func setHoverCreator(a *App, idx int) bool {
	creatorHoverMu.Lock()
	defer creatorHoverMu.Unlock()
	prev, ok := creatorHoverRow[a]
	if !ok {
		prev = -1
	}
	if prev == idx {
		return false
	}
	if idx < 0 {
		delete(creatorHoverRow, a)
	} else {
		creatorHoverRow[a] = idx
	}
	return true
}

func (a *App) editableValue(c *ui.Context, t *ui.Theme, key, value string, o valueOpts) ui.Element {
	if o.size == 0 {
		o.size = 12
	}
	if o.lineHeight == 0 {
		o.lineHeight = 1.4
	}
	if o.minH == 0 {
		o.minH = max(25, o.size*o.lineHeight+6)
	}
	fit := o.fit && a.ed.key != key
	box := ui.Row(c).MinWidth(0).AlignItems(ui.Center)
	if !fit {
		box.Grow(1)
	}
	padY := float32(3)
	inPadY := float32(2)
	if o.size > 15 {
		padY = 2
		inPadY = 1
	}
	applyTextStyle := func(tx ui.Element) {
		if o.font != "" {
			tx.Font(o.font)
		}
		if o.weight > 0 {
			tx.FontWeight(o.weight)
		} else if o.bold {
			tx.Bold()
		}
		if o.lineHeight > 0 {
			tx.LineHeight(o.lineHeight)
		}
	}
	return box.Children(func() {
		if !a.canEditTarget() {
			tx := ui.Text(c, value).FontSize(o.size).Selectable().Grow(1).Shrink(1).Padding(padY, 5)
			applyTextStyle(tx)
			if o.hasColor {
				tx.TextColor(o.color)
			}
			if o.singleLine {
				tx.SingleLine().MinWidth(0)
			}
			return
		}
		if a.ed.key != key {
			b := ui.ButtonBase(c.Key("v:"+key)).MinWidth(0).MinHeight(o.minH).
				Padding(padY, 5).Radius(4).Border(1, noColor).AlignItems(ui.Center).Label("编辑" + o.label)
			if !fit {
				b.Grow(1)
			}
			hovered := b.Hovered()
			hoverFade(b, hovered)
			if hovered {
				b.Background(t.SurfaceHover)
			}
			b.Children(func() {
				txt, col := value, t.Text
				if o.hasColor && txt != "" {
					col = o.color
				}
				if txt == "" {
					txt, col = o.placeholder, t.TextMuted
				}
				tx := ui.Text(c, txt).FontSize(o.size).TextColor(col).Shrink(1)
				if !fit {
					tx.Grow(1)
				}
				if o.fit || o.singleLine {
					tx.SingleLine().MinWidth(0)
				}
				if o.max > 12 {
					tx.MaxWidth(o.max - 12)
				}
				applyTextStyle(tx)
			})
			if b.Clicked() {
				a.beginEdit(key, value)
			}
			return
		}
		if o.suggest != nil || o.src != nil {
			a.editableSuggest(c, t, key, o, box)
			return
		}
		var in ui.Element
		switch {
		case o.area:
			in = ui.TextAreaBase(c.Key("e:"+key), &a.ed.draft).Lines(1, 14)
		default:
			in = ui.TextInputBase(c.Key("e:"+key), &a.ed.draft)
		}
		in.Grow(1).Shrink(1).MinWidth(0).Padding(inPadY, 5).Radius(4).Background(t.Background).Border(1, t.Accent).
			FontSize(o.size).Label(o.label).Placeholder(o.placeholder).AutoFocus()
		applyTextStyle(in)
		a.selectDraft(in)
		area := o.area
		newline := o.newline
		in.OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Key == ui.KeyEscape:
				a.ed.pending = editCancel
				return true
			case k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 && o.shiftAdd != nil:
				a.ed.draft = k.Text()
				o.shiftAdd()
				return true
			case k.Key == ui.KeyEnter && area && (k.Mods&ui.Shift == 0 || !newline):
				a.ed.draft = k.Text()
				a.ed.pending = editCommit
				return true
			}
			return false
		})
		if in.Submitted() {
			a.commitEdit(true)
			return
		}
		if in.Focused() {
			a.ed.focused = true
		} else if a.ed.focused {
			a.commitEdit(false)
		}
	})
}

func (a *App) selectDraft(in ui.Element) {
	if !a.ed.fresh {
		return
	}
	a.ed.fresh = false
	in.SetTextSelection(0, utf8.RuneCountInString(a.ed.draft))
}

func (a *App) editableSuggest(c *ui.Context, t *ui.Theme, key string, o valueOpts, box ui.Element) {
	q := strings.TrimSpace(a.ed.draft)
	if q != a.ed.suggQ {
		a.ed.suggQ, a.ed.suggIdx, a.ed.suggClosed = q, -1, false
	}
	matches := a.suggItems(key, o, q)
	open := len(matches) > 0 && !a.ed.suggClosed
	if a.ed.suggIdx >= len(matches) {
		a.ed.suggIdx = len(matches) - 1
	}
	in := ui.TextInputBase(c.Key("e:"+key), &a.ed.draft).Grow(1).Shrink(1).MinWidth(0).
		Padding(2, 5).Radius(4).Background(t.Background).Border(1, t.Accent).
		FontSize(o.size).Label(o.label).Placeholder(o.placeholder).AutoFocus()
	a.selectDraft(in)
	if o.bold {
		in.Bold()
	}
	composing := in.Composing()
	in.OnTextKey(func(k ui.TextKey) bool {
		if composing {
			switch k.Key {
			case ui.KeyEnter, ui.KeyUp, ui.KeyDown, ui.KeyEscape:
				return true
			}
			return false
		}
		switch {
		case k.Key == ui.KeyEscape:
			if open {
				a.ed.suggClosed, a.ed.suggIdx = true, -1
				return true
			}
			a.ed.pending = editCancel
			return true
		case k.Key == ui.KeyDown && open:
			a.ed.suggIdx = min(a.ed.suggIdx+1, len(matches)-1)
			return true
		case k.Key == ui.KeyUp && open:
			if a.ed.suggIdx < 0 {
				a.ed.suggIdx = len(matches) - 1
			} else {
				a.ed.suggIdx = max(a.ed.suggIdx-1, 0)
			}
			return true
		case k.Key == ui.KeyEnter && k.Mods == 0 && open && a.ed.suggIdx >= 0:
			a.takeSuggestion(o, matches[a.ed.suggIdx])
			a.ed.pending = editCommit
			return true
		case k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 && o.shiftAdd != nil:
			a.ed.draft = k.Text()
			o.shiftAdd()
			return true
		}
		return false
	})
	if open {
		width := box.Bounds().W
		ui.Overlay(c, func() {
			panel := ui.Box(c).MinWidth(max(width, 160)).MaxHeight(240).Margin(3, 0, 0, 0).Padding(4).Radius(8).
				Background(t.Background).Border(1, t.Border).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18)).
				AttachTo(box, ui.AnchorBottomStart, ui.AnchorTopStart)
			panel.Children(func() {
				for i, s := range matches {
					it := ui.ButtonBase(c.Key(fmt.Sprintf("sugg:%d", i))).Padding(3, 8).Radius(4).Label(s.text).KeepFocus()
					switch {
					case i == a.ed.suggIdx:
						it.Background(t.Accent)
					case it.Hovered():
						it.Background(t.SurfaceHover)
					}
					it.Children(func() {
						tx := ui.Text(c, s.text).FontSize(12).SingleLine()
						if i == a.ed.suggIdx {
							tx.TextColor(t.AccentText)
						}
					})
					if it.Clicked() {
						a.takeSuggestion(o, s)
						a.commitEdit(true)
					}
				}
			})
		})
	}
	if in.Submitted() {
		a.commitEdit(true)
		return
	}
	if in.Focused() {
		a.ed.focused = true
	} else if a.ed.focused {
		a.commitEdit(false)
	}
}

func suggestMatches(options []string, query string) []string {
	q := foldText(query)
	if q == "" {
		return nil
	}
	var out []string
	for _, o := range options {
		f := foldText(o)
		if f == q || !strings.HasPrefix(f, q) {
			continue
		}
		out = append(out, o)
	}
	return out
}

func foldText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (a *App) tinyButton(c *ui.Context, t *ui.Theme, key, icon, label, tip string, show bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(20, 20).Shrink(0).Radius(4).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(tip)
	hovered := b.Hovered()
	hoverFade(b, hovered)
	if hovered {
		b.Background(t.SurfaceHover)
	} else if !show {
		b.Opacity(0).PassThrough()
	}
	b.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(12).TextColor(t.TextMuted)
	})
	return b
}

func (a *App) headerTitle(c *ui.Context, t *ui.Theme) {
	d := a.editTarget()
	ui.Box(c).FillWidth().Margin(6, -5, 4, -5).Children(func() {
		a.editableValue(c, t, "head", fieldText(d, titleField(d.Type)), valueOpts{
			label:       "条目标题",
			placeholder: tr("(无标题)"),
			size:        19,
			font:        settingsTitleFont,
			weight:      600,
			lineHeight:  1.3,
			area:        true,
			minH:        30,
		})
	})
}

func (a *App) abstractSection(c *ui.Context, t *ui.Theme) {
	d := a.editTarget()
	abs := fieldText(d, "abstractNote")
	sc, err := zschema.Load()
	has := err == nil && sc.ValidField(d.Type, "abstractNote")
	if abs == "" && (!has || !a.canEditTarget()) {
		return
	}
	a.section(c, secAbstract, tr("摘要"), 0, func() {
		a.editableValue(c, t, "f:abstractNote", abs, valueOpts{label: tr("摘要"), placeholder: tr("添加摘要..."), area: true, newline: true})
		if d.ID != 0 && abs != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				a.trAbstractButton(c, d.ID, abstractTranslation(fieldValue(d.Fields, "extra")) != "")
			})
		}
		a.trAbstractLine(c, t, d)
	})
}

func (a *App) infoEdit(c *ui.Context, t *ui.Theme) {
	d := a.editTarget()
	sc, err := zschema.Load()
	if err != nil {
		infoGrid(c, t, d, a.openInBrowser, func(f string) { a.journalRankRow(c, t, f, false) })
		a.citedInfoRow(c, t)
		return
	}
	tf := titleField(d.Type)
	lib := a.suggestLibrary()
	label := func(s string, empty bool) {
		col := t.TextMuted
		if empty {
			col = colorMix(t.TextMuted, t.Background, 0.5)
		}
		ui.Text(c, s).FontSize(12).LineHeight(1.4).TextColor(col).
			TextAlign(ui.End).JustifySelf(ui.End).Padding(4, 0).SingleLine()
	}
	ui.Grid(c).ColumnTracks(ui.Fixed(detailLabelColWidth()), ui.Fr(1)).GapX(9).GapY(0).Children(func() {
		label(fieldName("itemType"), false)
		ui.Row(c).MinWidth(0).Children(func() { a.typeSelect(c, t) })
		tfVal := fieldText(d, tf)
		label(fieldName(tf), strings.TrimSpace(tfVal) == "" && a.ed.key != "f:"+tf)
		a.ed.valW = a.editableValue(c, t, "f:"+tf, tfVal, valueOpts{label: fieldName(tf), area: true}).Bounds().W
		a.ed.menu, a.ed.menuNow = a.ed.menuNow, 0
		for i := 0; i < len(a.ed.creators); i++ {
			a.creatorRow(c, t, sc, i, lib)
		}
		for _, f := range sc.Fields(d.Type) {
			if f == tf || f == "abstractNote" {
				continue
			}
			multi := f == "extra"
			val := fieldText(d, f)
			label(fieldName(f), strings.TrimSpace(val) == "" && a.ed.key != "f:"+f)
			if link := openableFieldLink(f, val); link != "" {
				o := valueOpts{label: fieldName(f)}
				if f == "DOI" {
					o.color = t.Accent
					o.hasColor = true
					o.singleLine = true
				}
				ui.Row(c).MinWidth(0).Gap(2).AlignItems(ui.Center).Children(func() {
					a.editableValue(c, t, "f:"+f, val, o)
					fieldLinkButton(c, t, "edit:"+f, fieldName(f), link, a.openInBrowser)
				})
				continue
			}
			if isDateField(d.Type, f) {
				dateRow := ui.Row(c.Key("dr:" + f)).MinWidth(0).Gap(4).AlignItems(ui.Center)
				dateShow := dateRow.Hovered() || a.ed.key == "f:"+f
				dateRow.Children(func() {
					a.editableValue(c, t, "f:"+f, val, valueOpts{label: fieldName(f)})
					if dateShow {
						a.dateHint(c, t, "f:"+f, val)
					}
				})
				continue
			}
			o := valueOpts{label: fieldName(f), area: multi, newline: multi}
			if f == "DOI" {
				o.color = t.Accent
				o.hasColor = true
				o.singleLine = true
			}
			o.src = a.fieldSuggestSource(d.Type, f, lib)
			a.editableValue(c, t, "f:"+f, val, o)
			a.journalRankRow(c, t, f, true)
		}
		added, modified, _ := a.st.ItemTimes(d.ID)
		label(tr("添加日期"), false)
		ui.Text(c, localTime(added)).FontSize(12).LineHeight(1.4).Padding(4, 5).MinHeight(25)
		label(tr("修改日期"), false)
		ui.Text(c, localTime(modified)).FontSize(12).LineHeight(1.4).Padding(4, 5).MinHeight(25)
	})
	a.citedInfoRow(c, t)
}

func (a *App) dateHint(c *ui.Context, t *ui.Theme, key, value string) {
	if !a.canEditTarget() {
		return
	}
	if a.ed.key == key {
		value = a.ed.draft
	}
	if strings.TrimSpace(value) == "" {
		return
	}
	year, month, day := dateHintParts(value)
	ui.Row(c).Gap(3).Shrink(0).AlignItems(ui.Center).Children(func() {
		for _, part := range []struct {
			s  string
			on bool
		}{{"y", year}, {"m", month}, {"d", day}} {
			col := t.TextMuted.Alpha(0.35)
			if part.on {
				col = t.TextMuted
			}
			ui.Text(c, part.s).FontSize(10).TextColor(col)
		}
	})
}

func (a *App) typeSelect(c *ui.Context, t *ui.Theme) {
	d := a.editTarget()
	sel := ui.SelectBase(c.Key("itype"), &a.ed.typeSel)
	sel.Trigger.Padding(3, 5).MinHeight(25).Radius(4).Gap(4).AlignItems(ui.Center).Label("条目类型")
	hovered := sel.Trigger.Hovered()
	hoverFade(sel.Trigger, hovered)
	if hovered {
		sel.Trigger.Background(t.SurfaceHover)
	}
	sel.Trigger.Children(func() {
		ui.Text(c, typeName(a.ed.typeSel)).FontSize(12).LineHeight(1.4)
		ui.Icon(c, icons.Get("chevron-down")).FontSize(10).TextColor(t.TextMuted)
	})
	sel.Popup(func(panel ui.Element) {
		panel.AttachedOrigin().Transition(motionOverlay).Margin(2, 0, 0, 0).Padding(4).Radius(8).Background(t.Background).Border(1, t.Border).MinWidth(160)
		for _, typ := range editableTypes() {
			it := sel.Item(typ).Padding(3, 10).Radius(5)
			if it.Highlighted() {
				it.Background(t.Accent).TextColor(t.AccentText)
			}
			it.Children(func() { ui.Text(c, typeName(typ)).FontSize(12.5) })
		}
	})
	if a.ed.typeSel != d.Type && !a.ed.typeAsk {
		a.requestType(a.ed.typeSel)
	}
}

func (a *App) creatorRow(c *ui.Context, t *ui.Theme, sc *zschema.Schema, i, lib int) {
	d := a.editTarget()
	cr := a.ed.creators[i]
	n := len(a.ed.creators)
	role := ui.Row(c.Key(fmt.Sprintf("crole%d", i))).JustifySelf(ui.End).AlignItems(ui.Center)
	showGrip := role.Hovered() || getHoverCreator(a) == i || a.ed.menu == i+1 || strings.HasPrefix(a.ed.key, fmt.Sprintf("c:%d:", i))
	emptyCreator := strings.TrimSpace(cr.Last) == "" && strings.TrimSpace(cr.First) == "" && !strings.HasPrefix(a.ed.key, fmt.Sprintf("c:%d:", i))
	roleCol := t.TextMuted
	if emptyCreator {
		roleCol = colorMix(t.TextMuted, t.Background, 0.5)
	}
	role.Children(func() {
		gripBox := ui.Box(c).AlignItems(ui.Center).Justify(ui.Center)
		if !showGrip {
			gripBox.Opacity(0)
		}
		gripBox.Children(func() {
			a.creatorGrip(c, t, i, n)
		})
		rb := ui.ButtonBase(c.Key(fmt.Sprintf("role%d", i))).Padding(4, 0).MinHeight(25).Radius(4).Label(fmt.Sprintf("第 %d 个创建者类型", i+1))
		hovered := rb.Hovered()
		hoverFade(rb, hovered)
		if hovered {
			rb.Background(t.SurfaceHover)
		}
		rb.Children(func() {
			ui.Text(c, roleName(cr.Role)).FontSize(12).LineHeight(1.4).TextColor(roleCol).SingleLine()
		})
		rb.PopoverMenuButton(func(m *ui.Menu) {
			for _, r := range sc.CreatorTypes(d.Type) {
				if m.Item(roleName(r)).Checked(r == cr.Role).Chosen() {
					a.creatorOp(i, "role:"+r)
				}
			}
		})
	})
	row := ui.Row(c.Key(fmt.Sprintf("cr%d", i))).MinWidth(0).Gap(1).AlignItems(ui.Center)
	a.creatorRowDrag(c, t, row, i, n)
	rowHovered := row.Hovered()
	if rowHovered {
		if setHoverCreator(a, i) {
			a.invalidate()
		}
	} else if getHoverCreator(a) == i {
		if setHoverCreator(a, -1) {
			a.invalidate()
		}
	}
	show := rowHovered || role.Hovered() || a.ed.menu == i+1 || strings.HasPrefix(a.ed.key, fmt.Sprintf("c:%d:", i))
	room := float32(0)
	if show {
		room = a.ed.valW - 4*20 - 6
	}
	row.Children(func() {
		k := fmt.Sprintf("c:%d:", i)
		if cr.Mode == 0 {
			room = (room - 6) / 2
		}
		add := func() { a.creatorOp(i, "add") }
		if cr.Mode == 1 {
			a.editableValue(c, t, k+"last", cr.Last, valueOpts{label: fmt.Sprintf("第 %d 个创建者全称", i+1), placeholder: tr("全称"), fit: true, max: room, shiftAdd: add, src: a.creatorFullSuggestSource(lib, cr.Role)})
		} else {
			a.editableValue(c, t, k+"last", cr.Last, valueOpts{label: fmt.Sprintf("第 %d 个创建者姓", i+1), placeholder: tr("姓"), fit: true, max: room, shiftAdd: add, src: a.creatorLastSuggestSource(lib, cr.Role), pick: a.creatorPick(i)})
			ui.Text(c, ",").FontSize(12).LineHeight(1.4).TextColor(t.TextMuted).Margin(0, -3, 0, -5)
			a.editableValue(c, t, k+"first", cr.First, valueOpts{label: fmt.Sprintf("第 %d 个创建者名", i+1), placeholder: tr("名"), fit: true, max: room, shiftAdd: add, src: a.creatorFirstSuggestSource(lib, cr.Role)})
		}
		tip := "显示一个输入框"
		if cr.Mode == 1 {
			tip = "显示两个输入框"
		}
		bar := ui.Row(c).Gap(1).AlignItems(ui.Center).Shrink(0)
		if show {
			bar.Margin(0, 0, 0, 2)
		} else {
			bar.Width(0).Opacity(0).PassThrough()
		}
		bar.Children(func() {
			if a.tinyButton(c, t, fmt.Sprintf("crm%d", i), "arrow-left-right", fmt.Sprintf("第 %d 个创建者%s", i+1, tip), tip, show).Clicked() {
				a.creatorOp(i, "mode")
			}
			if a.tinyButton(c, t, fmt.Sprintf("crx%d", i), "minus", fmt.Sprintf("移除第 %d 个创建者", i+1), "移除", show).Clicked() {
				a.creatorOp(i, "remove")
			}
			if a.tinyButton(c, t, fmt.Sprintf("cra%d", i), "plus", fmt.Sprintf("在第 %d 个创建者后添加", i+1), "添加", show).Clicked() {
				a.creatorOp(i, "add")
			}
			a.tinyButton(c, t, fmt.Sprintf("cro%d", i), "ellipsis", fmt.Sprintf("第 %d 个创建者选项", i+1), "打开上下文菜单", show).PopoverMenuButton(func(m *ui.Menu) {
				a.ed.menuNow = i + 1
				if cr.Mode == 0 && m.Item("交换 名字/姓氏").Chosen() {
					a.creatorOp(i, "swap")
				}
				if cr.Mode == 0 {
					m.Separator()
				}
				if m.Item("移动到顶端").Disabled(i == 0).Chosen() {
					a.creatorOp(i, "top")
				}
				if m.Item("上移").Disabled(i == 0).Chosen() {
					a.creatorOp(i, "up")
				}
				if m.Item("下移").Disabled(i == n-1).Chosen() {
					a.creatorOp(i, "down")
				}
			})
		})
	})
}

func (a *App) tagSection(c *ui.Context, t *ui.Theme) {
	d := a.editTarget()
	edit := a.canEditTarget()
	if len(d.Tags) == 0 && !edit {
		return
	}
	open := !a.shut[secTags]
	var p ui.CollapsibleParts
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		p = ui.CollapsibleBase(c.Key("secTags"), &open)
		p.Trigger.Grow(1).Padding(9, 0, 6, 0).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("chevron-right")).FontSize(11).TextColor(t.TextMuted).Rotate(90 * p.Progress())
			ui.Text(c, tr("标签")).Bold().FontSize(12.5)
			if len(d.Tags) > 0 {
				ui.Text(c, fmt.Sprint(len(d.Tags))).FontSize(11.5).TextColor(t.TextMuted)
			}
		})
		if edit && a.tinyButton(c, t, "tag+", "plus", tr("添加标签"), tr("添加"), true).Clicked() {
			a.setPaneOpen(secTags, true)
			open = true
			a.beginEdit("t:+", "")
		}
	})
	p.Panel(func() {
		list := ui.Column(c).Gap(0).Padding(0, 0, 8, 0)
		list.Children(func() {
			for _, tag := range a.itemTagOrder(d.Tags) {
				a.itemTagRow(c, t, d, tag, edit)
			}
			if a.ed.key == "t:+" {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.Get("tag")).FontSize(12).TextColor(t.TextMuted).Margin(0, 0, 0, 4)
					a.editableValue(c, t, "t:+", "", valueOpts{label: "新标签", suggest: a.tagSuggestions(d.Tags, "")})
				})
			}
		})
		list.PopoverMenu(func(m *ui.Menu) { a.itemTagMenu(m, d, edit) })
	})
	a.paneSection(p.Trigger, sectionIcons[secTags], "标签")
	a.setPaneOpen(secTags, open)
	ui.Divider(c)
}

func (a *App) tagSuggestions(have []string, self string) []string {
	if a.ed.key != "t:"+self && !(self == "" && a.ed.key == "t:+") {
		return []string{}
	}
	out := make([]string, 0, len(a.tags))
	for _, tag := range a.tags {
		if !slices.Contains(have, tag) {
			out = append(out, tag)
		}
	}
	return out
}

func (a *App) typeDialog(c *ui.Context) {
	r := marginAlert(c, &a.ed.typeAsk, "更改条目类型", "您确定要更改条目类型吗？\n\n下列字段将丢失：\n\n"+a.ed.typeLost, "取消", "确定")
	if r == 1 {
		a.applyType(a.ed.typeNext)
	}
	if r != -1 {
		if d := a.editTarget(); d != nil {
			a.ed.typeSel = d.Type
		}
	}
}
