package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/vocab"
)

const vocabReviewAll = -1

type vocabAdd struct {
	Term        string
	Lemma       string
	Context     string
	Translation string
	Key         string
	Pos         string
	PosLabel    string
	LibraryID   int
}

type vocabState struct {
	win     *mygo.Window
	loaded  bool
	entries []vocab.Entry
	items   []store.VocabItem
	itemIDs []int64

	review []vocab.Entry
	editID int64
	delIDs []int64

	once sync.Once
	view *vocabSignals
}

type vocabSignals struct {
	rev           *ui.Signal[int]
	query         *ui.Signal[string]
	itemChoice    *ui.Signal[string]
	masteryChoice *ui.Signal[string]
	picked        *ui.Signal[map[int64]bool]
	msg           *ui.Signal[string]
	tab           *ui.Signal[int]
	reviewRound   *ui.Signal[int]
	reviewI       *ui.Signal[int]
	done          *ui.Signal[int]
	back          *ui.Signal[bool]
	editing       *ui.Signal[bool]
	editText      *ui.Signal[string]
	delAsk        *ui.Signal[bool]
}

func (a *App) vocabSig() *vocabSignals {
	a.vocab.once.Do(func() {
		a.vocab.view = &vocabSignals{
			rev:           ui.NewSignal(0),
			query:         ui.NewSignal(""),
			itemChoice:    ui.NewSignal(""),
			masteryChoice: ui.NewSignal(tr("全部")),
			picked:        ui.NewSignalFunc[map[int64]bool](map[int64]bool{}, nil),
			msg:           ui.NewSignal(""),
			tab:           ui.NewSignal(0),
			reviewRound:   ui.NewSignal(0),
			reviewI:       ui.NewSignal(0),
			done:          ui.NewSignal(0),
			back:          ui.NewSignal(false),
			editing:       ui.NewSignal(false),
			editText:      ui.NewSignal(""),
			delAsk:        ui.NewSignal(false),
		}
	})
	return a.vocab.view
}

func (a *App) vocabMasteryChoiceIndex() int {
	switch a.vocabSig().masteryChoice.Peek() {
	case "新词":
		return vocab.MasteryNew
	case "学习中":
		return vocab.MasteryLearning
	case "已掌握":
		return vocab.MasteryKnown
	}
	return -1
}

func (a *App) vocabItemChoiceID() int64 {
	for i, name := range a.vocabItemNames() {
		if name == a.vocabSig().itemChoice.Peek() {
			if i < len(a.vocab.itemIDs) {
				return a.vocab.itemIDs[i]
			}
		}
	}
	return 0
}

func (a *App) vocabItemNames() []string {
	out := []string{tr("全部条目")}
	for _, it := range a.vocab.items {
		name := strings.TrimSpace(it.Title)
		if name == "" {
			name = tr("没有标题的条目")
		}
		out = append(out, trf("%s（%d）", name, it.Count))
	}
	return out
}

func (a *App) vocabReload() {
	if a.st == nil {
		return
	}
	g := a.vocabSig()
	list, err := a.st.VocabList(store.VocabFilter{
		Query:   g.query.Peek(),
		Item:    a.vocabItemChoiceID(),
		Mastery: a.vocabMasteryChoiceIndex(),
	})
	if err != nil {
		g.msg.Set(err.Error())
		return
	}
	items, err := a.st.VocabItems()
	if err != nil {
		g.msg.Set(err.Error())
		return
	}
	a.vocab.entries = list
	a.vocab.items = items
	a.vocab.itemIDs = a.vocab.itemIDs[:0]
	a.vocab.itemIDs = append(a.vocab.itemIDs, 0)
	for _, it := range items {
		a.vocab.itemIDs = append(a.vocab.itemIDs, it.ID)
	}
	a.vocab.loaded = true
	live := map[int64]bool{}
	for _, e := range list {
		if g.picked.Peek()[e.ID] {
			live[e.ID] = true
		}
	}
	g.picked.Set(live)
	if cur := g.itemChoice.Peek(); cur == "" || cur == "全部条目" || cur == tr("全部条目") {
		g.itemChoice.Set(tr("全部条目"))
	}
	bumpRev(g.rev)
}

