package app

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/icons"
	"gotero/internal/plugin"
	"gotero/internal/store"
	gsync "gotero/internal/sync"
	"gotero/internal/translate"
	"gotero/model"
)

var (
	wp2bTestLib     = gsync.Library{Type: gsync.UserLibrary, ID: 1}
	wp2bExpandedMu  sync.Mutex
	wp2bExpandedMap = map[*App]map[int64]*ui.Signal[bool]{}
)

func wp2bParentOpenSig(a *App, id int64) *ui.Signal[bool] {
	wp2bExpandedMu.Lock()
	defer wp2bExpandedMu.Unlock()
	m := wp2bExpandedMap[a]
	if m == nil {
		m = map[int64]*ui.Signal[bool]{}
		wp2bExpandedMap[a] = m
	}
	sig := m[id]
	if sig == nil {
		sig = ui.NewSignal(false)
		m[id] = sig
	}
	return sig
}

func wp2bExpandParent(a *App, id int64) {
	wp2bParentOpenSig(a, id).Set(true)
	a.expandItem(id)
}

type wp2bFakeTranslator struct {
	mu       sync.Mutex
	found    map[string][]translate.Item
	lookups  []string
	imported []translate.Item
}

func (f *wp2bFakeTranslator) Import(ctx context.Context, input []byte, opts translate.ImportOptions) (*translate.ImportResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &translate.ImportResult{Items: slices.Clone(f.imported)}, nil
}

func (f *wp2bFakeTranslator) Web(ctx context.Context, targetURL, docHTML string) (*translate.ImportResult, error) {
	return &translate.ImportResult{}, nil
}

func (f *wp2bFakeTranslator) Lookup(ctx context.Context, identifier string) (*translate.LookupResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lookups = append(f.lookups, identifier)
	if items, ok := f.found[identifier]; ok {
		return &translate.LookupResult{Items: slices.Clone(items)}, nil
	}
	return &translate.LookupResult{}, nil
}

func (f *wp2bFakeTranslator) Export(ctx context.Context, items []translate.Item, opts translate.ExportOptions) (*translate.ExportResult, error) {
	return &translate.ExportResult{}, nil
}

func wp2bWaitBG(a *App) {
	a.imp.wg.Wait()
	if f := reflect.ValueOf(&a.imp.wg).Elem().FieldByName("WaitGroup"); f.IsValid() && f.CanAddr() {
		if wg, ok := f.Addr().Interface().(*sync.WaitGroup); ok {
			wg.Wait()
		}
	}
	drainV1UI(a)
}

func wp2bSettle(a *App, tt *ui.Tester, frames int) {
	if a != nil {
		wp2bWaitBG(a)
	}
	if tt != nil {
		for range max(1, frames) {
			tt.Frame()
		}
	}
}

func wp2bWriteShot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func wp2bInitApp(a *App) {
	a.load()
	if len(sectionIcons) == 0 {
		a.wp2bLoadChildren()
		a.wp2bLoadItemTags()
		a.loadTagPanel()
		a.srch.showAuto = a.st.Pref("tagSelector.showAutomatic", "true") == "true"
		a.srch.allTags = a.st.Pref("tagSelector.displayAllTags", "false") == "true"
		items := a.sig().items.Peek()
		a.index = make(map[int64]int, len(items))
		for i, r := range items {
			a.index[r.ID] = i
		}
		a.tagPanelRefresh()
	}
}

func wp2bFreshApp(t *testing.T) (*App, *wp2bFakeTranslator) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	fake := &wp2bFakeTranslator{found: map[string][]translate.Item{}}
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.imp.translator = func(context.Context) (translate.Translator, func(), error) {
		return fake, func() {}, nil
	}
	a.imp.reveal = func(string) {}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return nil, nil }
	wp2bInitApp(a)
	return a, fake
}

