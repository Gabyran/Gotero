package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/note"
)

func mathAttachments(t *testing.T, e *noteEditor) ([]*richtext.Attachment, []*note.Atom) {
	t.Helper()
	var atts []*richtext.Attachment
	var atoms []*note.Atom
	for _, p := range e.note.Text.Paragraphs() {
		for _, r := range p.Runs {
			if a, ok := note.AtomOf(r.Attributes.Attachment); ok && a.Kind == note.AtomMath {
				atts = append(atts, r.Attributes.Attachment)
				atoms = append(atoms, a)
			}
		}
	}
	return atts, atoms
}

func docMathAttachments(t *testing.T, doc *richtext.Document) ([]*richtext.Attachment, []*note.Atom) {
	t.Helper()
	var atts []*richtext.Attachment
	var atoms []*note.Atom
	for _, p := range doc.Text().Paragraphs() {
		for _, r := range p.Runs {
			if a, ok := note.AtomOf(r.Attributes.Attachment); ok && a.Kind == note.AtomMath {
				atts = append(atts, r.Attributes.Attachment)
				atoms = append(atoms, a)
			}
		}
	}
	return atts, atoms
}

func TestDressNoteAtomsMathAndNativeRender(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	rawHTML := `<div data-schema-version="9"><p>质能方程 $E = mc^2$ 推导，预算 $5 and $10</p>` + "\n" +
		`<pre class="math">\sum_{i=1}^n x_i</pre>` + "\n</div>"
	if err := a.st.SaveNote(id, rawHTML); err != nil {
		t.Fatal(err)
	}
	a.load()

	e := loadNoteEditor(a.st, a.noteHub(), id)
	if e.note.ReadOnly {
		t.Fatal("math note opened read-only")
	}
	atts, atoms := mathAttachments(t, e)
	if len(atts) != 2 {
		t.Fatalf("got %d math attachments, want 2", len(atts))
	}
	if atoms[0].Block || atoms[0].Latex != "E = mc^2" {
		t.Fatalf("inline atom = %+v", atoms[0])
	}
	if !atoms[1].Block || atoms[1].Latex != `\sum_{i=1}^n x_i` {
		t.Fatalf("block atom = %+v", atoms[1])
	}
	for i, at := range atts {
		if at.Width <= 0 || at.Height <= 0 {
			t.Fatalf("math attachment %d invalid size %vx%v", i, at.Width, at.Height)
		}
		if at.Draw == nil {
			t.Fatalf("math attachment %d missing Draw func", i)
		}
	}
	if atts[0].Name != "E = mc²" {
		t.Fatalf("inline attachment name = %q, want %q", atts[0].Name, "E = mc²")
	}
	if atts[1].Name != "∑ᵢ₌₁ⁿ xᵢ" {
		t.Fatalf("block attachment name = %q, want %q", atts[1].Name, "∑ᵢ₌₁ⁿ xᵢ")
	}

	tt := openNoteForTest(t, a, parent, id)
	frames(tt, 2)
	if a.ned == nil || a.ned.id != id {
		t.Fatalf("editor %+v, want note %d", a.ned, id)
	}

	if err := a.ned.save(a.st, a.noteHub()); err != nil {
		t.Fatal(err)
	}
	saved := storedNote(t, a, id)
	for _, want := range []string{
		`<span class="math">$E = mc^2$</span>`,
		`<pre class="math">$$\sum_{i=1}^n x_i$$</pre>`,
		`$5 and $10`,
	} {
		if !strings.Contains(saved, want) {
			t.Fatalf("saved HTML missing %q:\n%s", want, saved)
		}
	}
}