func (a *App) vocabPickedIDs() []int64 {
	picked := a.vocabSig().picked.Peek()
	out := make([]int64, 0, len(picked))
	for _, e := range a.vocab.entries {
		if picked[e.ID] {
			out = append(out, e.ID)
		}
	}
	return out
}

func (a *App) vocabPick(id int64, on bool) {
	g := a.vocabSig()
	next := maps.Clone(g.picked.Peek())
	if on {
		next[id] = true
	} else {
		delete(next, id)
	}
	g.picked.Set(next)
}

func (a *App) openVocab() {
	if a.vocab.win != nil {
		a.vocab.win.Focus()
		return
	}
	a.vocabReload()
	a.vocab.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("生词本"),
		Width:     920,
		Height:    660,
		MinWidth:  680,
		MinHeight: 440,
		Content:   ui.View(a.vocabView),
	})
	a.vocab.win.OnClosed(func() { a.vocab.win = nil })
	a.vocab.win.Show()
	a.vocab.win.Focus()
}

func (a *App) vocabAddFromReader(v vocabAdd) error {
	term := strings.TrimSpace(v.Term)
	if term == "" {
		return errors.New(tr("没有选中的文字"))
	}
	if a.st == nil {
		return errors.New(tr("没有文库，存不了生词"))
	}
	existing, err := a.st.VocabHas(term, v.Key)
	if err != nil {
		return err
	}
	if existing {
		return errors.New(trf("「%s」已经在生词本里了", term))
	}
	now := time.Now()
	e := vocab.Entry{
		Term:          term,
		Lemma:         strings.TrimSpace(v.Lemma),
		Context:       strings.TrimSpace(v.Context),
		Translation:   strings.TrimSpace(v.Translation),
		Item:          a.vocabItemForAttachment(v.Key, v.LibraryID),
		AttachmentKey: v.Key,
		Pos:           v.Pos,
		PosLabel:      v.PosLabel,
		Added:         vocab.Stamp(now),
		Mastery:       vocab.MasteryNew,
		Step:          -1,
		Due:           vocab.Today(now),
	}
	if _, err := a.st.AddVocab(e); err != nil {
		return err
	}
	if a.vocab.win != nil {
		a.vocabReload()
	}
	return nil
}

func (a *App) vocabItemForAttachment(key string, libraryID int) int64 {
	if a.st == nil || key == "" {
		return 0
	}
	q := `SELECT i.id AS id, i.parent AS parent FROM items i WHERE i.key=? AND i.deleted=0`
	args := []any{key}
	if libraryID > 0 {
		q += ` AND i.library=?`
		args = append(args, libraryID)
	}
	r, err := a.st.Query(q, args...)
	if err != nil {
		return 0
	}
	if r.Next() {
		if p := r.Int("parent"); p > 0 {
			return p
		}
		return r.Int("id")
	}
	return 0
}

func (a *App) vocabAddStatus(err error) string {
	if err != nil {
		return err.Error()
	}
	return tr("已加入生词本")
}

func vocabSourceLine(e vocab.Entry) string {
	parts := make([]string, 0, 3)
	if e.ItemTitle != "" {
		parts = append(parts, e.ItemTitle)
	}
	if e.PosLabel != "" {
		parts = append(parts, e.PosLabel)
	}
	if len(e.Added) >= 10 {
		parts = append(parts, trf("加入于 %s", e.Added[:10]))
	}
	return strings.Join(parts, " · ")
}

func (a *App) vocabCount() int {
	a.vocabSig().rev.Get()
	return len(a.vocab.entries)
}