func wp2bAddBook(t *testing.T, a *App, title, last, date string) connector.Item {
	t.Helper()
	var creators []connector.Creator
	if last != "" {
		creators = []connector.Creator{{CreatorType: "author", LastName: last}}
	}
	extra := map[string]any{}
	if date != "" {
		extra["date"] = date
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book",
		Title:    title,
		Creators: creators,
		Extra:    extra,
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.wp2bRefreshLibrary(0)
	return saved[0]
}

func wp2bItemID(t *testing.T, st *store.Store, key string) int64 {
	t.Helper()
	r, err := st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil || !r.Next() {
		t.Fatalf("item %q: %v", key, err)
	}
	return r.Int("id")
}

func wp2bShownTitles(a *App) []string {
	rows := a.sig().items.Peek()
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Title
	}
	slices.Sort(out)
	return out
}

func wp2bSearchApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "gotero.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(typ gsync.ObjectType, key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, wp2bTestLib, typ, &gsync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	tag := func(names ...string) []any {
		var out []any
		for _, n := range names {
			out = append(out, map[string]any{"tag": n})
		}
		return out
	}
	author := func(first, last string) []any {
		return []any{map[string]any{"creatorType": "author", "firstName": first, "lastName": last}}
	}
	put(gsync.TypeCollection, "COLLPOES", map[string]any{"name": "Poesía"})
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	put(gsync.TypeItem, "ITEMAAAA", map[string]any{"itemType": "book", "dateAdded": now, "title": "Geografía de la niebla", "date": "1992",
		"creators": author("Tomás", "Elguera"), "tags": tag("poesía", "/done"), "collections": []any{"COLLPOES"}})
	put(gsync.TypeItem, "ATTAAAAA", map[string]any{"itemType": "attachment", "parentItem": "ITEMAAAA", "title": "Full Text PDF",
		"linkMode": "imported_file", "contentType": "application/pdf", "filename": "a.pdf"})
	put(gsync.TypeItem, "NOTEAAAA", map[string]any{"itemType": "note", "parentItem": "ITEMAAAA", "note": "<p>Sobre la nieve</p>"})
	put(gsync.TypeItem, "NOTEAAA2", map[string]any{"itemType": "note", "parentItem": "ITEMAAAA", "note": "<p>Otra nota</p>"})
	put(gsync.TypeItem, "ITEMBBBB", map[string]any{"itemType": "journalArticle", "dateAdded": now, "title": "La sombra del relojero", "date": "1914",
		"creators": author("Miguel de", "Ondarre"), "tags": tag("novela", "/reading")})
	put(gsync.TypeItem, "ITEMCCCC", map[string]any{"itemType": "book", "dateAdded": now, "title": "La casa de los espejos", "date": "1963",
		"creators": author("Bruno", "Queralt"), "collections": []any{"COLLPOES"},
		"tags": append(tag("novela", "poesía"), map[string]any{"tag": "importado", "type": 1})})
	if err := st.SetTagColors([]store.TagColor{{Name: "/done", Color: "#6d9b7e"}, {Name: "/reading", Color: "#c8963a"}}); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.layout.tags = true
	wp2bInitApp(a)
	return a, path
}

