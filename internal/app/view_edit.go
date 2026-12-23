package app

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/unicode/norm"
	"gotero/internal/icons"
	"gotero/internal/zschema"
	"gotero/model"
)

type valueOpts struct {
	label       string
	placeholder string
	size        float32
	bold        bool
	weight      int
	font        string
	lineHeight  float32
	color       s.Color
	hasColor    bool
	singleLine  bool
	minH        float32
	area        bool
	newline     bool
	suggest     []string
	suggestFn   func() []string
	src         suggFunc
	pick        func(suggItem)
	shiftAdd    func()
	fit         bool
	maxFn       func() float32
	valFn       func() string
	peekFn      func() string
}

func (a *App) liveFieldValue(key, fallback string, o valueOpts) (func() string, func() string) {
	if o.valFn != nil {
		peek := o.peekFn
		if peek == nil {
			peek = func() string { return ui.Untrack(o.valFn) }
		}
		return o.valFn, peek
	}
	get := func() string {
		if a.ed.target != nil {
			switch {
			case key == "head":
				return fieldText(a.ed.target, titleField(a.ed.target.Type))
			case strings.HasPrefix(key, "f:"):
				return fieldText(a.ed.target, key[2:])
			}
			return fallback
		}
		d := a.sig().detail.Get()
		if d == nil {
			return fallback
		}
		switch {
		case key == "head":
			if d.Type == "attachment" {
				return d.Title
			}
			return fieldText(d, titleField(d.Type))
		case strings.HasPrefix(key, "f:"):
			return fieldText(d, key[2:])
		case key == "fn":
			raw, _, _ := a.st.AttachmentPath(d.ID)
			return attachmentBaseName(raw)
		case key == "an":
			return a.attachmentNoteText(d)
		}
		return fallback
	}
	peek := func() string { return ui.Untrack(get) }
	return get, peek
}

