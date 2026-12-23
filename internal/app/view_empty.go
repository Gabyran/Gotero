package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

type emptyKind int

const (
	emptyFirstRun emptyKind = iota
	emptyLibraryEmpty
	emptyFiltered
	emptyCollection
	emptyTrash
	emptyDuplicates
	emptyUnfiled
)

var (
	emptyWrapLook = s.Of(
		s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill),
		s.Padding(spaceZone, spaceSection, spaceSection, spaceSection),
		s.Align(s.Center), s.Justify(s.Center),
	)
	emptyCardLook = s.Of(
		s.MaxWidth(420),
		s.Align(s.Center),
		s.Gap(spaceGroup),
	)
	emptyBadgeLook = s.Of(
		s.Width(44), s.Height(44), s.Radius(12),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(marginStyle.Fill),
		s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
		s.NoShrink(true),
	)
	emptyTitleLook = s.Of(
		s.Font(settingsTitleFont), s.FontSize(17), s.FontWeight(600), s.LineHeight(1.3),
		s.TextColor(s.Palette.Text), s.TextAlign(s.Center),
	)
	emptySubLook = s.Of(
		s.FontSize(12.5), s.LineHeight(1.5),
		s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center),
		s.MaxWidth(380),
	)
	emptyHintLook = s.Of(
		s.FontSize(11.5), s.LineHeight(1.4),
		s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center),
		s.Margin(spaceTight, 0, 0, 0),
	)
)

func (a *App) hasActiveTableFilter(cur scope, q string) bool {
	return q != "" || len(a.srch.tags) > 0 || cur.kind == "search" || cur.kind == "tag" || a.ess.filter != 0
}

func (a *App) resolveEmptyKind(cur scope, q string) emptyKind {
	if a.hasActiveTableFilter(cur, q) {
		return emptyFiltered
	}
	switch {
	case cur.kind == "coll":
		return emptyCollection
	case cur.kind == "lib" && cur.id == store.CollTrash:
		return emptyTrash
	case cur.kind == "lib" && cur.id == store.CollDuplicates:
		return emptyDuplicates
	case cur.kind == "lib" && cur.id == store.CollUnfiled:
		return emptyUnfiled
	case cur.kind == "lib" && cur.id == store.CollAll && a.mig.totalItems == 0:
		return emptyFirstRun
	default:
		return emptyLibraryEmpty
	}
}

func (a *App) emptyFilterSubtitle(cur scope, q string) string {
	var parts []string
	if q != "" {
		parts = append(parts, trf("关键词“%s”", truncate(q, 24)))
	}
	if n := len(a.srch.tags); n > 0 {
		parts = append(parts, trf("已选 %d 个标签", n))
	}
	if cur.kind == "search" && cur.name != "" {
		parts = append(parts, trf("保存的搜索“%s”", truncate(cur.name, 24)))
	}
	if cur.kind == "tag" && cur.name != "" {
		parts = append(parts, trf("标签“%s”", truncate(cur.name, 24)))
	}
	if a.ess.filter != 0 {
		parts = append(parts, tr("评级筛选"))
	}
	if len(parts) == 0 {
		return tr("当前筛选条件下没有找到匹配的条目。")
	}
	return trf("当前筛选无匹配结果（%s）", strings.Join(parts, " · "))
}

func (a *App) openLookupFromEmpty() {
	d := &a.look
	ls := d.sig()
	d.msgTitle, d.msg = "", ""
	ls.msgTitle.Set("")
	ls.msg.Set("")
	d.open = true
	ls.open.Set(true)
}

func (a *App) clearAllFilters() {
	cur := a.sig().cur.Peek()
	hasQuickOrTag := strings.TrimSpace(a.srch.text) != "" || len(a.srch.tags) > 0 || a.ess.filter != 0
	a.clearFilter()
	a.ess.filter = 0
	if (cur.kind == "search" || cur.kind == "tag") && !hasQuickOrTag {
		a.sig().nav.Set("lib")
		a.navRow = 0
		a.selectScope("lib", store.CollAll, tr(libName))
	} else {
		a.runFilter()
	}
	bumpRev(a.srch.tp.sig().rev)
}

func (a *App) tableEmptyState() {
	sg := a.sig()
	tps := a.srch.tp.sig()
	sv := a.sv()

	ui.Show(func() bool { return len(sg.items.Get()) == 0 }, func() {
		ui.DynamicOn(func() emptyKind {
			sg.items.Get()
			cur := sg.cur.Get()
			q := strings.TrimSpace(sv.text.Get())
			tps.rev.Get()
			return a.resolveEmptyKind(cur, q)
		}, func(kind emptyKind) {
			ui.Column().Style(emptyWrapLook).Children(func() {
				a.renderEmptyState(kind)
			})
		})
	})
}