func wp2bHarnessItemMenu(a *App, m *ui.Menu, id int64) {
	if len(sectionIcons) > 0 && len(condDefs()) > 0 {
		a.itemMenu(m, id)
		return
	}
	ids := a.wp2bTargetIDs(id)
	single := len(ids) <= 1
	top := a.wp2bTopIDs(ids)
	regular := a.wp2bIsRegular(id)
	cur := a.sig().cur.Peek()

	p := &itemMenuPlan{}
	p.blockIf(func() bool { return single && len(a.viewableAttachments(id)) > 0 }, "查看附件", func(b *itemMenuBuild) {
		a.viewAttachmentMenu(b, id, single)
	})
	if single && !a.inMyLibrary() {
		p.item("在文库中显示", func(it *ui.MenuItem) {
			it.OnClick(func() { a.showInLibraryResolved(id) })
		})
	}
	if single {
		onlineURL := a.wp2bOnlineURLFor(id)
		if onlineURL == "" {
			if k, ok := a.kid[id]; ok && !k.Note {
				if lib, key, err := a.st.ItemLibrary(id); err == nil {
					if item, err := a.st.Item(context.Background(), lib, key); err == nil && item.Data.LinkMode == "linked_url" {
						onlineURL = strings.TrimSpace(item.Data.URL)
					}
				}
			}
		}
		p.item("在线查看", func(it *ui.MenuItem) {
			it.Disabled(onlineURL == "").OnClick(func() { a.openExternalURL(onlineURL) })
		})
	}
	p.sep()
	if single && regular {
		p.item("添加笔记", func(it *ui.MenuItem) {
			it.OnClick(func() { a.addChildNoteTo(id) })
		})
		p.sub("添加附件", func(sm *ui.Menu) {
			a.attachMenuItems(sm, id, regular)
		})
	}
	if len(top) > 0 {
		p.sub("添加到分类", func(sm *ui.Menu) {
			a.addToCollMenu(sm, top)
		})
		if cur.kind == "coll" {
			lbl := "从分类中移除条目…"
			if len(top) > 1 {
				lbl = "从分类中移除多个条目…"
			}
			p.item(lbl, func(it *ui.MenuItem) {
				it.OnClick(func() {
					_ = a.st.RemoveFromCollection(cur.id, top)
					a.wp2bRefreshLibrary(0)
				})
			})
		}
	}
	if a.canChangeParent(ids) {
		p.item("改变上级条目…", func(it *ui.MenuItem) {
			it.OnClick(func() { a.openChangeParent(ids) })
		})
	}
	if single && regular {
		switch a.typeOf(id) {
		case "book":
			p.item("创建图书章节", func(it *ui.MenuItem) {
				it.OnClick(func() {
					coll := int64(0)
					if cur.kind == "coll" {
						coll = cur.id
					}
					if newID, err := a.st.DuplicateAndConvert(id, coll); err == nil {
						a.wp2bRefreshLibrary(newID)
					}
				})
			})
		case "bookSection":
			p.item("从章节创建图书", func(it *ui.MenuItem) {
				it.OnClick(func() {
					coll := int64(0)
					if cur.kind == "coll" {
						coll = cur.id
					}
					if newID, err := a.st.DuplicateAndConvert(id, coll); err == nil {
						a.wp2bRefreshLibrary(newID)
					}
				})
			})
		}
		p.item("创建条目副本", func(it *ui.MenuItem) {
			it.OnClick(func() {
				coll := int64(0)
				if cur.kind == "coll" {
					coll = cur.id
				}
				if newID, err := a.st.DuplicateItem(id, coll); err == nil {
					a.wp2bRefreshLibrary(newID)
				}
			})
		})
	}
	if len(top) >= 2 {
		p.item("合并条目…", func(it *ui.MenuItem) {
			it.OnClick(func() { a.mergeItems(top) })
		})
		p.item("关联条目", func(it *ui.MenuItem) {
			it.OnClick(func() { a.relateItems(top) })
		})
	}
	p.sep()
	if len(top) > 0 {
		p.item("复制引文", func(it *ui.MenuItem) {
			it.OnClick(func() { a.quickCopy(true) })
		})
		p.item("复制参考文献", func(it *ui.MenuItem) {
			it.OnClick(func() { a.quickCopy(false) })
		})
	}
	p.container("导出", "导出条目…", func(sub *itemMenuPlan) {
		if label, show, ok := a.exportMenuItem(top); show {
			sub.item(label, func(it *ui.MenuItem) {
				it.Disabled(!ok).OnClick(func() {
					a.imp.exp = &exportDialog{ids: slices.Clone(top), name: "导出的条目"}
				})
			})
		}
		if a.exportMDVisible(ids) {
			sub.item("导出批注为 Markdown…", func(it *ui.MenuItem) {
				it.OnClick(func() { a.exportMDAnnotations(ids) })
			})
		}
		if len(top) > 0 {
			sub.item("用所选条目创建参考文献表…", func(it *ui.MenuItem) {
				it.OnClick(func() {})
			})
		}
	})
	if len(top) > 0 {
		p.item("生成条目报告…", func(it *ui.MenuItem) {
			it.OnClick(func() { a.generateItemReport(top) })
		})
	}
	if a.attachmentsIndexable(ids) {
		p.sep()
		p.item("重建条目索引", func(it *ui.MenuItem) {
			it.OnClick(func() { a.reindexAttachments(ids) })
		})
	}
	p.flush(a, m, a.menuCfg())
}

