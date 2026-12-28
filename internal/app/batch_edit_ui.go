package app

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/store"
)

const batchLabelWidth = 88

var batchEditFieldKeys = []string{
	"publicationTitle",
	"conferenceName",
	"proceedingsTitle",
	"language",
	"publisher",
	"place",
	"series",
	"archive",
	"rights",
	"extra",
	"date",
	"title",
	"shortTitle",
	"volume",
	"issue",
	"pages",
	"abstractNote",
	"journalAbbreviation",
	"callNumber",
	"libraryCatalog",
	"archiveLocation",
	"url",
	"DOI",
	"ISSN",
	"ISBN",
	"citationKey",
}

var batchEditModes = []store.BatchEditMode{
	store.BatchModeSet,
	store.BatchModeFindReplace,
	store.BatchModePrefix,
	store.BatchModeSuffix,
	store.BatchModeClear,
}

type batchEditPreview struct {
	diffs []store.BatchEditDiff
	err   string
}

type batchEditState struct {
	mu            sync.Mutex
	win           *mygo.Window
	open          bool
	ids           []int64
	field         string
	lastUndo      store.BatchUndoSnapshot
	hasUndo       bool
	fieldLabelSig *ui.Signal[string]
	modeIdxSig    *ui.Signal[int]
	findSig       *ui.Signal[string]
	replaceSig    *ui.Signal[string]
	regexSig      *ui.Signal[bool]
	caseSig       *ui.Signal[bool]
	canUndoSig    *ui.Signal[bool]
	statusSig     *ui.Signal[string]
	countSig      *ui.Signal[int]
	revSig        *ui.Signal[int]
}

var (
	batchEditMu  sync.Mutex
	batchEditMap = map[*App]*batchEditState{}
)

func batchEditText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func batchEditFieldOption(key string) string {
	return fmt.Sprintf("%s (%s)", fieldName(key), key)
}

func batchEditFieldOptions() []string {
	opts := make([]string, len(batchEditFieldKeys))
	for i, k := range batchEditFieldKeys {
		opts[i] = batchEditFieldOption(k)
	}
	return opts
}

func batchEditFieldKeyFromOption(opt string) string {
	for _, k := range batchEditFieldKeys {
		if batchEditFieldOption(k) == opt {
			return k
		}
	}
	if i := strings.LastIndex(opt, "("); i >= 0 && strings.HasSuffix(opt, ")") {
		cand := strings.TrimSpace(opt[i+1 : len(opt)-1])
		if slices.Contains(batchEditFieldKeys, cand) {
			return cand
		}
	}
	return strings.TrimSpace(opt)
}

func batchEditStateOf(a *App) *batchEditState {
	batchEditMu.Lock()
	defer batchEditMu.Unlock()
	st := batchEditMap[a]
	if st == nil {
		defaultField := batchEditFieldKeys[0]
		st = &batchEditState{
			field:         defaultField,
			fieldLabelSig: ui.NewSignal(batchEditFieldOption(defaultField)),
			modeIdxSig:    ui.NewSignal(0),
			findSig:       ui.NewSignal(""),
			replaceSig:    ui.NewSignal(""),
			regexSig:      ui.NewSignal(false),
			caseSig:       ui.NewSignal(false),
			canUndoSig:    ui.NewSignal(false),
			statusSig:     ui.NewSignal(""),
			countSig:      ui.NewSignal(0),
			revSig:        ui.NewSignal(0),
		}
		batchEditMap[a] = st
	}
	return st
}

func (st *batchEditState) currentIDs() []int64 {
	st.mu.Lock()
	defer st.mu.Unlock()
	return slices.Clone(st.ids)
}

func (a *App) openBatchEdit(ids []int64) {
	if a == nil {
		return
	}
	if a.inTrash() {
		a.setStatus(batchEditText("回收站中的条目不可批量编辑", "Items in trash cannot be batch edited"))
		return
	}
	picked := a.wp2bRegularIDs(a.wp2bTopIDs(ids))
	if len(picked) == 0 {
		picked = a.wp2bRegularIDs(ids)
	}
	if len(picked) == 0 {
		a.setStatus(batchEditText("请先选择至少一条条目", "Select at least one item first"))
		return
	}

	st := batchEditStateOf(a)
	defaultField := batchEditFieldKeys[0]
	st.mu.Lock()
	st.open = true
	st.ids = slices.Clone(picked)
	st.field = defaultField
	win := st.win
	st.mu.Unlock()

	st.fieldLabelSig.Set(batchEditFieldOption(defaultField))
	st.modeIdxSig.Set(0)
	st.findSig.Set("")
	st.replaceSig.Set("")
	st.regexSig.Set(false)
	st.caseSig.Set(false)
	st.statusSig.Set("")
	st.countSig.Set(len(picked))
	bumpRev(st.revSig)

	if win != nil {
		win.Show()
		win.Focus()
		return
	}
	if a.win == nil {
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     batchEditText("批量编辑字段", "Batch Edit Fields"),
		Width:     820,
		Height:    620,
		MinWidth:  640,
		MinHeight: 480,
		Parent:    a.win,
		Modal:     true,
		Content:   ui.View(a.batchEditView),
	})
	st.mu.Lock()
	st.win = w
	st.mu.Unlock()
	w.OnClosed(func() {
		st.mu.Lock()
		if st.win == w {
			st.win = nil
		}
		st.open = false
		st.mu.Unlock()
	})
	w.Show()
	w.Focus()
}