func (a *App) vocabView() {
	a.useTheme()
	a.langScope(func() {
		g := a.vocabSig()
		muted := s.TextColor(s.Palette.TextMuted)
		none := func() bool { return a.vocabCount() == 0 }
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(spaceInset), s.Gap(spacePair)).Children(func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("生词本")).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Text(func() string { return trf("共 %d 条", a.vocabCount()) }).Style(s.FontSize(11), muted)
				ui.Spacer()
				ui.Button(tr("导出 CSV")).Disabled(none).OnClick(func() { a.vocabExport(true) })
				ui.Button(tr("导出 Anki TSV")).Disabled(none).OnClick(func() { a.vocabExport(false) })
			})
			ui.Segmented(g.tab, tr("生词列表"), tr("复习")).OnChange(func() {
				if g.tab.Peek() == 1 {
					a.vocabStartReview()
				}
			}).Style(s.FontSize(12))
			ui.Show(func() bool { return g.tab.Get() == 1 }, a.vocabReviewPane, a.vocabListPane)
			ui.Show(func() bool { return g.msg.Get() != "" }, func() {
				ui.Text(g.msg).Style(s.FontSize(11), muted)
			})
		})
		a.vocabDialogs()
	})
}

func (a *App) vocabListPane() {
	g := a.vocabSig()
	if cur := g.itemChoice.Peek(); cur == "全部条目" || cur == i18n.CatalogFor(i18n.EnUS).T("全部条目") {
		if want := tr("全部条目"); cur != want {
			g.itemChoice.Set(want)
		}
	}
	switch g.masteryChoice.Peek() {
	case "全部", i18n.CatalogFor(i18n.EnUS).T("全部"):
		if want := tr("全部"); g.masteryChoice.Peek() != want {
			g.masteryChoice.Set(want)
		}
	case "新词", i18n.CatalogFor(i18n.EnUS).T("新词"):
		if want := tr("新词"); g.masteryChoice.Peek() != want {
			g.masteryChoice.Set(want)
		}
	case "学习中", i18n.CatalogFor(i18n.EnUS).T("学习中"):
		if want := tr("学习中"); g.masteryChoice.Peek() != want {
			g.masteryChoice.Set(want)
		}
	case "已掌握", i18n.CatalogFor(i18n.EnUS).T("已掌握"):
		if want := tr("已掌握"); g.masteryChoice.Peek() != want {
			g.masteryChoice.Set(want)
		}
	}
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.TextInput(g.query).Placeholder(tr("搜词、上下文或译文")).OnChange(a.vocabReload).Label(tr("搜索生词")).Style(s.Width(200))
		marginSelect(g.itemChoice, func() []string {
			g.rev.Get()
			return a.vocabItemNames()
		}).OnChange(a.vocabReload).Label(tr("按条目筛选")).Style(s.Width(200))
		marginSelect(g.masteryChoice, []string{tr("全部"), tr("新词"), tr("学习中"), tr("已掌握")}).OnChange(a.vocabReload).Label(tr("按掌握程度筛选")).Style(s.Width(110))
		ui.Button(tr("全选")).OnClick(func() {
			all := map[int64]bool{}
			for _, e := range a.vocab.entries {
				all[e.ID] = true
			}
			g.picked.Set(all)
		})
		ui.Button(tr("清除选择")).OnClick(func() { g.picked.Set(map[int64]bool{}) })
	})
	picked := func() int {
		g.rev.Get()
		g.picked.Get()
		return len(a.vocabPickedIDs())
	}
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return trf("选中 %d 条，批量设为：", picked()) }).Style(s.FontSize(11), muted)
		for i, name := range vocab.MasteryNames() {
			ui.Button(trf("设为%s", tr(name))).Disabled(func() bool { return picked() == 0 }).
				OnClick(func() { a.vocabSetMastery(a.vocabPickedIDs(), i) })
		}
	})
	ui.Show(func() bool { return a.vocabCount() == 0 }, func() {
		ui.Text(tr("还没有生词。在阅读器里选中文字，点「加入生词本」。")).Style(s.FontSize(12), muted)
	}, func() {
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(spaceTight)).Children(func() {
			ui.For(func() []vocab.Entry {
				g.rev.Get()
				return a.vocab.entries
			}, func(e vocab.Entry) int64 { return e.ID }, a.vocabRow)
		})
	})
}