func wp2bHarnessView(a *App) {
	a.useTheme()
	a.langScope(func() {
		if len(sectionIcons) > 0 && len(condDefs()) > 0 && parseAIMarkdown("x") != nil {
			a.layout.collections = true
			a.layout.item = true
			a.layout.tags = true
			a.view()
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			// Toolbar
			ui.Row().Style(s.Height(36), s.NoShrink(true), s.Padding(0, 12), s.Gap(8), s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
				tool := func(icon, tip string, col s.Color) ui.Element {
					b := ui.ButtonBase().Style(s.Width(28), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center)).
						Label(tip).Tooltip(tip)
					b.Children(func() { ui.Icon(icons.Get(icon)).Style(s.FontSize(14), s.TextColor(col)) })
					return b
				}
				a.lookupButton(tool)
				tool("paperclip", "添加附件", s.Palette.TextMuted).PopoverMenuButton(a.attachMenu)
				tool("map", "定位", s.Palette.TextMuted).PopoverMenuButton(a.locateMenu)
				ui.Spacer()
				ui.Text(a.sig().status).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})

			// 3-pane body
			ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
				// Left sidebar: collections + tagSelector
				ui.Column().Style(s.Width(210), s.NoShrink(true), s.Height(s.Fill),
					s.BorderWidth(0, 1, 0, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
					ui.ScrollView().Style(s.Grow(1), s.Padding(6)).Children(func() {
						ui.Column().Style(s.Gap(2)).Children(func() {
							ui.ButtonBase().Style(s.Padding(4, 8), s.Radius(5)).Label(libName).
								OnClick(func() { a.selectScope("lib", store.CollAll, libName); a.wp2bRunFilter() }).
								Children(func() { ui.Text(libName).Style(s.FontSize(12.5)) })
							ui.For(a.sig().colls, func(col store.Collection) int64 { return col.ID }, func(col store.Collection) {
								ui.ButtonBase().Style(s.Padding(4, 8), s.Radius(5)).Label(col.Name).
									OnClick(func() { a.selectScope("coll", col.ID, col.Name); a.wp2bRunFilter() }).
									Children(func() { ui.Text(col.Name).Style(s.FontSize(12.5)) })
							})
							ui.ButtonBase().Style(s.Padding(4, 8), s.Radius(5)).Label(trashName).
								OnClick(func() { a.selectScope("lib", store.CollTrash, trashName); a.wp2bRunFilter() }).
								Children(func() { ui.Text(trashName).Style(s.FontSize(12.5)) })
						})
					})
					a.tagSelector()
				})

				// Middle item list
				ui.ScrollView().Style(s.Width(360), s.NoShrink(true), s.Height(s.Fill), s.Padding(6),
					s.BorderWidth(0, 1, 0, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
					ui.Column().Style(s.Gap(2)).Children(func() {
						ui.For(a.sig().items, func(r store.Row) int64 { return r.ID }, func(r store.Row) {
							title := r.Title
							if title == "" {
								title = "(无标题)"
							}
							c := ui.Current()
							row := ui.ButtonBase().Key(fmt.Sprintf("hrow:%d", r.ID)).
								Style(s.Padding(4, 8), s.Radius(5)).
								Label(title).
								OnClick(func() {
									mods := c.Modifiers()
									set := a.wp2bChosenSet(true)
									if mods&ui.Shift != 0 && a.sig().selID.Peek() != 0 {
										items := a.sig().items.Peek()
										i0 := a.index[a.sig().selID.Peek()]
										i1 := a.index[r.ID]
										if i0 > i1 {
											i0, i1 = i1, i0
										}
										set.Clear()
										for k := i0; k <= i1 && k < len(items); k++ {
											set.Add(items[k].ID)
										}
									} else {
										set.Clear()
										set.Add(r.ID)
										a.wp2bChoose(r.ID)
									}
								}).
								PopoverMenu(func(m *ui.Menu) { wp2bHarnessItemMenu(a, m, r.ID) })
							row.Children(func() {
								ui.Text(title).Style(s.FontSize(12.5), s.SingleLine(true))
							})
							openKids := wp2bParentOpenSig(a, r.ID)
							ui.Show(openKids, func() {
								for _, kidID := range a.kids[r.ID] {
									kid := a.kid[kidID]
									kTitle := strings.TrimSpace(kid.Title)
									if kTitle == "" {
										if kid.Note {
											kTitle = "笔记"
										} else {
											kTitle = attKind(kid.ContentType)
										}
									}
									kidID := kidID
									ui.ButtonBase().Key(fmt.Sprintf("hkid:%d", kidID)).
										Style(s.Padding(3, 8, 3, 22), s.Radius(5)).
										Label(kTitle).
										OnClick(func() {
											set := a.wp2bChosenSet(true)
											set.Clear()
											set.Add(kidID)
											a.focusKid = kidID
											a.sig().selID.Set(kidID)
										}).
										PopoverMenu(func(m *ui.Menu) { wp2bHarnessItemMenu(a, m, kidID) }).
										Children(func() {
											ui.Text(kTitle).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
										})
								}
							})
						})
					})
				})

				// Right detail pane
				ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill)).Children(a.detailPane)
			})
		})
		a.libDialogs()
		a.changeParentDialog()
		a.tagselDialogs()
		a.exportMDToast()
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyB, a.quickTagOpen)
		for n := 0; n < 9; n++ {
			idx := n
			ui.Shortcut(0, ui.Key1+ui.Key(idx), func() {
				if idx >= len(a.srch.colors) {
					return
				}
				ids := a.wp2bChosenIDs()
				if len(ids) == 0 {
					return
				}
				tag := a.srch.colors[idx].Name
				if _, err := a.st.ToggleTag(ids, tag); err == nil {
					a.tagselAfterWrite()
				}
			})
		}
	})
}

