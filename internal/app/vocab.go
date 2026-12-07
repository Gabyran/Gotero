//go:build mygo_v0_pending

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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

	query         string
	itemChoice    string
	masteryChoice string

	picked  map[int64]bool
	msg     string
	tab     int
	review  []vocab.Entry
	reviewI int
	back    bool
	done    int

	editing  bool
	editID   int64
	editText string
	delAsk   bool
	delIDs   []int64
}

func (a *App) vocabMasteryChoiceIndex() int {
	switch a.vocab.masteryChoice {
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
		if name == a.vocab.itemChoice {
			if i < len(a.vocab.itemIDs) {
				return a.vocab.itemIDs[i]
			}
		}
	}
	return 0
}

func (a *App) vocabItemNames() []string {
	out := []string{"全部条目"}
	for _, it := range a.vocab.items {
		name := strings.TrimSpace(it.Title)
		if name == "" {
			name = "没有标题的条目"
		}
		out = append(out, fmt.Sprintf("%s（%d）", name, it.Count))
	}
	return out
}

func (a *App) vocabReload() {
	if a.st == nil {
		return
	}
	list, err := a.st.VocabList(store.VocabFilter{
		Query:   a.vocab.query,
		Item:    a.vocabItemChoiceID(),
		Mastery: a.vocabMasteryChoiceIndex(),
	})
	if err != nil {
		a.vocab.msg = err.Error()
		return
	}
	items, err := a.st.VocabItems()
	if err != nil {
		a.vocab.msg = err.Error()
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
	if a.vocab.picked == nil {
		a.vocab.picked = map[int64]bool{}
	}
	live := map[int64]bool{}
	for _, e := range list {
		live[e.ID] = true
	}
	for id := range a.vocab.picked {
		if !live[id] {
			delete(a.vocab.picked, id)
		}
	}
	if a.vocab.itemChoice == "" {
		a.vocab.itemChoice = "全部条目"
	}
}

func (a *App) vocabPickedIDs() []int64 {
	out := make([]int64, 0, len(a.vocab.picked))
	for _, e := range a.vocab.entries {
		if a.vocab.picked[e.ID] {
			out = append(out, e.ID)
		}
	}
	return out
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

func (a *App) vocabInvalidate() {
	if w := a.vocab.win; w != nil {
		w.Update(func() {})
	}
}

func (a *App) vocabAddFromReader(v vocabAdd) error {
	term := strings.TrimSpace(v.Term)
	if term == "" {
		return fmt.Errorf("没有选中的文字")
	}
	if a.st == nil {
		return fmt.Errorf("没有文库，存不了生词")
	}
	existing, err := a.st.VocabHas(term, v.Key)
	if err != nil {
		return err
	}
	if existing {
		return fmt.Errorf("「%s」已经在生词本里了", term)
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
		a.vocabInvalidate()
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
	return "已加入生词本"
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
		parts = append(parts, "加入于 "+e.Added[:10])
	}
	return strings.Join(parts, " · ")
}

func (a *App) vocabView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Padding(16).Gap(10).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "生词本").FontSize(18).Bold()
			ui.Text(c, fmt.Sprintf("共 %d 条", len(a.vocab.entries))).FontSize(11).TextColor(t.TextMuted)
			ui.Spacer(c)
			if ui.Button(c, "导出 CSV").Disabled(len(a.vocab.entries) == 0).Clicked() {
				a.vocabExport(true)
			}
			if ui.Button(c, "导出 Anki TSV").Disabled(len(a.vocab.entries) == 0).Clicked() {
				a.vocabExport(false)
			}
		})
		if ui.Segmented(c, &a.vocab.tab, "生词列表", "复习").FontSize(12).Changed() {
			if a.vocab.tab == 1 {
				a.vocabStartReview()
			}
		}
		if a.vocab.tab == 1 {
			a.vocabReviewPane(c)
		} else {
			a.vocabListPane(c)
		}
		if a.vocab.msg != "" {
			ui.Text(c, a.vocab.msg).FontSize(11).TextColor(t.TextMuted)
		}
	})
	a.vocabDialogs(c)
}