func TestLiveTypingDollarAndLatexDelimitersRendersImmediately(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	a.load()

	tt := openNoteForTest(t, a, parent, id)
	tt.Type(`质能方程 $E = mc^2$ 与 \(a + b = c\)`)
	frames(tt, 2)

	atts, atoms := docMathAttachments(t, a.ned.doc)
	if len(atoms) != 2 {
		t.Fatalf("live typing created %d math atoms, want 2 (doc=%q)", len(atoms), a.ned.doc.Text().String())
	}
	if atoms[0].Latex != "E = mc^2" || atoms[0].Block || atts[0].Draw == nil {
		t.Fatalf("inline $ atom = %+v, draw=%v", atoms[0], atts[0].Draw != nil)
	}
	if atoms[1].Latex != "a + b = c" || atoms[1].Block || atts[1].Draw == nil {
		t.Fatalf("inline \\( atom = %+v, draw=%v", atoms[1], atts[1].Draw != nil)
	}

	tt.Key(0, ui.KeyEnter)
	tt.Type("$$")
	tt.Key(0, ui.KeyEnter)
	tt.Type(`\frac{a+b}{c+d}`)
	tt.Key(0, ui.KeyEnter)
	tt.Type("$$")
	frames(tt, 2)

	tt.Key(0, ui.KeyEnter)
	tt.Type(`\[\sqrt{x^2 + y^2}\]`)
	frames(tt, 2)

	tt.Key(0, ui.KeyEnter)
	tt.Type("预算 $5 and $10")
	frames(tt, 2)

	atts, atoms = docMathAttachments(t, a.ned.doc)
	if len(atoms) != 4 {
		t.Fatalf("after block math + currency got %d atoms, want 4: %+v", len(atoms), atoms)
	}
	if !atoms[2].Block || atoms[2].Latex != `\frac{a+b}{c+d}` {
		t.Fatalf("multiline $$ atom = %+v", atoms[2])
	}
	if !atoms[3].Block || atoms[3].Latex != `\sqrt{x^2 + y^2}` {
		t.Fatalf("bracket \\[ atom = %+v", atoms[3])
	}

	a.saveNote()
	saved := storedNote(t, a, id)
	for _, want := range []string{
		`<span class="math">$E = mc^2$</span>`,
		`<span class="math">$a + b = c$</span>`,
		`<pre class="math">$$\frac{a+b}{c+d}$$</pre>`,
		`<pre class="math">$$\sqrt{x^2 + y^2}$$</pre>`,
		`预算 $5 and $10`,
	} {
		if !strings.Contains(saved, want) {
			t.Fatalf("saved HTML missing %q:\n%s", want, saved)
		}
	}
}

func TestLiveTypedMathUndoRestoresRawSource(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	a.load()

	tt := openNoteForTest(t, a, parent, id)
	tt.Type("$x^2$")
	frames(tt, 2)

	_, atoms := docMathAttachments(t, a.ned.doc)
	if len(atoms) != 1 || atoms[0].Latex != "x^2" {
		t.Fatalf("expected live math atom before undo, got %+v", atoms)
	}

	tt.Key(ui.Cmd, ui.KeyZ)
	frames(tt, 2)

	_, atoms = docMathAttachments(t, a.ned.doc)
	if len(atoms) != 0 || !strings.Contains(a.ned.doc.Text().String(), "$x^2$") {
		t.Fatalf("undo did not restore raw source: atoms=%d text=%q", len(atoms), a.ned.doc.Text().String())
	}
}

