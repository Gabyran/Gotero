package app

import (
	"context"
	"image"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func wp3bSidebarHarness(r *nativeReader) func() {
	if wp3aActive() {
		return r.view
	}
	filterOpen := ui.NewSignal(false)
	sg := r.wp3bSigs()
	type groupRow struct {
		key string
		g   annotGroup
	}
	groupsMemo := ui.NewMemoFunc(func() []groupRow {
		sg.rev.Get()
		r.ensureGroups()
		r.pruneAnnotSel()
		var out []groupRow
		for _, g := range r.groups {
			if _, ok := r.annotationByKey(g.key); ok && r.groupMatches(g) {
				out = append(out, groupRow{key: g.key, g: g})
			}
		}
		return out
	}, nil)
	return func() {
		ui.Column().Style(s.Width(320), s.Height(s.Fill), s.Background(s.Palette.Surface)).
			OnShortcut(ui.Cmd, ui.KeyA, r.selectAllAnnots).
			Children(func() {
				ui.Row().Style(s.Padding(6, 10), s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Button("筛选批注").OnClick(func() {
						filterOpen.Set(!filterOpen.Peek())
					})
				})
				ui.Show(func() bool {
					sg.rev.Get()
					return filterOpen.Get() || r.annotFilterCriteriaActive()
				}, func() {
					ui.Divider()
					r.annotFilterBar()
				})
				ui.Divider()
				ui.ScrollView().Style(s.Grow(1)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.For(groupsMemo, func(row groupRow) string { return row.key }, func(row groupRow) {
							cardKey := row.key
							card := ui.Column().Key("annot-card-" + cardKey).Focusable().
								Label(tr("批注 ") + cardKey).
								Drag(annotDrag{key: cardKey}).
								OnClick(func() {
									if a, ok := r.annotationByKey(cardKey); ok {
										r.selectAnnotCard(a, ui.Current().Modifiers())
									}
								}).
								Style(
									s.Width(s.Fill), s.Padding(8, 12), s.Gap(6),
									s.Background(s.Palette.Surface),
								)
							card.PopoverMenu(func(m *ui.Menu) {
								if a, ok := r.annotationByKey(cardKey); ok {
									r.annotCardMenu(m, a)
								}
							})
							card.Children(func() {
								ui.Dynamic(func() {
									sg.rev.Get()
									a, ok := r.annotationByKey(cardKey)
									if !ok {
										return
									}
									g, ok := r.groupFor(cardKey)
									if !ok {
										g = annotGroup{key: a.Key, keys: []string{a.Key}, pageLabels: []string{a.PageLabel}}
									}
									text := r.groupText(g)
									selected := r.annotSel.has(a.Key) || a.Key == r.active
									ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
										ui.Text(tr(kindName(a.Type))).Style(s.FontSize(11.5))
										ui.Spacer()
										ui.Text(r.groupPageText(g)).Style(s.FontSize(11))
									})
									if r.annotMenu.textKey == a.Key {
										r.annotTextEditor()
									} else {
										switch {
										case text != "":
											ui.Text(wp3bClipText(text, 320)).Style(s.FontSize(12))
										case a.Type == nreader.TypeImage:
											r.imageThumbCard(a)
										}
									}
									if selected && r.wp3bEditable(a) {
										commentSig := ui.NewSignal(a.Comment)
										ui.TextInput(commentSig).Placeholder(tr("添加评论…")).
											OnSubmit(func() { r.setComment(a.Key, commentSig.Peek()) }).
											PopoverMenu(func(m *ui.Menu) { r.annotCardMenu(m, a) }).
											Label(tr("批注评论"))
										if r.opts.Notes != nil && !a.External {
											ui.Button(tr("加到笔记")).OnClick(func() {
												r.addToNote(a.Key)
											})
										}
									}
								})
							})
						})
					})
				})
				ui.Show(func() bool {
					sg.rev.Get()
					return r.status != ""
				}, func() {
					ui.Text(func() string {
						sg.rev.Get()
						return r.status
					}).Style(s.FontSize(11))
				})
				r.annotDeleteConfirm()
			})
	}
}

func annotAuthorReader(t *testing.T, annots []nreader.Annotation) (*nativeReader, *ui.Tester) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	mem := reader.NewMemoryAnnotations()
	r := demoReaderFor(t, st, "ATT00001", 4, mem)
	t.Cleanup(r.close)
	for _, a := range annots {
		rects := []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 112}}
		a.Page = 0
		a.PageLabel = "1"
		a.Rects = rects
		a.DateAdded = "2000-01-01T00:00:00Z"
		a.DateModified = "2000-01-01T00:00:00Z"
		a.SortIndex = nreader.SortIndex(0, 0, rects)
		if err := mem.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
			t.Fatal(err)
		}
	}
	r.loadAnnotations()
	r.sideOpen = true
	r.sideTab = 2
	tt := newV1Tester(t, wp3bSidebarHarness(r), 1400, 900)
	wp3bSettle(tt, 6)
	return r, tt
}

func twoAuthorAnnots() []nreader.Annotation {
	hl := func(key, author, color string, tags ...string) nreader.Annotation {
		return nreader.Annotation{Key: key, Type: nreader.TypeHighlight, Text: key, Color: color, AuthorName: author, Tags: tags}
	}
	return []nreader.Annotation{
		hl("HLT00001", "nuria", "#ffd400", "poesía"),
		hl("HLT00002", "Gabi", "#ff6666", "novela"),
		hl("HLT00003", "nuria", "#ffd400", "novela"),
		hl("HLT00004", "Gabi", "#ffd400", "poesía"),
	}
}

func TestAnnotationFilterByAuthorAndColorAndTag(t *testing.T) {
	r, tt := annotAuthorReader(t, twoAuthorAnnots())
	if err := tt.Click("筛选批注"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("筛选作者 nuria"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("筛选颜色 #ffd400"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004"); len(got) != 2 {
		t.Fatalf("nuria and yellow show %v", got)
	}
	if err := tt.Click("筛选标签 novela"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004"); len(got) != 1 || got[0] != "HLT00003" {
		t.Fatalf("nuria, yellow and novela show %v", got)
	}
	if err := tt.Click("清除"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004"); len(got) != 4 {
		t.Fatalf("clear shows %v", got)
	}
	if r.annotFiltering() || len(r.annotSelAuthors) != 0 || len(r.annotSelColors) != 0 || len(r.annotSelTags) != 0 {
		t.Fatalf("filters left: %v %v %v", r.annotSelAuthors, r.annotSelColors, r.annotSelTags)
	}
}

func sameCanvasPixels(a, b *image.RGBA, x0 int) bool {
	ba, bb := a.Bounds(), b.Bounds()
	if ba != bb {
		return false
	}
	for y := ba.Min.Y; y < ba.Max.Y; y++ {
		for x := ba.Min.X + x0; x < ba.Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				return false
			}
		}
	}
	return true
}
