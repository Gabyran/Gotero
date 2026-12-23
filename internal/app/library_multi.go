package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

const multiPreviewLimit = 20

type multiPreviewItem struct {
	id    int64
	title string
	meta  string
}

var (
	multiHeadLook = s.Of(
		s.NoShrink(true), s.Width(s.Fill), s.Padding(spaceInset, spaceInset), s.Gap(spaceTight),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator),
	)
	multiBadgeLook = s.Of(
		s.NoShrink(true), s.Padding(spaceHair, spaceGroup), s.Radius(999), s.Background(marginStyle.AccentSoft),
	)
	multiCardLook = s.Of(
		s.Basis(0), s.Grow(1), s.Shrink(1), s.MinWidth(0),
		s.Height(30), s.Padding(0, spaceGroup), s.Gap(spaceGroup), s.Radius(6),
		s.Align(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	)
	multiRowCardLook = s.Of(
		s.Width(s.Fill), s.Padding(spaceGroup, spacePair), s.Gap(spaceTight), s.Radius(7),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
	)
	multiDangerLook = s.Of(
		s.NoShrink(true), s.Height(28), s.Padding(0, spaceGroup), s.Gap(spaceTight), s.Radius(6),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(marginStyle.MarkSoft), s.BorderWidth(1), s.BorderColor(marginStyle.Mark.Alpha(0.28)),
		s.TextColor(marginStyle.Mark),
		hoverFade(s.Background(marginStyle.Mark.Alpha(0.16))),
	)
	multiFootLook = s.Of(
		s.NoShrink(true), s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
		s.Background(marginStyle.Margin), s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator),
	)
)