func (a *App) vocabRow(e vocab.Entry) {
	g := a.vocabSig()
	id := e.ID
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Row().Style(s.Gap(spaceGroup), s.Padding(spaceGroup, spaceGroup), s.Align(s.Center), s.Radius(6), s.NoShrink(true),
		hoverFade(s.Background(s.Palette.SurfaceHover))).Children(func() {
		checked := ui.NewSignal(g.picked.Peek()[id])
		ui.Watch(func() bool { return g.picked.Get()[id] }, func(on, _ bool) { checked.Set(on) })
		ui.Checkbox(checked, "").Label(trf("选「%s」", e.Term)).OnChange(func() { a.vocabPick(id, checked.Peek()) })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(e.Term).Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true))
				ui.Badge(tr(vocab.MasteryName(e.Mastery))).Style(s.FontSize(10))
				if e.Lemma != "" {
					ui.Text(trf("原形 %s", e.Lemma)).Style(s.FontSize(10), muted)
				}
				if e.Translation != "" {
					ui.Text(e.Translation).Style(s.FontSize(11.5), s.SingleLine(true))
				}
			})
			if line := vocabSourceLine(e); line != "" {
				ui.Text(line).Style(s.FontSize(10.5), muted, s.SingleLine(true))
			}
			if e.Context != "" {
				ui.Text(e.Context).Style(s.FontSize(10.5), muted, s.SingleLine(true))
			}
		})
		if e.AttachmentKey != "" {
			ui.Button(tr("跳到原文")).OnClick(func() { a.vocabJump(e) }).Label(trf("跳到「%s」的原文", e.Term)).Style(s.FontSize(11))
		}
		ui.Button(tr("编辑")).OnClick(func() {
			a.vocab.editID = id
			g.editText.Set(e.Translation)
			g.editing.Set(true)
		}).Label(trf("编辑「%s」的译文", e.Term)).Style(s.FontSize(11))
		ui.Button(tr("删除")).OnClick(func() {
			a.vocab.delIDs = []int64{id}
			g.delAsk.Set(true)
		}).Label(trf("删除「%s」", e.Term)).Style(s.FontSize(11))
	})
	ui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(s.Palette.Border))
}

func (a *App) vocabSetMastery(ids []int64, mastery int) {
	if len(ids) == 0 {
		return
	}
	g := a.vocabSig()
	if err := a.st.VocabSetMastery(ids, mastery, time.Now()); err != nil {
		g.msg.Set(err.Error())
		return
	}
	g.msg.Set(trf("已把 %d 条改成%s", len(ids), tr(vocab.MasteryName(mastery))))
	g.picked.Set(map[int64]bool{})
	a.vocabReload()
}

func (a *App) vocabDelete(ids []int64) {
	g := a.vocabSig()
	if err := a.st.VocabDelete(ids); err != nil {
		g.msg.Set(err.Error())
		return
	}
	g.msg.Set(trf("已删除 %d 条", len(ids)))
	a.vocabReload()
}

func (a *App) vocabDialogs() {
	g := a.vocabSig()
	marginModal(g.editing, func() {
		ui.Column().Style(s.Width(420), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("编辑译文")).Style(s.FontSize(14), s.FontWeight(s.Bold))
			ui.Text(a.vocabEditTerm()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			ui.TextInput(g.editText).OnSubmit(a.vocabSaveEdit).AutoFocus().Label(tr("译文"))
			ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(func() { g.editing.Set(false) })
				ui.PrimaryButton(tr("保存译文")).OnClick(a.vocabSaveEdit)
			})
		})
	})
	marginAlertWith(g.delAsk, func() string { return tr("删除生词") },
		func() string { return trf("确定要删除选中的 %d 条生词吗？", len(a.vocab.delIDs)) },
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("删掉"), Destructive: true, OnClick: func() { a.vocabDelete(a.vocab.delIDs) }})
}

func (a *App) vocabEditTerm() string {
	for _, e := range a.vocab.entries {
		if e.ID == a.vocab.editID {
			return e.Term
		}
	}
	return ""
}

func (a *App) vocabSaveEdit() {
	g := a.vocabSig()
	if err := a.st.VocabSetTranslation(a.vocab.editID, g.editText.Peek()); err != nil {
		g.msg.Set(err.Error())
		return
	}
	g.editing.Set(false)
	g.msg.Set(tr("译文已保存"))
	a.vocabReload()
}