func (a *App) vocabListPane(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if ui.TextInput(c, &a.vocab.query).Width(200).Label("搜索生词").Placeholder("搜词、上下文或译文").Changed() {
			a.vocabReload()
		}
		if marginSelect(c, &a.vocab.itemChoice, a.vocabItemNames()).Width(200).Label("按条目筛选").Changed() {
			a.vocabReload()
		}
		if marginSelect(c, &a.vocab.masteryChoice, []string{"全部", "新词", "学习中", "已掌握"}).Width(110).Label("按掌握程度筛选").Changed() {
			a.vocabReload()
		}
		if ui.Button(c, "全选").Clicked() {
			for _, e := range a.vocab.entries {
				a.vocab.picked[e.ID] = true
			}
		}
		if ui.Button(c, "清除选择").Clicked() {
			a.vocab.picked = map[int64]bool{}
		}
	})
	ids := a.vocabPickedIDs()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf("选中 %d 条，批量设为：", len(ids))).FontSize(11).TextColor(t.TextMuted)
		for i, name := range vocab.MasteryNames() {
			if ui.Button(c, "设为"+name).Disabled(len(ids) == 0).Clicked() {
				a.vocabSetMastery(ids, i)
			}
		}
	})
	if len(a.vocab.entries) == 0 {
		ui.Text(c, "还没有生词。在阅读器里选中文字，点「加入生词本」。").FontSize(12).TextColor(t.TextMuted)
		return
	}
	ui.Scroll(c).Grow(1).Gap(2).Children(func() {
		for _, e := range a.vocab.entries {
			a.vocabRow(c, e)
		}
	})
}

func (a *App) vocabRow(c *ui.Context, e vocab.Entry) {
	t := c.Theme()
	id := e.ID
	row := ui.Row(c).Gap(8).Padding(6, 8).AlignItems(ui.Center).Radius(6)
	hovered := row.Hovered()
	hoverFade(row, hovered)
	if hovered {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		picked := a.vocab.picked[id]
		if ui.Checkbox(c, &picked, "").Label("选「" + e.Term + "」").Changed() {
			if picked {
				a.vocab.picked[id] = true
			} else {
				delete(a.vocab.picked, id)
			}
		}
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, e.Term).FontSize(13).Bold().SingleLine()
				ui.Badge(c, vocab.MasteryName(e.Mastery)).FontSize(10)
				if e.Lemma != "" {
					ui.Text(c, "原形 "+e.Lemma).FontSize(10).TextColor(t.TextMuted)
				}
				if e.Translation != "" {
					ui.Text(c, e.Translation).FontSize(11.5).SingleLine()
				}
			})
			line := vocabSourceLine(e)
			if line != "" {
				ui.Text(c, line).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
			}
			if e.Context != "" {
				ui.Text(c, e.Context).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
			}
		})
		if e.AttachmentKey != "" {
			btn := ui.Button(c.Key(fmt.Sprintf("vocab-jump:%d", id)), "").Label("跳到「" + e.Term + "」的原文")
			btn.Children(func() { ui.Text(c, "跳到原文").FontSize(11) })
			if btn.Clicked() {
				a.vocabJump(e)
			}
		}
		eb := ui.Button(c.Key(fmt.Sprintf("vocab-edit:%d", id)), "").Label("编辑「" + e.Term + "」的译文")
		eb.Children(func() { ui.Text(c, "编辑").FontSize(11) })
		if eb.Clicked() {
			a.vocab.editing = true
			a.vocab.editID = id
			a.vocab.editText = e.Translation
		}
		db := ui.Button(c.Key(fmt.Sprintf("vocab-del:%d", id)), "").Label("删除「" + e.Term + "」")
		db.Children(func() { ui.Text(c, "删除").FontSize(11) })
		if db.Clicked() {
			a.vocab.delIDs = []int64{id}
			a.vocab.delAsk = true
		}
	})
	ui.Box(c).Height(1).Background(t.Border)
}