func (a *App) editableValue(t *ui.Theme, key, value string, o valueOpts) ui.Element {
	_ = t
	es := a.ed.sig()
	if o.size == 0 {
		o.size = 12
	}
	if o.lineHeight == 0 {
		o.lineHeight = 1.4
	}
	if o.minH == 0 {
		o.minH = max(25, o.size*o.lineHeight+6)
	}
	valGet, valPeek := a.liveFieldValue(key, value, o)
	isEditing := func() bool { return es.key.Get() == key }
	growAttr := func() float32 {
		if o.fit && !isEditing() {
			return 0
		}
		return 1
	}
	box := ui.Row().Style(s.MinWidth(0), s.Align(s.Center), s.Grow(growAttr))
	padY := float32(spaceTight)
	inPadY := padY - 1
	if o.size > 15 {
		padY = spaceHair
		inPadY = padY - 1
	}
	textBase := func() s.Attr {
		var attrs []s.Attr
		attrs = append(attrs, s.FontSize(o.size))
		if o.font != "" {
			attrs = append(attrs, s.Font(o.font))
		}
		if o.weight > 0 {
			attrs = append(attrs, s.FontWeight(s.Weight(o.weight)))
		} else if o.bold {
			attrs = append(attrs, s.FontWeight(s.Bold))
		}
		if o.lineHeight > 0 {
			attrs = append(attrs, s.LineHeight(o.lineHeight))
		}
		return s.Of(attrs...)
	}()

	return box.Children(func() {
		ui.Show(a.canEditTargetReactive, func() {
			ui.Show(isEditing, func() {
				if o.suggest != nil || o.suggestFn != nil || o.src != nil {
					a.editableSuggest(key, o, textBase, box)
					return
				}
				inStyle := s.Of(
					textBase,
					s.Grow(1), s.Shrink(1), s.MinWidth(0),
					s.Padding(inPadY, spaceTight), s.Radius(4),
					s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Accent),
				)
				area := o.area
				newline := o.newline
				onKey := func(k ui.TextKey) bool {
					switch {
					case k.Key == ui.KeyEscape:
						a.cancelEdit()
						return true
					case k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 && o.shiftAdd != nil:
						a.ed.draft = k.Text()
						es.draft.Set(k.Text())
						o.shiftAdd()
						return true
					case k.Key == ui.KeyEnter && area && (k.Mods&ui.Shift == 0 || !newline):
						a.ed.draft = k.Text()
						es.draft.Set(k.Text())
						a.commitEdit(true)
						return true
					}
					return false
				}
				if o.area {
					ta := ui.TextAreaBase(es.draft).Lines(1, 14).
						Placeholder(o.placeholder).
						OnChange(func() { a.ed.draft = es.draft.Peek() }).
						OnTextKey(onKey)
					if a.ed.fresh {
						a.ed.fresh = false
						ta.SetTextSelection(0, utf8.RuneCountInString(es.draft.Peek()))
					}
					ta.Key("e:" + key).Style(inStyle).Label(o.label).AutoFocus().
						OnFocus(func(focused bool) {
							if focused {
								a.ed.focused = true
							} else if a.ed.focused && a.ed.key == key {
								a.commitEdit(false)
							}
						})
					return
				}
				in := ui.TextInputBase(es.draft).
					Placeholder(o.placeholder).
					OnChange(func() { a.ed.draft = es.draft.Peek() }).
					OnSubmit(func() {
						if a.ed.key == key {
							a.commitEdit(true)
						}
					}).
					OnTextKey(onKey)
				if a.ed.fresh {
					a.ed.fresh = false
					in.SetTextSelection(0, utf8.RuneCountInString(es.draft.Peek()))
				}
				in.Key("e:" + key).Style(inStyle).Label(o.label).AutoFocus().
					OnFocus(func(focused bool) {
						if focused {
							a.ed.focused = true
						} else if a.ed.focused && a.ed.key == key {
							a.commitEdit(false)
						}
					})
			}, func() {
				b := ui.ButtonBase().Key("v:"+key).
					Style(
						s.MinWidth(0), s.MinHeight(o.minH),
						s.Padding(padY, spaceTight), s.Radius(4),
						s.BorderWidth(1), s.BorderColor(s.Transparent),
						s.Align(s.Center),
						hoverFade(s.Background(s.Palette.SurfaceHover)),
					).
					Label("编辑" + o.label).
					OnClick(func() { a.beginEdit(key, valPeek()) })
				a.attachTitleCaseMenu(b, key)
				if !o.fit {
					b.Style(s.Grow(1))
				}
				b.Children(func() {
					tx := ui.Text(func() string {
						if v := valGet(); v != "" {
							return v
						}
						return o.placeholder
					}).Style(
						textBase,
						s.Shrink(1),
						s.TextColor(func() s.Color {
							v := valGet()
							if v == "" {
								return s.Palette.TextMuted
							}
							if o.hasColor {
								return o.color
							}
							return s.Palette.Text
						}),
					)
					if !o.fit {
						tx.Style(s.Grow(1))
					}
					if o.fit || o.singleLine {
						tx.Style(s.SingleLine(true), s.MinWidth(0))
					}
					if o.maxFn != nil {
						tx.Style(s.MaxWidth(func() s.Length {
							if m := o.maxFn(); m > 12 {
								return s.Px(m - 12)
							}
							return s.Auto
						}))
					}
				})
			})
		}, func() {
			tx := ui.Text(valGet).Selectable().Style(textBase, s.Grow(1), s.Shrink(1), s.Padding(padY, spaceTight))
			if o.hasColor {
				tx.Style(s.TextColor(o.color))
			}
			if o.singleLine {
				tx.Style(s.SingleLine(true), s.MinWidth(0))
			}
		})
	})
}

func (a *App) updateSuggestForDraft(key string, o valueOpts) {
	es := a.ed.sig()
	a.ed.draft = es.draft.Peek()
	q := strings.TrimSpace(a.ed.draft)
	if q != a.ed.suggQ {
		a.ed.suggQ, a.ed.suggIdx, a.ed.suggClosed = q, -1, false
		es.suggIdx.Set(-1)
		es.suggClosed.Set(false)
	}
	matches := a.suggItems(key, o, q)
	if a.ed.suggIdx >= len(matches) {
		a.ed.suggIdx = len(matches) - 1
		es.suggIdx.Set(a.ed.suggIdx)
	}
	es.suggItems.Set(slices.Clone(matches))
}

