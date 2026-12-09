package app

import (
	"strings"
	"testing"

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