type wp2bLibFixture struct {
	t    *testing.T
	dir  string
	a    *App
	tt   *ui.Tester
	coll map[string]int64
	item map[string]int64
}

func newWP2BLibFixture(t *testing.T) *wp2bLibFixture {
	t.Helper()
	ui.TakeTurn(t)
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 10)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(typ gsync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := st.PutObject(ctx, wp2bTestLib, typ, &gsync.Object{Key: key, Version: 3, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put(gsync.TypeCollection, "POESIA01", map[string]any{"name": "Poesía", "parentCollection": false})
	put(gsync.TypeCollection, "NOVELA01", map[string]any{"name": "Novela", "parentCollection": false})
	put(gsync.TypeCollection, "POSGUE01", map[string]any{"name": "Posguerra", "parentCollection": "POESIA01"})
	books := []struct{ key, title, last string }{
		{"ITEMAAAA", "Arco de la niebla", "Casal"},
		{"ITEMBBBB", "Bajo la niebla", "Berrío"},
		{"ITEMCCCC", "Cantos de la orilla", "Peñalba"},
		{"ITEMDDDD", "Discurso de la lluvia", "Elguera"},
	}
	for _, b := range books {
		data := map[string]any{"itemType": "book", "title": b.title, "date": "1966",
			"creators":    []any{map[string]any{"creatorType": "author", "lastName": b.last, "firstName": "X"}},
			"collections": []any{}, "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"}
		if b.key == "ITEMCCCC" {
			data["collections"] = []any{"POESIA01"}
		}
		put(gsync.TypeItem, b.key, data)
	}
	put(gsync.TypeItem, "NOTEAAAA", map[string]any{"itemType": "note", "parentItem": "ITEMAAAA", "note": "<p>Leído en 2020</p>"})
	put(gsync.TypeItem, "ATTAAAAA", map[string]any{"itemType": "attachment", "parentItem": "ITEMAAAA", "linkMode": "imported_file",
		"title": "Arco de la niebla.pdf", "contentType": "application/pdf", "filename": "arde.pdf"})
	_ = os.MkdirAll(filepath.Join(dir, "storage", "ATTAAAAA"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "storage", "ATTAAAAA", "arde.pdf"), []byte("%PDF-1.4"), 0o644)
	st.Close()
	f := &wp2bLibFixture{t: t, dir: dir}
	f.open()
	return f
}

func (f *wp2bLibFixture) open() {
	t := f.t
	t.Helper()
	st, err := store.Open(filepath.Join(f.dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: f.dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.imp.reveal = func(string) {}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return nil, nil }
	wp2bInitApp(a)
	f.a = a
	f.coll = map[string]int64{}
	if r, err := st.Query(`SELECT id, key FROM collections`); err == nil {
		for r.Next() {
			f.coll[r.Str("key")] = r.Int("id")
		}
	}
	f.item = map[string]int64{}
	if r, err := st.Query(`SELECT id, key FROM items`); err == nil {
		for r.Next() {
			f.item[r.Str("key")] = r.Int("id")
		}
	}
	tt := ui.NewTester(func() { wp2bHarnessView(a) }, 1240, 780)
	t.Cleanup(func() { assertTesterClean(t, tt) })
	tt.Frame()
	f.tt = tt
}

func (f *wp2bLibFixture) reopen() {
	f.t.Helper()
	assertTesterClean(f.t, f.tt)
	f.a.st.Close()
	f.open()
}

func (f *wp2bLibFixture) click(label string) {
	f.t.Helper()
	if err := f.tt.Click(label); err != nil {
		f.t.Fatalf("click %q: %v; texts=%v", label, err, f.tt.Texts())
	}
	f.tt.Frame()
}

func (f *wp2bLibFixture) clickWith(mods ui.Modifiers, label string) {
	f.t.Helper()
	r, ok := f.tt.Find(label)
	if !ok {
		f.t.Fatalf("no %q in %v", label, f.tt.Texts())
	}
	pt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	f.tt.Press(pt, mods)
	f.tt.Release(pt)
	f.tt.Frame()
}

func (f *wp2bLibFixture) rightClick(label string) {
	f.t.Helper()
	if err := f.tt.RightClick(label); err != nil {
		f.t.Fatalf("rightClick %q: %v; texts=%v", label, err, f.tt.Texts())
	}
	f.tt.Frame()
}

func (f *wp2bLibFixture) keys(ks ...ui.Key) {
	f.t.Helper()
	for _, k := range ks {
		f.tt.Key(0, k)
	}
	f.tt.Frame()
}

func (f *wp2bLibFixture) find(label string) ui.Rect {
	f.t.Helper()
	r, ok := f.tt.Find(label)
	if !ok {
		f.t.Fatalf("no %q in %v", label, f.tt.Texts())
	}
	return r
}

func (f *wp2bLibFixture) collItems(collKey string) []string {
	f.t.Helper()
	return f.query(`SELECT i.key AS v FROM collection_items ci JOIN collections c ON c.id=ci.coll JOIN items i ON i.id=ci.item WHERE c.key=? ORDER BY i.key`, collKey)
}

func (f *wp2bLibFixture) query(sql string, args ...any) []string {
	f.t.Helper()
	r, err := f.a.st.Query(sql, args...)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for r.Next() {
		out = append(out, r.Str("v"))
	}
	return out
}

func wp2bChoosePopover(tt *ui.Tester, labels ...string) error {
	for i, l := range labels {
		tt.Frame()
		if i < len(labels)-1 {
			openSubmenu(tt, l)
			continue
		}
		if err := tt.Click(l); err != nil {
			return err
		}
		tt.Frame()
	}
	return nil
}

func TestWP2BStubContractCompatibility(t *testing.T) {
	// Compile-time check that every symbol in the deleted v1_stub_wp2b.go keeps its exact signature.
	var (
		_ string = openURLResolversURL
		_ string = prefAutomaticTags
		_ string = prefItemMenuCfg
		_ string = prefOpenURLName
		_ string = prefOpenURLResolver
		_ string = prefQuickActions
		_ string = quickActionsNone
		_ int    = secInfo
		_ int    = secAbstract
		_ int    = secAttachments
		_ int    = secNotes
		_ int    = secTags
		_ int    = secAnnotations
		_ int    = secLibColl
		_ int    = secRelated
		_ int    = secBacklinks
	)
	var (
		_ []string      = itemMenuDefaults
		_ []quickAction = quickActionDefs
	)
	var (
		_ func(int) string                                                       = annKind
		_ func(int) string                                                       = annPlaceholder
		_ func(string) string                                                    = attKind
		_ func(string) string                                                    = attachmentBaseName
		_ func(string) string                                                    = attachmentViewLabel
		_ func(string) s.Color                                                   = colorOf
		_ func(string) string                                                    = fieldName
		_ func(*store.Detail, string) string                                     = fieldText
		_ func([]model.Field, string) string                                     = fieldValue
		_ func(*ui.Theme, *store.Detail, func(string), func(string))             = infoGrid
		_ func(string) string                                                    = previewKind
		_ func(string) string                                                    = roleName
		_ func(string, string, []string) []string                                = tagFilterNames
		_ func(string) string                                                    = titleField
		_ func(string) string                                                    = typeName
		_ func()                                                                 = zhLocale
		_ func(*App, *ui.Theme)                                                  = (*App).abstractSection
		_ func(*App, int64)                                                      = (*App).addChildNoteTo
		_ func(*App, *ui.Menu, []int64)                                          = (*App).addToCollMenu
		_ func(*App, *ui.Menu)                                                   = (*App).attachMenu
		_ func(*App, *ui.Menu, int64, bool)                                      = (*App).attachMenuItems
		_ func(*App, []int64) bool                                               = (*App).attachmentsIndexable
		_ func(*App) bool                                                        = (*App).automaticTags
		_ func(*App, string, string)                                             = (*App).beginEdit
		_ func(*App, []int64) bool                                               = (*App).canChangeParent
		_ func(*App) bool                                                        = (*App).canEdit
		_ func(*App, *store.Detail) bool                                         = (*App).canEditItem
		_ func(*App)                                                             = (*App).changeParentDialog
		_ func(*App, bool)                                                       = (*App).commitEdit
		_ func(*App, context.Context, []int64, bool) (*cite.Content, error)      = (*App).copyContent
		_ func(*App, context.Context, []int64) ([]map[string]any, error)         = (*App).copyItems
		_ func(*App, int64) *store.Detail                                        = (*App).currentDetail
		_ func(*App)                                                             = (*App).detailPane
		_ func(*App, *ui.Theme, string, string, valueOpts) ui.Element            = (*App).editableValue
		_ func(*App, []int64)                                                    = (*App).exportMDAnnotations
		_ func(*App)                                                             = (*App).exportMDToast
		_ func(*App, []int64) bool                                               = (*App).exportMDVisible
		_ func(*App, []int64) (string, bool, bool)                               = (*App).exportMenuItem
		_ func(*App, []int64)                                                    = (*App).generateItemReport
		_ func(*App) bool                                                        = (*App).inMyLibrary
		_ func(*App, *ui.Theme)                                                  = (*App).infoEdit
		_ func(*App, int64)                                                      = (*App).loadBacklinks
		_ func(*App)                                                             = (*App).loadTagPanel
		_ func(*App, *ui.Menu)                                                   = (*App).locateMenu
		_ func(*App, func(string, string, s.Color) ui.Element)                   = (*App).lookupButton
		_ func(*App) *itemMenuConfigState                                        = (*App).menuCfg
		_ func(*App, string) bool                                                = (*App).menuEntryHidden
		_ func(*App, int, int)                                                   = (*App).menuMoveEntry
		_ func(*App, []string)                                                   = (*App).menuNoteSeen
		_ func(*App) []string                                                    = (*App).menuRankedLabels
		_ func(*App, int64) []int64                                              = (*App).mergeGroupOf
		_ func(*App, []int64)                                                    = (*App).mergeItems
		_ func(*App, ...string)                                                  = (*App).noteTagUse
		_ func(*App, int64)                                                      = (*App).openBacklink
		_ func(*App, []int64)                                                    = (*App).openChangeParent
		_ func(*App, string)                                                     = (*App).openExternalURL
		_ func(*App, int64) bool                                                 = (*App).openLinkedURL
		_ func(*App, string, string, int) (*image.RGBA, int, []string, error)    = (*App).previewRender
		_ func(*App, *store.Detail) (int64, string)                              = (*App).previewTarget
		_ func(*App)                                                             = (*App).previewTick
		_ func(*App)                                                             = (*App).previewToggle
		_ func(*App, int64)                                                      = (*App).previewWant
		_ func(*App) []string                                                    = (*App).quickActionEnabled
		_ func(*App, string) bool                                                = (*App).quickActionOn
		_ func(*App, bool)                                                       = (*App).quickCopy
		_ func(*App)                                                             = (*App).quickTagOpen
		_ func(*App, int64)                                                      = (*App).refreshItem
		_ func(*App, []int64)                                                    = (*App).reindexAttachments
		_ func(*App, []int64)                                                    = (*App).relateItems
		_ func(*App)                                                             = (*App).resetItemMenu
		_ func(*App, int, string, int, func(), ...func(*ui.Theme, *bool))        = (*App).section
		_ func(*App, string, bool)                                               = (*App).setMenuItemHidden
		_ func(*App, int)                                                        = (*App).setPreviewMode
		_ func(*App, string, bool)                                               = (*App).setQuickAction
		_ func(*App)                                                             = (*App).settingsTags
		_ func(*App, int64)                                                      = (*App).showInLibraryResolved
		_ func(*App)                                                             = (*App).syncEdit
		_ func(*App, *ui.Theme, []string)                                        = (*App).tagChips
		_ func(*App)                                                             = (*App).tagClearDialog
		_ func(*App)                                                             = (*App).tagPanelRefresh
		_ func(*App, *ui.Theme)                                                  = (*App).tagSection
		_ func(*App)                                                             = (*App).tagSelector
		_ func(*App)                                                             = (*App).tagselDialogs
		_ func(*App, *ui.Theme, string, string, string, string, bool) ui.Element = (*App).tinyButton
		_ func(*App, []connector.ItemData, bool) []connector.ItemData            = (*App).translatedTags
		_ func(*App)                                                             = (*App).typeDialog
		_ func(*App, int64) string                                               = (*App).typeOf
		_ func(*App, *itemMenuBuild, int64, bool)                                = (*App).viewAttachmentMenu
		_ func(*App, int64) []viewAttachment                                     = (*App).viewableAttachments
		_ func(*App, cite.Content) error                                         = (*App).writeClipboard
		_ func(*itemMenuBuild, string) *ui.MenuItem                              = (*itemMenuBuild).Item
		_ func(*itemMenuBuild)                                                   = (*itemMenuBuild).Separator
		_ func(*itemMenuBuild, string, func(*ui.Menu)) *ui.MenuItem              = (*itemMenuBuild).Submenu
		_ func(*itemMenuPlan, string, func(*itemMenuBuild))                      = (*itemMenuPlan).block
		_ func(*itemMenuPlan, func() bool, string, func(*itemMenuBuild))         = (*itemMenuPlan).blockIf
		_ func(*itemMenuPlan, string, string, func(*itemMenuPlan))               = (*itemMenuPlan).container
		_ func(*itemMenuPlan, *App, *ui.Menu, *itemMenuConfigState)              = (*itemMenuPlan).flush
		_ func(*itemMenuPlan, string, func(*ui.MenuItem))                        = (*itemMenuPlan).item
		_ func(*itemMenuPlan)                                                    = (*itemMenuPlan).sep
		_ func(*itemMenuPlan, string, func(*ui.Menu))                            = (*itemMenuPlan).sub
	)
}