func emptyBadge(icon string, tint s.Color) {
	hovered := ui.NewSignal(false)
	ui.Row().Style(emptyBadgeLook).OnHover(hovered.Set).Children(func() {
		icons.Hero(icon, icons.HeroOptions{
			Size:    26,
			Color:   tint,
			Hovered: hovered.Get,
		})
	})
}

func (a *App) renderEmptyState(kind emptyKind) {
	sg := a.sig()
	tps := a.srch.tp.sig()
	sv := a.sv()

	ui.Column().Style(emptyCardLook).Children(func() {
		switch kind {
		case emptyFirstRun:
			emptyBadge("library-big", s.Color{})
			ui.Text(tr("开始建立你的文献库")).Style(emptyTitleLook)
			ui.Text(tr("从 Zotero 完整迁移，或按 DOI / ISBN 添加第一篇文献。")).Style(emptySubLook)
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Justify(s.Center), s.Margin(spaceTight, 0, 0, 0)).Children(func() {
				ui.PrimaryButton(tr("从 Zotero 迁移…")).Key("empty-migrate").OnClick(a.openMigration)
				ui.Button(tr("按标识符添加")).Key("empty-lookup").OnClick(a.openLookupFromEmpty)
				ui.Button(tr("新建条目")).Key("empty-new-item").OnClick(func() { a.newItem("journalArticle") })
			})
			ui.Text(tr("也可以直接把 PDF、EPUB 或 .bib 文件拖进这里")).Style(emptyHintLook)

		case emptyFiltered:
			emptyBadge("search", s.Color{})
			ui.Text(tr("没有匹配的条目")).Style(emptyTitleLook)
			ui.Text(func() string {
				cur := sg.cur.Get()
				q := strings.TrimSpace(sv.text.Get())
				tps.rev.Get()
				return a.emptyFilterSubtitle(cur, q)
			}).Style(emptySubLook)
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Justify(s.Center), s.Margin(spaceTight, 0, 0, 0)).Children(func() {
				ui.PrimaryButton(tr("清除全部筛选")).Key("empty-clear-filters").OnClick(a.clearAllFilters)
				ui.Button(tr("打开高级搜索…")).Key("empty-adv-search").OnClick(func() { a.openAdvanced("") })
			})

		case emptyCollection:
			emptyBadge("folder", s.Color{})
			ui.Text(tr("该分类还没有条目")).Style(emptyTitleLook)
			ui.Text(tr("可以从「我的文库」拖拽条目到此分类，或直接拖入 PDF 文件。")).Style(emptySubLook)
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Justify(s.Center), s.Margin(spaceTight, 0, 0, 0)).Children(func() {
				ui.Button(tr("按标识符添加")).Key("empty-lookup").OnClick(a.openLookupFromEmpty)
				ui.Button(tr("新建条目")).Key("empty-new-item").OnClick(func() { a.newItem("journalArticle") })
			})

		case emptyTrash:
			emptyBadge("trash-2", s.Color{})
			ui.Text(tr("回收站为空")).Style(emptyTitleLook)
			ui.Text(tr("移入回收站的条目会暂时保留在这里，可随时还原。")).Style(emptySubLook)

		case emptyDuplicates:
			emptyBadge("check", s.LightDark(marginLight.OK, s.Hex("#3d8b5a")))
			ui.Text(tr("没有重复条目")).Style(emptyTitleLook)
			ui.Text(tr("当前文库中未发现重复文献。")).Style(emptySubLook)

		case emptyUnfiled:
			emptyBadge("inbox", s.Color{})
			ui.Text(tr("没有未分类条目")).Style(emptyTitleLook)
			ui.Text(tr("所有条目都已归入分类。")).Style(emptySubLook)

		default:
			emptyBadge("library-big", s.Color{})
			ui.Text(tr("文库暂无条目")).Style(emptyTitleLook)
			ui.Text(tr("按标识符添加或新建第一篇文献，或检查回收站中的条目。")).Style(emptySubLook)
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Justify(s.Center), s.Margin(spaceTight, 0, 0, 0)).Children(func() {
				ui.Button(tr("按标识符添加")).OnClick(a.openLookupFromEmpty)
				ui.Button(tr("新建条目")).OnClick(func() { a.newItem("journalArticle") })
			})
		}
	})
}