func (a *App) vocabSetMastery(ids []int64, mastery int) {
	if len(ids) == 0 {
		return
	}
	if err := a.st.VocabSetMastery(ids, mastery, time.Now()); err != nil {
		a.vocab.msg = err.Error()
		return
	}
	a.vocab.msg = fmt.Sprintf("已把 %d 条改成%s", len(ids), vocab.MasteryName(mastery))
	a.vocab.picked = map[int64]bool{}
	a.vocabReload()
	a.vocabInvalidate()
}

func (a *App) vocabDelete(ids []int64) {
	if err := a.st.VocabDelete(ids); err != nil {
		a.vocab.msg = err.Error()
		return
	}
	a.vocab.msg = fmt.Sprintf("已删除 %d 条", len(ids))
	a.vocabReload()
	a.vocabInvalidate()
}

func (a *App) vocabDialogs(c *ui.Context) {
	t := c.Theme()
	marginModal(c, &a.vocab.editing, func() {
		ui.Column(c).Width(420).Gap(10).Children(func() {
			ui.Text(c, "编辑译文").FontSize(14).Bold()
			ui.Text(c, a.vocabEditTerm()).FontSize(12).TextColor(t.TextMuted).SingleLine()
			if ui.TextInput(c, &a.vocab.editText).Label("译文").AutoFocus().Submitted() {
				a.vocabSaveEdit()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.vocab.editing = false
				}
				if ui.PrimaryButton(c, "保存译文").Clicked() {
					a.vocabSaveEdit()
				}
			})
		})
	})
	if marginAlert(c, &a.vocab.delAsk, "删除生词", fmt.Sprintf("确定要删除选中的 %d 条生词吗？", len(a.vocab.delIDs)), "取消", "删掉") == 1 {
		a.vocabDelete(a.vocab.delIDs)
	}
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
	if err := a.st.VocabSetTranslation(a.vocab.editID, a.vocab.editText); err != nil {
		a.vocab.msg = err.Error()
		return
	}
	a.vocab.editing = false
	a.vocab.msg = "译文已保存"
	a.vocabReload()
	a.vocabInvalidate()
}

func (a *App) vocabExport(csvFormat bool) {
	list := append([]vocab.Entry(nil), a.vocab.entries...)
	if len(list) == 0 {
		return
	}
	name, filter, label := "生词本.csv", "CSV", "CSV 文件（*.csv）"
	if !csvFormat {
		name, filter, label = "生词本-anki.tsv", "TSV", "Anki 用的 TSV 文件（*.tsv）"
	}
	a.bg(func() {
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       "导出" + label,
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
			a.onUI(func() { a.vocab.msg = "导出失败：" + err.Error() })
			return
		}
		a.onUI(func() { a.vocab.msg = "已导出到 " + filepath.Base(path) })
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
		a.vocab.msg = "找不到原文附件，可能已经被删掉了"
		return
	}
	a.openTab(att)
	tab := a.tabs().cur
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
	if a.win != nil {
		a.win.Focus()
	}
	a.vocab.msg = "已跳到「" + e.Term + "」的位置"
	a.vocabInvalidate()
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

func (a *App) vocabToolbarButton(c *ui.Context, t *ui.Theme) {
	if !a.vocabOn() {
		return
	}
	b := ui.ButtonBase(c.Key("lib:生词本")).Padding(3, 5).Radius(5).Label(tr("生词本")).Tooltip(tr("生词本"))
	hovered := b.Hovered()
	hoverFade(b, hovered)
	if hovered {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, icons.Get("book")).FontSize(16).TextColor(t.TextMuted)
	})
	if b.Clicked() {
		a.openVocab()
	}
}