func (a *App) editableSuggest(key string, o valueOpts, textBase s.Attr, box ui.Element) {
	es := a.ed.sig()
	openNow := func() bool {
		return len(a.ed.suggList) > 0 && !a.ed.suggClosed
	}
	openReactive := func() bool {
		return len(es.suggItems.Get()) > 0 && !es.suggClosed.Get()
	}

	var in *ui.TextInputElement
	in = ui.TextInputBase(es.draft).
		Placeholder(o.placeholder).
		OnChange(func() {
			a.updateSuggestForDraft(key, o)
		}).
		OnSubmit(func() {
			if in != nil && in.Composing() {
				return
			}
			if a.ed.key == key {
				a.commitEdit(true)
			}
		}).
		OnTextKey(func(k ui.TextKey) bool {
			if in != nil && in.Composing() {
				switch k.Key {
				case ui.KeyEnter, ui.KeyUp, ui.KeyDown, ui.KeyEscape:
					return true
				}
				return false
			}
			matches := a.ed.suggList
			open := openNow()
			switch {
			case k.Key == ui.KeyEscape:
				if open {
					a.ed.suggClosed, a.ed.suggIdx = true, -1
					es.suggClosed.Set(true)
					es.suggIdx.Set(-1)
					return true
				}
				a.cancelEdit()
				return true
			case k.Key == ui.KeyDown && open:
				a.ed.suggIdx = min(a.ed.suggIdx+1, len(matches)-1)
				es.suggIdx.Set(a.ed.suggIdx)
				return true
			case k.Key == ui.KeyUp && open:
				if a.ed.suggIdx < 0 {
					a.ed.suggIdx = len(matches) - 1
				} else {
					a.ed.suggIdx = max(a.ed.suggIdx-1, 0)
				}
				es.suggIdx.Set(a.ed.suggIdx)
				return true
			case k.Key == ui.KeyEnter && k.Mods == 0 && open && a.ed.suggIdx >= 0 && a.ed.suggIdx < len(matches):
				a.takeSuggestion(o, matches[a.ed.suggIdx])
				a.commitEdit(true)
				return true
			case k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 && o.shiftAdd != nil:
				a.ed.draft = k.Text()
				es.draft.Set(k.Text())
				o.shiftAdd()
				return true
			}
			return false
		})
	if a.ed.fresh {
		a.ed.fresh = false
		in.SetTextSelection(0, utf8.RuneCountInString(es.draft.Peek()))
	}
	in.Key("e:"+key).
		Style(
			textBase,
			s.Grow(1), s.Shrink(1), s.MinWidth(0),
			s.Padding(spaceHair, spaceTight), s.Radius(4),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Accent),
		).
		Label(o.label).AutoFocus().
		OnFocus(func(focused bool) {
			if focused {
				a.ed.focused = true
			} else if a.ed.focused && a.ed.key == key {
				a.commitEdit(false)
			}
		})

	ui.Show(openReactive, func() {
		ui.AttachTo(box, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 3, MatchWidth: true}, func(panel ui.Element) {
			panel.Style(
				s.MinWidth(160), s.MaxHeight(240), s.Padding(spaceTight), s.Radius(8), s.Overflow(s.Scroll),
				s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.18)}),
			)
			ui.Dynamic(func() {
				matches := es.suggItems.Get()
				idx := es.suggIdx.Get()
				for i, item := range matches {
					i, item := i, item
					sel := i == idx
					ui.ButtonBase().Key(fmt.Sprintf("sugg:%d", i)).KeepFocus().
						Style(
							s.Padding(spaceTight, spaceGroup), s.Radius(4),
							s.When(sel, s.Background(s.Palette.Accent)),
							s.When(!sel, s.Hover(s.Background(s.Palette.SurfaceHover))),
						).
						Label(item.text).
						OnClick(func() {
							a.takeSuggestion(o, item)
							a.commitEdit(true)
						}).
						Children(func() {
							ui.Text(item.text).Style(
								s.FontSize(12), s.SingleLine(true),
								s.When(sel, s.TextColor(s.Palette.AccentText)),
							)
						})
				}
			})
		})
	})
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