func (a *App) closeBatchEdit() {
	if a == nil {
		return
	}
	st := batchEditStateOf(a)
	st.mu.Lock()
	st.open = false
	win := st.win
	st.mu.Unlock()
	if win != nil {
		win.Close()
	}
}

func (a *App) currentBatchEditSpec() store.BatchEditSpec {
	st := batchEditStateOf(a)
	modeIdx := st.modeIdxSig.Get()
	if modeIdx < 0 || modeIdx >= len(batchEditModes) {
		modeIdx = 0
	}
	fieldKey := batchEditFieldKeyFromOption(st.fieldLabelSig.Get())
	return store.BatchEditSpec{
		ItemIDs:       st.currentIDs(),
		Field:         fieldKey,
		Mode:          batchEditModes[modeIdx],
		Find:          st.findSig.Get(),
		Replace:       st.replaceSig.Get(),
		UseRegex:      st.regexSig.Get(),
		CaseSensitive: st.caseSig.Get(),
	}
}

func (a *App) peekBatchEditSpec() store.BatchEditSpec {
	st := batchEditStateOf(a)
	modeIdx := st.modeIdxSig.Peek()
	if modeIdx < 0 || modeIdx >= len(batchEditModes) {
		modeIdx = 0
	}
	fieldKey := batchEditFieldKeyFromOption(st.fieldLabelSig.Peek())
	return store.BatchEditSpec{
		ItemIDs:       st.currentIDs(),
		Field:         fieldKey,
		Mode:          batchEditModes[modeIdx],
		Find:          st.findSig.Peek(),
		Replace:       st.replaceSig.Peek(),
		UseRegex:      st.regexSig.Peek(),
		CaseSensitive: st.caseSig.Peek(),
	}
}

func (a *App) applyBatchEdit() {
	if a == nil || a.st == nil {
		return
	}
	st := batchEditStateOf(a)
	spec := a.peekBatchEditSpec()
	snap, err := a.st.ApplyBatchEdit(spec)
	if err != nil {
		st.statusSig.Set(err.Error())
		return
	}
	if len(snap.Entries) == 0 {
		st.statusSig.Set(batchEditText("没有需要更改的条目", "No items changed"))
		return
	}
	st.mu.Lock()
	st.lastUndo = snap
	st.hasUndo = true
	st.mu.Unlock()
	st.canUndoSig.Set(true)
	msg := batchEditText(
		fmt.Sprintf("已更新 %d 个条目", len(snap.Entries)),
		fmt.Sprintf("Updated %d items", len(snap.Entries)),
	)
	st.statusSig.Set(msg)
	a.setStatus(msg)
	a.wp2bRefreshLibrary(snap.Entries[0].ItemID)
	bumpRev(st.revSig)
}

func (a *App) undoLastBatchEdit() {
	if a == nil || a.st == nil {
		return
	}
	st := batchEditStateOf(a)
	st.mu.Lock()
	hasUndo := st.hasUndo
	snap := st.lastUndo
	st.mu.Unlock()
	if !hasUndo {
		return
	}
	if err := a.st.UndoBatchEdit(snap); err != nil {
		st.statusSig.Set(err.Error())
		return
	}
	st.mu.Lock()
	st.lastUndo = store.BatchUndoSnapshot{}
	st.hasUndo = false
	st.mu.Unlock()
	st.canUndoSig.Set(false)
	msg := batchEditText("已撤销上次批量编辑", "Undid last batch edit")
	st.statusSig.Set(msg)
	a.setStatus(msg)
	keep := int64(0)
	if len(snap.Entries) > 0 {
		keep = snap.Entries[0].ItemID
	}
	a.wp2bRefreshLibrary(keep)
	bumpRev(st.revSig)
}