func (a *App) renderLibMulti() {
	chosen := a.lv().chosen
	sg := a.sig()

	selectedIDs := func() []int64 {
		chosen.Keys()
		return a.wp2bChosenIDs()
	}

	canCopyCite := func() bool {
		return len(a.wp2bRegularIDs(a.wp2bTopIDs(selectedIDs()))) > 0
	}

	canExport := func() bool {
		_, show, ok := a.exportMenuItem(a.wp2bTopIDs(selectedIDs()))
		return show && ok
	}

	canMerge := func() ([]int64, string, bool) {
		ids := selectedIDs()
		if a.isDuplicates() {
			return nil, tr("当前已在合并重复视图中"), false
		}
		reg := a.wp2bRegularIDs(a.wp2bTopIDs(ids))
		if len(reg) < 2 {
			return nil, tr("需要至少选择 2 个常规条目才能合并"), false
		}
		first := a.typeOf(reg[0])
		for _, id := range reg[1:] {
			if a.typeOf(id) != first {
				return nil, tr("仅支持合并相同类型的条目"), false
			}
		}
		return reg, tr("合并所选条目"), true
	}

	previewItems := ui.NewMemoFunc(func() []multiPreviewItem {
		ids := selectedIDs()
		items := sg.items.Get()
		limit := len(ids)
		if limit > multiPreviewLimit {
			limit = multiPreviewLimit
		}
		out := make([]multiPreviewItem, 0, limit)
		for _, id := range ids[:limit] {
			out = append(out, a.multiPreviewRow(id, items))
		}
		return out
	}, nil)

	actionCard := func(key, icon, label string) ui.Element {
		b := ui.ButtonBase().Key("multi:" + key).Style(multiCardLook).Label(label)
		b.Children(func() {
			ui.Icon(icons.Get(icon)).Style(s.FontSize(13.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		})
		return b
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {

		ui.Column().Style(multiHeadLook).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return trf("已选择 %d 个条目", chosen.Len()) }).
					Style(s.Font(settingsTitleFont), s.FontSize(17), s.FontWeight(600), s.LineHeight(1.25), s.TextColor(s.Palette.Text))
				ui.Box().Style(multiBadgeLook).Children(func() {
					ui.Text(tr("批量操作")).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.SingleLine(true))
				})
			})
			ui.Text(tr("可直接对选中条目执行以下常用操作，或在列表右键查看更多。")).
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})

		ui.Column().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(spaceInset, spaceInset, spacePair, spaceInset), s.Gap(spaceGroup)).Children(func() {
			ui.Text(tr("常用操作")).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
				actionCard("tag", "tag", tr("打标签…")).OnClick(a.quickTagOpen)
				actionCard("coll", "folder-plus", tr("添加到分类…")).PopoverMenuButton(func(m *ui.Menu) {
					a.addToCollMenu(m, a.wp2bTopIDs(a.wp2bChosenIDs()))
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
				actionCard("cite", "quote", tr("复制引文")).
					Style(s.Opacity(func() float32 {
						if !canCopyCite() {
							return 0.45
						}
						return 1
					})).
					Disabled(func() bool { return !canCopyCite() }).
					OnClick(func() { a.copyCitation(false) })
				actionCard("merge", "copy", tr("合并条目…")).
					Style(s.Opacity(func() float32 {
						if _, _, ok := canMerge(); !ok {
							return 0.45
						}
						return 1
					})).
					Disabled(func() bool { _, _, ok := canMerge(); return !ok }).
					Tooltip(func() string { _, tip, _ := canMerge(); return tip }).
					OnClick(func() {
						if ids, _, ok := canMerge(); ok {
							selBefore := sg.selID.Peek()
							a.mergeItems(ids)
							if len(a.dupAdhoc) >= 2 && sg.selID.Peek() == selBefore {
								for _, id := range a.dupAdhoc {
									if id != selBefore {
										sg.selID.Set(id)
										break
									}
								}
							}
						}
					})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
				actionCard("export", "download", tr("导出条目…")).
					Style(s.Opacity(func() float32 {
						if !canExport() {
							return 0.45
						}
						return 1
					})).
					Disabled(func() bool { return !canExport() }).
					OnClick(func() { a.exportIDs(a.wp2bTopIDs(a.wp2bChosenIDs()), "导出的条目") })
				ui.Show(func() bool {
					sg.prefsRev.Get()
					return a.matrixOn()
				}, func() {
					actionCard("matrix", "file-spreadsheet", tr("文献矩阵…")).
						Style(s.Opacity(func() float32 {
							if !canCopyCite() {
								return 0.45
							}
							return 1
						})).
						Disabled(func() bool { return !canCopyCite() }).
						OnClick(func() { a.openMatrix(a.wp2bChosenIDs()) })
				}, func() {
					ui.Box().Style(s.Basis(0), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				})
			})
		})

		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Box().Style(s.NoShrink(true), s.Padding(spaceHair, spaceInset, spaceGroup, spaceInset)).Children(func() {
				ui.Text(tr("已选清单")).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
			})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, spaceInset, spacePair, spaceInset)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
					ui.For(previewItems, func(it multiPreviewItem) int64 { return it.id }, func(it multiPreviewItem) {
						ui.Column().Key(fmt.Sprintf("mprev:%d", it.id)).Style(multiRowCardLook).Children(func() {
							ui.Text(it.title).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true))
							if it.meta != "" {
								ui.Text(it.meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							}
						})
					})
					ui.Show(func() bool { return len(selectedIDs()) > multiPreviewLimit }, func() {
						ui.Text(func() string {
							n := len(selectedIDs()) - multiPreviewLimit
							if n < 0 {
								n = 0
							}
							return trf("还有 %d 个条目未展开", n)
						}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(spaceTight, spaceTight))
					})
				})
			})
		})

		ui.Row().Style(multiFootLook).Children(func() {
			if a.inTrash() {
				ui.Button(tr("还原到文库中")).OnClick(func() { a.restore(a.wp2bChosenIDs()) })
				ui.Spacer()
				b := ui.ButtonBase().Key("multi-erase").Style(multiDangerLook).Label(tr("永久删除…")).
					OnClick(func() { a.ask("erase", a.wp2bChosenIDs(), 0) })
				b.Children(func() {
					ui.Icon(icons.Get("trash-2")).Style(s.FontSize(13), s.TextColor(marginStyle.Mark), s.NoShrink(true))
					ui.Text(tr("永久删除…")).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(marginStyle.Mark), s.SingleLine(true))
				})
				return
			}
			ui.Text(tr("仅移入回收站，可随时还原")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.SingleLine(true))
			b := ui.ButtonBase().Key("multi-trash").Style(multiDangerLook).Label(tr("移到回收站")).
				OnClick(func() { a.ask("trash", a.wp2bChosenIDs(), 0) })
			b.Children(func() {
				ui.Icon(icons.Get("trash-2")).Style(s.FontSize(13), s.TextColor(marginStyle.Mark), s.NoShrink(true))
				ui.Text(tr("移到回收站")).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(marginStyle.Mark), s.SingleLine(true))
			})
		})
	})
}

func (a *App) multiPreviewRow(id int64, items []store.Row) multiPreviewItem {
	if k, ok := a.kid[id]; ok {
		title := strings.TrimSpace(k.Title)
		meta := ""
		if k.Note {
			if title == "" {
				title = tr("笔记")
			}
			meta = tr("笔记")
		} else {
			title = a.attachmentDisplayName(title, k.File)
			if title == "" {
				title = tr("附件")
			}
			meta = attKind(k.ContentType)
		}
		return multiPreviewItem{id: id, title: title, meta: meta}
	}
	if i, ok := a.index[id]; ok && i >= 0 && i < len(items) {
		it := items[i]
		title := strings.TrimSpace(it.Title)
		if title == "" {
			title = tr("(无标题)")
		}
		who := strings.TrimSpace(a.who[it.ID])
		if who == "" {
			who = strings.TrimSpace(it.Creators)
		}
		year := strings.TrimSpace(displayDate(it.Date))
		var meta string
		switch {
		case who != "" && year != "":
			meta = who + " · " + year
		case who != "":
			meta = who
		case year != "":
			meta = year
		default:
			meta = typeName(it.Type)
		}
		return multiPreviewItem{id: id, title: title, meta: meta}
	}
	return multiPreviewItem{id: id, title: tr("(无标题)")}
}