func foldText(str string) string {
	str = strings.ToLower(strings.TrimSpace(str))
	var b strings.Builder
	for _, r := range norm.NFD.String(str) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (a *App) tinyButton(t *ui.Theme, key, icon, label, tip string, show bool) ui.Element {
	_ = t
	return a.tinyButtonWhen(key, icon, label, tip, func() bool { return show })
}

func (a *App) tinyButtonWhen(key, icon, label, tip string, show func() bool) ui.Element {
	hovered := ui.NewSignal(false)
	visible := func() bool { return show() || hovered.Get() }
	b := ui.ButtonBase().Key(key).
		Style(
			s.Width(20), s.Height(20), s.NoShrink(true), s.Radius(4),
			s.Justify(s.Center), s.Align(s.Center),
			s.Opacity(func() float32 {
				if visible() {
					return 1
				}
				return 0
			}),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		).
		PassThrough(func() bool { return !visible() }).
		OnHover(hovered.Set).
		Label(label).Tooltip(tip)
	b.Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	return b
}

func (a *App) headerTitle(t *ui.Theme) {
	d := a.editTarget()
	initVal := ""
	if d != nil {
		initVal = fieldText(d, titleField(d.Type))
	}
	ui.Box().Style(s.Width(s.Fill), s.Margin(spaceTight, -spaceTight, spaceTight, -spaceTight)).Children(func() {
		a.editableValue(t, "head", initVal, valueOpts{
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

func (a *App) abstractSection(t *ui.Theme) {
	absFn := func() string {
		d := a.editTargetReactive()
		if d == nil {
			return ""
		}
		return fieldText(d, "abstractNote")
	}
	showFn := func() bool {
		d := a.editTargetReactive()
		if d == nil {
			return false
		}
		abs := fieldText(d, "abstractNote")
		sc, err := zschema.Load()
		has := err == nil && sc.ValidField(d.Type, "abstractNote")
		return abs != "" || (has && a.canEditTargetReactive())
	}
	ui.Show(showFn, func() {
		a.section(secAbstract, tr("摘要"), 0, func() {
			d0 := a.editTarget()
			initAbs := ""
			if d0 != nil {
				initAbs = fieldText(d0, "abstractNote")
			}
			a.editableValue(t, "f:abstractNote", initAbs, valueOpts{
				label:       tr("摘要"),
				placeholder: tr("添加摘要..."),
				area:        true,
				newline:     true,
			})
			ui.Show(func() bool {
				d := a.editTargetReactive()
				return d != nil && d.ID != 0 && absFn() != ""
			}, func() {
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					if d := a.editTarget(); d != nil {
						a.trAbstractButton(d.ID, abstractTranslation(fieldValue(d.Fields, "extra")) != "")
					}
				})
			})
			if d := a.editTarget(); d != nil {
				a.trAbstractLine(t, d)
			}
		})
	})
}

func (a *App) infoEdit(t *ui.Theme) {
	c := ui.Current()
	es := a.ed.sig()
	d0 := a.editTarget()
	if d0 == nil {
		return
	}
	sc, err := zschema.Load()
	if err != nil {
		infoGrid(t, d0, a.wp2bOpenInBrowser, func(f string) { a.journalRankRow(t, f, false) })
		a.citedInfoRow(t)
		return
	}
	tf := titleField(d0.Type)
	lib := a.suggestLibrary()
	label := func(txt string, emptyFn func() bool) {
		ui.Text(txt).Style(
			s.FontSize(12), s.LineHeight(1.4),
			s.TextColor(func() s.Color {
				if emptyFn != nil && emptyFn() {
					return emptyFieldLabelColor(c)
				}
				return s.Palette.TextMuted
			}),
			s.TextAlign(s.End), s.JustifySelf(s.End), s.Padding(spaceTight, 0), s.SingleLine(true),
		)
	}

	ui.Box().Style(s.Columns(s.Tracks(s.Fixed(detailLabelColWidth()), s.Fr(1))), s.GapX(spaceGroup), s.GapY(0)).Children(func() {
		label(fieldName("itemType"), nil)
		ui.Row().Style(s.MinWidth(0)).Children(func() { a.typeSelect() })

		tfEmpty := func() bool {
			d := a.editTargetReactive()
			return strings.TrimSpace(fieldText(d, tf)) == "" && es.key.Get() != "f:"+tf
		}
		label(fieldName(tf), tfEmpty)
		tfEl := a.editableValue(t, "f:"+tf, fieldText(d0, tf), valueOpts{label: fieldName(tf), area: true})
		tfSz := tfEl.Size()
		ui.Watch(func() float32 { return tfSz.Get().Width }, func(w, _ float32) {
			if w > 0 {
				a.ed.valW = w
				es.valW.Set(w)
			}
		})

		creatorSlots := func() []int {
			cs := es.creators.Get()
			idxs := make([]int, len(cs))
			for i := range cs {
				idxs[i] = i
			}
			return idxs
		}
		ui.For(creatorSlots, func(i int) int { return i }, func(i int) {
			a.creatorRow(t, sc, d0.Type, i, lib)
		})

		for _, f := range sc.Fields(d0.Type) {
			f := f
			if f == tf || f == "abstractNote" {
				continue
			}
			multi := f == "extra"
			valOf := func() string { return fieldText(a.editTargetReactive(), f) }
			emptyFn := func() bool { return strings.TrimSpace(valOf()) == "" && es.key.Get() != "f:"+f }
			label(fieldName(f), emptyFn)

			if isDateField(d0.Type, f) {
				dateHovered := ui.NewSignal(false)
				dateShow := func() bool { return dateHovered.Get() || es.key.Get() == "f:"+f }
				ui.Row().Key("dr:"+f).
					Style(s.MinWidth(0), s.Gap(spaceTight), s.Align(s.Center)).
					OnHover(dateHovered.Set).
					Children(func() {
						a.editableValue(t, "f:"+f, fieldText(d0, f), valueOpts{label: fieldName(f)})
						ui.Show(dateShow, func() {
							a.dateHint("f:"+f, valOf)
						})
					})
				continue
			}

			o := valueOpts{label: fieldName(f), area: multi, newline: multi}
			if f == "DOI" {
				o.color = s.Palette.Accent
				o.hasColor = true
				o.singleLine = true
			}
			o.src = a.fieldSuggestSource(d0.Type, f, lib)
			linkOf := func() string { return wp2bOpenableFieldLink(f, valOf()) }
			ui.Row().Style(s.MinWidth(0), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
				a.editableValue(t, "f:"+f, fieldText(d0, f), o)
				ui.DynamicOn(linkOf, func(link string) {
					if link != "" {
						wp2bFieldLinkButton(t, "edit:"+f, fieldName(f), link, a.wp2bOpenInBrowser)
					}
				})
			})
			a.journalRankRow(t, f, true)
		}

		label(tr("添加日期"), nil)
		ui.Text(func() string {
			d := a.editTargetReactive()
			if d == nil || a.st == nil {
				return ""
			}
			added, _, _ := a.st.ItemTimes(d.ID)
			return localTime(added)
		}).Style(s.FontSize(12), s.LineHeight(1.4), s.Padding(spaceTight, spaceTight), s.MinHeight(25))

		label(tr("修改日期"), nil)
		ui.Text(func() string {
			d := a.editTargetReactive()
			if d == nil || a.st == nil {
				return ""
			}
			_, modified, _ := a.st.ItemTimes(d.ID)
			return localTime(modified)
		}).Style(s.FontSize(12), s.LineHeight(1.4), s.Padding(spaceTight, spaceTight), s.MinHeight(25))
	})
	a.citedInfoRow(t)
}

func (a *App) dateHint(key string, valFn func() string) {
	es := a.ed.sig()
	curVal := func() string {
		if es.key.Get() == key {
			return es.draft.Get()
		}
		return valFn()
	}
	ui.Show(func() bool { return a.canEditTargetReactive() && strings.TrimSpace(curVal()) != "" }, func() {
		ui.Row().Style(s.Gap(spaceTight), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			for idx, lit := range []string{"y", "m", "d"} {
				idx, lit := idx, lit
				ui.Text(lit).Style(s.FontSize(10), s.TextColor(func() s.Color {
					yr, mo, dy := dateHintParts(curVal())
					on := [...]bool{yr, mo, dy}[idx]
					if on {
						return s.Palette.TextMuted
					}
					return s.Palette.TextMuted.Alpha(0.35)
				}))
			}
		})
	})
}

func (a *App) typeSelect() {
	es := a.ed.sig()
	ui.Watch(es.typeSel.Get, func(typ, _ string) {
		a.ed.typeSel = typ
		if d := a.editTarget(); d != nil && typ != "" && typ != d.Type && !a.ed.typeAsk {
			a.requestType(typ)
		}
	})
	sel := ui.SelectBase(es.typeSel)
	sel.Trigger.Key("itype").
		Style(s.Padding(spaceTight, spaceTight), s.MinHeight(25), s.Radius(4), s.Gap(spaceTight), s.Align(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).
		Label("条目类型").
		Children(func() {
			ui.Text(func() string { return typeName(es.typeSel.Get()) }).Style(s.FontSize(12), s.LineHeight(1.4))
			ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
	sel.Popup(func(panel ui.Element) {
		panel.Style(
			motionOverlay,
			s.Margin(spaceHair, 0, 0, 0), s.Padding(spaceTight), s.Radius(8), s.MinWidth(160), s.Overflow(s.Scroll),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.16)}),
		)
		for _, typ := range editableTypes() {
			typ := typ
			lbl := typeName(typ)
			sel.Item(typ).Label(lbl).
				Style(
					s.Padding(spaceTight, spaceGroup), s.Radius(5),
					s.Focused(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)),
				).
				Children(func() {
					ui.Text(lbl).Style(s.FontSize(12.5))
				})
		}
	})
}

func (a *App) creatorRow(t *ui.Theme, sc *zschema.Schema, itemType string, i, lib int) {
	c := ui.Current()
	es := a.ed.sig()
	crOf := func() model.Creator {
		cs := es.creators.Get()
		if i >= 0 && i < len(cs) {
			return cs[i]
		}
		return model.Creator{Role: "author"}
	}
	crPeek := func() model.Creator {
		if i >= 0 && i < len(a.ed.creators) {
			return a.ed.creators[i]
		}
		return model.Creator{Role: "author"}
	}

	roleHovered := ui.NewSignal(false)
	rowHovered := ui.NewSignal(false)
	keyPrefix := fmt.Sprintf("c:%d:", i)
	showFn := func() bool {
		return rowHovered.Get() || roleHovered.Get() || es.hoverCreator.Get() == i || strings.HasPrefix(es.key.Get(), keyPrefix)
	}

	role := ui.Row().Key(fmt.Sprintf("crole%d", i)).
		Style(s.JustifySelf(s.End), s.Align(s.Center)).
		OnHover(roleHovered.Set)
	role.Children(func() {
		ui.Box().Style(
			s.Align(s.Center), s.Justify(s.Center),
			s.Opacity(func() float32 {
				if showFn() {
					return 1
				}
				return 0
			}),
		).Children(func() {
			a.creatorGrip(i)
		})
		rb := ui.ButtonBase().Key(fmt.Sprintf("role%d", i)).
			Style(s.Padding(spaceTight, 0), s.MinHeight(25), s.Radius(4), hoverFade(s.Background(s.Palette.SurfaceHover))).
			Label(fmt.Sprintf("第 %d 个创建者类型", i+1))
		rb.Children(func() {
			ui.Text(func() string { return roleName(crOf().Role) }).Style(
				s.FontSize(12), s.LineHeight(1.4), s.SingleLine(true),
				s.TextColor(func() s.Color {
					cr := crOf()
					empty := strings.TrimSpace(cr.Last) == "" && strings.TrimSpace(cr.First) == "" && !strings.HasPrefix(es.key.Get(), keyPrefix)
					if empty {
						return emptyFieldLabelColor(c)
					}
					return s.Palette.TextMuted
				}),
			)
		})
		rb.PopoverMenuButton(func(m *ui.Menu) {
			curRole := crPeek().Role
			curType := itemType
			if d := a.editTarget(); d != nil {
				curType = d.Type
			}
			for _, r := range sc.CreatorTypes(curType) {
				r := r
				m.Item(roleName(r)).Checked(r == curRole).OnClick(func() {
					a.creatorOp(i, "role:"+r)
				})
			}
		})
	})

	row := ui.Row().Key(fmt.Sprintf("cr%d", i)).
		Style(s.MinWidth(0), s.Gap(0), s.Align(s.Center)).
		OnHover(func(in bool) {
			rowHovered.Set(in)
			if in {
				es.hoverCreator.Set(i)
			} else if es.hoverCreator.Peek() == i {
				es.hoverCreator.Set(-1)
			}
		})
	a.creatorRowDrag(row, i)

	roomFull := func() float32 {
		if !showFn() {
			return 0
		}
		return es.valW.Get() - 4*20 - 6
	}
	roomHalf := func() float32 {
		if !showFn() {
			return 0
		}
		return (es.valW.Get() - 4*20 - 12) / 2
	}

	row.Children(func() {
		add := func() { a.creatorOp(i, "add") }
		ui.DynamicOn(func() string {
			cr := crOf()
			return fmt.Sprintf("%d:%s", cr.Mode, cr.Role)
		}, func(string) {
			cr0 := crPeek()
			if cr0.Mode == 1 {
				a.editableValue(t, keyPrefix+"last", cr0.Last, valueOpts{
					label:       fmt.Sprintf("第 %d 个创建者全称", i+1),
					placeholder: tr("全称"),
					fit:         true,
					maxFn:       roomFull,
					shiftAdd:    add,
					src:         a.creatorFullSuggestSource(lib, cr0.Role),
					valFn:       func() string { return crOf().Last },
				})
			} else {
				a.editableValue(t, keyPrefix+"last", cr0.Last, valueOpts{
					label:       fmt.Sprintf("第 %d 个创建者姓", i+1),
					placeholder: tr("姓"),
					fit:         true,
					maxFn:       roomHalf,
					shiftAdd:    add,
					src:         a.creatorLastSuggestSource(lib, cr0.Role),
					pick:        a.creatorPick(i),
					valFn:       func() string { return crOf().Last },
				})
				ui.Text(",").Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted), s.Margin(0, -spaceHair, 0, -spaceTight))
				a.editableValue(t, keyPrefix+"first", cr0.First, valueOpts{
					label:       fmt.Sprintf("第 %d 个创建者名", i+1),
					placeholder: tr("名"),
					fit:         true,
					maxFn:       roomHalf,
					shiftAdd:    add,
					src:         a.creatorFirstSuggestSource(lib, cr0.Role),
					valFn:       func() string { return crOf().First },
				})
			}
		})

		bar := ui.Row().Style(
			s.Gap(0), s.Align(s.Center), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				if showFn() {
					return s.Of(s.Margin(0, 0, 0, spaceHair), s.Opacity(1))
				}
				return s.Of(s.Width(0), s.Opacity(0))
			}),
		).PassThrough(func() bool { return !showFn() })

		bar.Children(func() {
			ui.DynamicOn(func() int { return crOf().Mode }, func(mode int) {
				tip := "显示一个输入框"
				if mode == 1 {
					tip = "显示两个输入框"
				}
				a.tinyButtonWhen(fmt.Sprintf("crm%d", i), "arrow-left-right", fmt.Sprintf("第 %d 个创建者%s", i+1, tip), tip, showFn).
					OnClick(func() { a.creatorOp(i, "mode") })
			})
			a.tinyButtonWhen(fmt.Sprintf("crx%d", i), "minus", fmt.Sprintf("移除第 %d 个创建者", i+1), "移除", showFn).
				OnClick(func() { a.creatorOp(i, "remove") })
			a.tinyButtonWhen(fmt.Sprintf("cra%d", i), "plus", fmt.Sprintf("在第 %d 个创建者后添加", i+1), "添加", showFn).
				OnClick(func() { a.creatorOp(i, "add") })
			a.tinyButtonWhen(fmt.Sprintf("cro%d", i), "ellipsis", fmt.Sprintf("第 %d 个创建者选项", i+1), "打开上下文菜单", showFn).
				PopoverMenuButton(func(m *ui.Menu) {
					cr := crPeek()
					n := len(a.ed.creators)
					if cr.Mode == 0 {
						m.Item("交换 名字/姓氏").OnClick(func() { a.creatorOp(i, "swap") })
						m.Separator()
					}
					m.Item("移动到顶端").Disabled(i == 0).OnClick(func() { a.creatorOp(i, "top") })
					m.Item("上移").Disabled(i == 0).OnClick(func() { a.creatorOp(i, "up") })
					m.Item("下移").Disabled(i == n-1).OnClick(func() { a.creatorOp(i, "down") })
				})
		})
	})
}