func (a *App) batchEditView() {
	a.useTheme()
	st := batchEditStateOf(a)
	a.langScope(func() {
		ui.Watch(st.fieldLabelSig.Get, func(v, _ string) {
			st.mu.Lock()
			st.field = batchEditFieldKeyFromOption(v)
			st.mu.Unlock()
		})

		previewMemo := ui.NewMemoFunc(func() batchEditPreview {
			st.revSig.Get()
			spec := a.currentBatchEditSpec()
			if a.st == nil || len(spec.ItemIDs) == 0 {
				return batchEditPreview{}
			}
			diffs, err := a.st.PreviewBatchEdit(spec)
			if err != nil {
				return batchEditPreview{err: err.Error()}
			}
			return batchEditPreview{diffs: diffs}
		}, nil)

		diffsMemo := ui.NewMemoFunc(func() []store.BatchEditDiff {
			return previewMemo.Get().diffs
		}, nil)

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceEdge), s.Align(s.Center), s.Gap(spaceGroup),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
				ui.Text(batchEditText("批量编辑字段", "Batch Edit Fields")).
					Style(s.Font(settingsTitleFont), s.FontSize(17), s.FontWeight(600), s.TextColor(s.Palette.Text), s.Grow(1))
				ui.Box().Style(s.Padding(spaceHair, spaceGroup), s.Radius(999), s.Background(marginStyle.AccentSoft)).Children(func() {
					ui.Text(func() string {
						n := st.countSig.Get()
						return batchEditText(fmt.Sprintf("已选 %d 个条目", n), fmt.Sprintf("%d items selected", n))
					}).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.Accent))
				})
			})

			ui.Column().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceEdge), s.Gap(spacePair), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
					ui.Text(batchEditText("目标字段", "Target Field")).
						Style(s.Width(batchLabelWidth), s.FontSize(12.5), s.FontWeight(500), s.TextColor(s.Palette.Text), s.NoShrink(true))
					marginSelect(st.fieldLabelSig, batchEditFieldOptions).
						Label(batchEditText("目标字段", "Target Field")).
						Style(s.Grow(1))
				})

				ui.Show(func() bool {
					return batchEditFieldKeyFromOption(st.fieldLabelSig.Get()) == "citationKey"
				}, func() {
					ui.Text(batchEditText(
						"注意：修改引用键可能影响已有文档中的引用关联",
						"Warning: changing citation keys may affect existing document citations",
					)).Style(s.FontSize(11.5), s.TextColor(marginStyle.Mark))
				})

				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
					ui.Text(batchEditText("操作模式", "Operation")).
						Style(s.Width(batchLabelWidth), s.FontSize(12.5), s.FontWeight(500), s.TextColor(s.Palette.Text), s.NoShrink(true))
					ui.Segmented(
						st.modeIdxSig,
						batchEditText("设为固定值", "Set Value"),
						batchEditText("查找并替换", "Find & Replace"),
						batchEditText("追加前缀", "Add Prefix"),
						batchEditText("追加后缀", "Add Suffix"),
						batchEditText("清空字段", "Clear"),
					).Label(batchEditText("操作模式", "Operation"))
				})

				ui.DynamicOn(st.modeIdxSig.Get, func(modeIdx int) {
					if modeIdx < 0 || modeIdx >= len(batchEditModes) {
						modeIdx = 0
					}
					mode := batchEditModes[modeIdx]
					switch mode {
					case store.BatchModeFindReplace:
						ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
								ui.Text(batchEditText("查找", "Find")).
									Style(s.Width(batchLabelWidth), s.FontSize(12.5), s.TextColor(s.Palette.Text), s.NoShrink(true))
								ui.TextInput(st.findSig).
									Placeholder(batchEditText("查找文本或正则表达式", "Find text or regular expression")).
									Label(batchEditText("查找", "Find")).
									Style(s.Grow(1))
							})
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
								ui.Text(batchEditText("替换为", "Replace with")).
									Style(s.Width(batchLabelWidth), s.FontSize(12.5), s.TextColor(s.Palette.Text), s.NoShrink(true))
								ui.TextInput(st.replaceSig).
									Placeholder(batchEditText("替换为（留空则删除匹配内容）", "Replace with (leave empty to remove match)")).
									Label(batchEditText("替换为", "Replace with")).
									Style(s.Grow(1))
							})
							ui.Row().Style(s.Padding(0, 0, 0, batchLabelWidth+spaceGroup), s.Gap(spaceInset), s.Align(s.Center)).Children(func() {
								ui.Checkbox(st.regexSig, batchEditText("正则表达式", "Regular Expression"))
								ui.Checkbox(st.caseSig, batchEditText("区分大小写", "Case Sensitive"))
							})
						})
					case store.BatchModeSet, store.BatchModePrefix, store.BatchModeSuffix:
						lbl := batchEditText("新值", "Value")
						ph := batchEditText("输入要统一设置的值", "Enter value to set")
						if mode == store.BatchModePrefix {
							lbl = batchEditText("前缀内容", "Prefix")
							ph = batchEditText("输入要追加到开头的文本", "Enter prefix text")
						} else if mode == store.BatchModeSuffix {
							lbl = batchEditText("后缀内容", "Suffix")
							ph = batchEditText("输入要追加到末尾的文本", "Enter suffix text")
						}
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
							ui.Text(lbl).
								Style(s.Width(batchLabelWidth), s.FontSize(12.5), s.TextColor(s.Palette.Text), s.NoShrink(true))
							ui.TextInput(st.replaceSig).Placeholder(ph).Label(lbl).Style(s.Grow(1))
						})
					case store.BatchModeClear:
						ui.Box().Style(s.Padding(spaceTight, 0, 0, batchLabelWidth+spaceGroup)).Children(func() {
							ui.Text(batchEditText("将清空所选条目中的该字段内容", "This will clear the selected field on affected items")).
								Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
					}
				})
			})

			ui.Divider()

			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(spacePair, spaceEdge), s.Gap(spaceGroup)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(batchEditText("变更预览", "Preview")).
						Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.Palette.Text))
					ui.Show(func() bool { return previewMemo.Get().err != "" }, func() {
						ui.Text(func() string { return previewMemo.Get().err }).
							Style(s.FontSize(12), s.TextColor(marginStyle.Mark))
					}, func() {
						ui.Text(func() string {
							n := len(previewMemo.Get().diffs)
							return batchEditText(
								fmt.Sprintf("预计影响 %d 个条目", n),
								fmt.Sprintf("%d items will be modified", n),
							)
						}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
				})

				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
						ui.Show(func() bool {
							p := previewMemo.Get()
							return p.err == "" && len(p.diffs) == 0
						}, func() {
							ui.Text(batchEditText("当前没有会发生变化的参数或条目", "No items will be modified")).
								Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(spaceGroup, 0))
						})
						ui.For(diffsMemo, func(d store.BatchEditDiff) int64 { return d.ItemID }, func(d store.BatchEditDiff) {
							itemID := d.ItemID
							findDiff := func() (store.BatchEditDiff, bool) {
								for _, cur := range previewMemo.Get().diffs {
									if cur.ItemID == itemID {
										return cur, true
									}
								}
								return store.BatchEditDiff{}, false
							}
							ui.Column().Key(fmt.Sprintf("bediff:%d", itemID)).
								Style(s.Width(s.Fill), s.Padding(spaceGroup, spacePair), s.Gap(spaceTight), s.Radius(7),
									s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(marginStyle.Separator)).
								Children(func() {
									ui.Text(func() string {
										if cur, ok := findDiff(); ok && strings.TrimSpace(cur.Title) != "" {
											return cur.Title
										}
										return fmt.Sprintf("#%d", itemID)
									}).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
									ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
										ui.Text(func() string {
											if cur, ok := findDiff(); ok && cur.Before != "" {
												return cur.Before
											}
											return batchEditText("(空)", "(empty)")
										}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Shrink(1), s.MinWidth(0))
										ui.Text("→").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
										ui.Text(func() string {
											if cur, ok := findDiff(); ok && cur.After != "" {
												return cur.After
											}
											return batchEditText("(空)", "(empty)")
										}).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.Accent), s.Shrink(1), s.MinWidth(0))
									})
								})
						})
					})
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Padding(spacePair, spaceEdge), s.Gap(spaceGroup), s.Align(s.Center),
				s.Background(marginStyle.Margin), s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
				ui.Text(st.statusSig).
					Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.SingleLine(true))
				ui.Button(batchEditText("撤销上次批量编辑", "Undo Last Batch Edit")).
					Disabled(func() bool { return !st.canUndoSig.Get() }).
					OnClick(a.undoLastBatchEdit)
				ui.Button(batchEditText("关闭", "Close")).
					OnClick(a.closeBatchEdit)
				ui.Button(batchEditText("应用更改", "Apply Changes")).
					Style(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)).
					Disabled(func() bool {
						p := previewMemo.Get()
						return p.err != "" || len(p.diffs) == 0
					}).
					OnClick(a.applyBatchEdit)
			})
		})
	})
}