func TestMathToolbarInsertAndEditPopover(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	a.load()
	a.openChildNote(id)
	a.openNote(id)

	tt := newV1Tester(t, a.notePane, 420, 740)
	frames(tt, 3)

	if err := tt.Click("插入公式"); err != nil {
		t.Fatalf("toolbar missing 插入公式 button: %v", err)
	}
	frames(tt, 2)
	if _, ok := tt.Find("输入 LaTeX 公式"); !ok {
		t.Fatalf("math popover input did not open: %v", tt.Texts())
	}
	tt.Type(`\frac{1}{2}`)
	frames(tt, 2)
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)

	_, atoms := docMathAttachments(t, a.ned.doc)
	if len(atoms) != 1 || atoms[0].Latex != `\frac{1}{2}` || atoms[0].Block {
		t.Fatalf("inserted inline atom = %+v", atoms)
	}

	a.ned.doc.SetSelection(0, 1)
	frames(tt, 1)
	if err := tt.Click("插入公式"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !strings.Contains(strings.Join(tt.Texts(), " | "), `\frac{1}{2}`) {
		t.Fatalf("edit popover did not prefill existing formula: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(`\frac{3}{4}`)
	if err := tt.Click("块级公式"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)

	_, atoms = docMathAttachments(t, a.ned.doc)
	if len(atoms) != 1 || atoms[0].Latex != `\frac{3}{4}` || !atoms[0].Block {
		t.Fatalf("updated math atom = %+v", atoms)
	}

	a.saveNote()
	if saved := storedNote(t, a, id); !strings.Contains(saved, `<pre class="math">$$\frac{3}{4}$$</pre>`) {
		t.Fatalf("saved HTML missing updated block formula:\n%s", saved)
	}
}

func TestMath2DFractionVisualRenderHeightAndPixels(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	rawHTML := `<div data-schema-version="9"><p>简单 $x$ 对比分式 \(\frac{a+b}{c+d}\)</p>` + "\n" +
		`<pre class="math">$$\sum_{i=1}^n \frac{1}{i^2} = \frac{\pi^2}{6}$$</pre>` + "\n</div>"
	if err := a.st.SaveNote(id, rawHTML); err != nil {
		t.Fatal(err)
	}
	a.load()
	a.openChildNote(id)
	a.openNote(id)

	atts, atoms := docMathAttachments(t, a.ned.doc)
	if len(atts) != 3 || len(atoms) != 3 {
		t.Fatalf("got %d math attachments, want 3", len(atts))
	}
	if atts[1].Height <= atts[0].Height*1.3 {
		t.Fatalf("2D fraction height %.1f not taller than 1.3x plain inline %.1f", atts[1].Height, atts[0].Height)
	}
	if atts[2].Height <= atts[0].Height*1.6 {
		t.Fatalf("2D block sum+fraction height %.1f not taller than 1.6x plain inline %.1f", atts[2].Height, atts[0].Height)
	}

	tt := newV1Tester(t, a.notePane, 420, 740)
	tt.SetScale(2)
	frames(tt, 3)
	if img := tt.Image(); img == nil {
		t.Fatal("missing light frame image")
	}

	darkTT := newV1Tester(t, func() {
		ui.Current().SetTheme(ui.DarkTheme())
		a.notePane()
	}, 420, 740)
	darkTT.SetScale(2)
	frames(darkTT, 3)
	if img := darkTT.Image(); img == nil {
		t.Fatal("missing dark frame image")
	}
}

func TestReaderNotesSidebarLiveMathConversion(t *testing.T) {
	_, r, st := readerNoteApp(t)
	tt := newV1Tester(t, wp3bNotesViewHarness(r), 1400, 900)
	wp3bSettle(tt, 3)
	addItemNote(t, tt)
	wp3bSettle(tt, 3)
	ned := *r.nedPtr()
	if ned == nil {
		t.Fatal("reader note editor not opened")
	}
	ned.focusEditor()
	wp3bSettle(tt, 2)
	tt.Type(`阅读器公式 $E = mc^2$ 与 \(\alpha + \beta\)`)
	wp3bSettle(tt, 2)

	_, atoms := docMathAttachments(t, ned.doc)
	if len(atoms) != 2 {
		t.Fatalf("reader sidebar live math atoms = %d, want 2 (text=%q)", len(atoms), ned.doc.Text().String())
	}

	tt.Advance(1100 * time.Millisecond)
	wp3bSettle(tt, 2)
	n, err := st.Note(ned.id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<span class="math">$E = mc^2$</span>`, `<span class="math">$\alpha + \beta$</span>`} {
		if !strings.Contains(n.HTML, want) {
			t.Fatalf("reader saved HTML missing %q:\n%s", want, n.HTML)
		}
	}
}