func (a *App) tagSection(t *ui.Theme) {
	es := a.ed.sig()
	tagsOf := func() []string {
		d := a.editTargetReactive()
		if d == nil {
			return nil
		}
		return a.itemTagOrder(d.Tags)
	}
	showFn := func() bool {
		return len(tagsOf()) > 0 || a.canEditTargetReactive()
	}
	openSig := a.paneOpenSig(secTags)
	ui.Watch(openSig.Get, func(on, _ bool) {
		a.wp2bSetPaneOpen(secTags, on)
	})

	ui.Show(showFn, func() {
		var p *ui.CollapsibleParts
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			p = ui.CollapsibleBase(openSig)
			p.Trigger.Key("secTags").
				Style(s.Grow(1), s.Padding(spaceGroup, 0, spaceGroup, 0), s.Gap(spaceGroup), s.Align(s.Center)).
				Children(func() {
					ui.Icon(icons.Get("chevron-right")).Style(
						s.FontSize(11), s.TextColor(s.Palette.TextMuted),
						s.When(openSig, s.Rotate(90)),
						ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}}),
					)
					ui.Text(tr("标签")).Style(s.FontWeight(s.Bold), s.FontSize(12.5))
					ui.Show(func() bool { return len(tagsOf()) > 0 }, func() {
						ui.Text(func() string { return fmt.Sprint(len(tagsOf())) }).
							Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})
				})
			ui.Show(a.canEditTargetReactive, func() {
				a.tinyButton(t, "tag+", "plus", tr("添加标签"), tr("添加"), true).OnClick(func() {
					a.expandPaneSection(secTags, nil)
					a.beginEdit("t:+", "")
				})
			})
		})
		p.Panel(func(ui.Element) {
			list := ui.Column().Style(s.Gap(0), s.Padding(0, 0, spaceGroup, 0))
			list.Children(func() {
				ui.For(tagsOf, func(tag string) string { return tag }, func(tag string) {
					a.itemTagRow(t, tag)
				})
				ui.Show(func() bool { return es.key.Get() == "t:+" }, func() {
					ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
						ui.Icon(icons.Get("tag")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, 0, spaceTight))
						a.editableValue(t, "t:+", "", valueOpts{
							label: "新标签",
							suggestFn: func() []string {
								var have []string
								if d := a.editTarget(); d != nil {
									have = d.Tags
								}
								return a.tagSuggestions(have, "")
							},
							valFn: func() string { return "" },
						})
					})
				})
			})
			list.PopoverMenu(func(m *ui.Menu) {
				if d := a.editTarget(); d != nil {
					a.itemTagMenu(m, d, a.canEditTarget())
				}
			})
		})
		a.recordPaneSection(p.Trigger, secTags, "标签")
		ui.Divider()
	})
}

func (a *App) tagSuggestions(have []string, self string) []string {
	if a.ed.key != "t:"+self && !(self == "" && a.ed.key == "t:+") {
		return []string{}
	}
	tags := a.sig().tags.Peek()
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if !slices.Contains(have, tag) {
			out = append(out, tag)
		}
	}
	return out
}

func (a *App) typeDialog() {
	es := a.ed.sig()
	ui.Watch(es.typeAsk.Get, func(on, was bool) {
		a.ed.typeAsk = on
		if was && !on {
			if d := a.editTarget(); d != nil {
				a.ed.typeSel = d.Type
				es.typeSel.Set(d.Type)
			}
		}
	})
	marginAlertWith(es.typeAsk,
		func() string { return "更改条目类型" },
		func() string {
			return "您确定要更改条目类型吗？\n\n下列字段将丢失：\n\n" + es.typeLost.Peek()
		},
		ui.AlertButton{Label: "取消", OnClick: func() {
			if d := a.editTarget(); d != nil {
				a.ed.typeSel = d.Type
				es.typeSel.Set(d.Type)
			}
		}},
		ui.AlertButton{Label: "确定", OnClick: func() {
			a.applyType(a.ed.typeNext)
		}},
	)
}