func (a *App) vocabExport(csvFormat bool) {
	list := append([]vocab.Entry(nil), a.vocab.entries...)
	if len(list) == 0 {
		return
	}
	name, filter, title := tr("生词本.csv"), "CSV", tr("导出 CSV 文件（*.csv）")
	if !csvFormat {
		name, filter, title = tr("生词本-anki.tsv"), "TSV", tr("导出 Anki 用的 TSV 文件（*.tsv）")
	}
	a.bg(func() {
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       title,
			DefaultPath: name,
			Filters:     []mygo.FileFilter{{Name: filter, Extensions: []string{strings.ToLower(filter)}}},
		})
		if err != nil || path == "" {
			return
		}
		var data []byte
		if csvFormat {
			data = vocab.CSV(list)
		} else {
			data = vocab.TSV(list)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			a.onUI(func() { a.vocabSig().msg.Set(trf("导出失败：%s", err.Error())) })
			return
		}
		a.onUI(func() { a.vocabSig().msg.Set(trf("已导出到 %s", filepath.Base(path))) })
	})
}

func vocabPosPage(pos string) int {
	var page int
	if _, err := fmt.Sscanf(strings.TrimSpace(pos), "page:%d", &page); err != nil {
		return -1
	}
	return page
}

func vocabPosChapter(pos string) int {
	var ch int
	if _, err := fmt.Sscanf(strings.TrimSpace(pos), "chapter:%d", &ch); err != nil {
		return -1
	}
	return ch
}

func (a *App) vocabJump(e vocab.Entry) {
	if a.st == nil {
		return
	}
	att := a.vocabAttachmentID(e)
	if att == 0 {
		a.vocabSig().msg.Set(tr("找不到原文附件，可能已经被删掉了"))
		return
	}
	a.openTab(att)
	owner, tab := a.findAttachmentTab(att)
	if tab == nil {
		return
	}
	if tab.r != nil {
		if page := vocabPosPage(e.Pos); page >= 0 {
			tab.r.jumpToRecorded(page)
		}
	} else if tab.flow != nil {
		if ch := vocabPosChapter(e.Pos); ch >= 0 && ch < tab.flow.chapterCount() {
			tab.flow.setChapter(ch, "")
		}
	}
	if owner != nil {
		owner.focusMainWindow()
	} else if a.win != nil {
		a.win.Focus()
	}
	a.vocabSig().msg.Set(trf("已跳到「%s」的位置", e.Term))
}

func (a *App) vocabAttachmentID(e vocab.Entry) int64 {
	if e.AttachmentKey != "" {
		r, err := a.st.Query(`SELECT id FROM items WHERE key=? AND type='attachment' AND deleted=0`, e.AttachmentKey)
		if err == nil && r.Next() {
			return r.Int("id")
		}
	}
	if e.Item > 0 {
		r, err := a.st.Query(`SELECT i.id AS id FROM items i JOIN attachments a ON a.item=i.id
			WHERE i.parent=? AND i.type='attachment' AND i.deleted=0 ORDER BY (a.content_type='application/pdf') DESC, i.id LIMIT 1`, e.Item)
		if err == nil && r.Next() {
			return r.Int("id")
		}
	}
	return 0
}

func (a *App) vocabToolbarButton(_ *ui.Theme) {
	ui.Show(func() bool {
		a.sig().prefsRev.Get()
		return a.vocabOn()
	}, func() {
		hovered := ui.NewSignal(false)
		ui.ButtonBase().Style(s.Padding(spaceTight, spaceTight), s.Radius(5), hoverFade(s.Background(s.Palette.SurfaceHover))).
			Label(tr("生词本")).Tooltip(tr("生词本")).OnHover(hovered.Set).OnClick(a.openVocab).Children(func() {
			icons.Animated("book", icons.AnimOptions{
				Size:    16,
				Hovered: hovered.Get,
				ColorFunc: func() s.Color {
					if hovered.Get() {
						return s.Palette.Text
					}
					return s.Palette.TextMuted
				},
			})
		})
	})
}
