package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func z11NotesOpenEmptyNote(t *testing.T) (*App, *ui.Tester, int64) {
	t.Helper()
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	a.load()
	tt := openNoteForTest(t, a, parent, id)
	frames(tt, 2)
	return a, tt, id
}

func TestZ11NotesPasteMultiInlineAndBlockLatexConvertsAll(t *testing.T) {
	a, tt, _ := z11NotesOpenEmptyNote(t)

	pasted := strings.Join([]string{
		`行内 $E=mc^2$ 与 \(a+b=c\) 以及 $f(x)=x^2$`,
		`前缀 $$`,
		`\frac{1}{2}`,
		`$$ 后缀`,
		`\[`,
		`\sqrt{x^2+y^2}`,
		`\]`,
		`转义 $$p + \$$q$$ 结尾`,
	}, "\n")
	tt.SetClipboard(pasted)
	if !tt.Command("paste") {
		t.Fatal("paste command not handled")
	}
	frames(tt, 2)

	_, atoms := docMathAttachments(t, a.ned.doc)
	if len(atoms) != 6 {
		t.Fatalf("got %d math atoms, want 6 (atoms=%+v, text=%q)", len(atoms), atoms, a.ned.doc.Text().String())
	}
	if atoms[0].Block || atoms[0].Latex != "E=mc^2" {
		t.Fatalf("atom[0] = %+v", atoms[0])
	}
	if atoms[1].Block || atoms[1].Latex != "a+b=c" {
		t.Fatalf("atom[1] = %+v", atoms[1])
	}
	if atoms[2].Block || atoms[2].Latex != "f(x)=x^2" {
		t.Fatalf("atom[2] = %+v", atoms[2])
	}
	if !atoms[3].Block || atoms[3].Latex != `\frac{1}{2}` {
		t.Fatalf("atom[3] = %+v", atoms[3])
	}
	if !atoms[4].Block || atoms[4].Latex != `\sqrt{x^2+y^2}` {
		t.Fatalf("atom[4] = %+v", atoms[4])
	}
	if !atoms[5].Block || atoms[5].Latex != `p + \$$q` {
		t.Fatalf("atom[5] = %+v", atoms[5])
	}
}

func TestZ11NotesPasteOver64FormulasAndUndoDoesNotBreakNextPaste(t *testing.T) {
	a, tt, _ := z11NotesOpenEmptyNote(t)

	tt.Key(ui.Cmd, ui.KeyZ)
	frames(tt, 1)

	tt.SetClipboard(`第一批 $x^2$ 与 \(y^2\)`)
	if !tt.Command("paste") {
		t.Fatal("paste command not handled after empty undo")
	}
	frames(tt, 2)
	_, atoms := docMathAttachments(t, a.ned.doc)
	if len(atoms) != 2 {
		t.Fatalf("after empty undo + paste got %d atoms, want 2 (text=%q)", len(atoms), a.ned.doc.Text().String())
	}

	tt.Key(ui.Cmd, ui.KeyZ)
	frames(tt, 2)
	_, atoms = docMathAttachments(t, a.ned.doc)
	if len(atoms) != 0 || !strings.Contains(a.ned.doc.Text().String(), "$x^2$") {
		t.Fatalf("undo did not restore raw source: atoms=%d text=%q", len(atoms), a.ned.doc.Text().String())
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	frames(tt, 2)
	_, atoms = docMathAttachments(t, a.ned.doc)
	if len(atoms) != 2 {
		t.Fatalf("redo did not restore math atoms: atoms=%d text=%q", len(atoms), a.ned.doc.Text().String())
	}

	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	frames(tt, 1)

	parts := make([]string, 0, 70)
	for i := 1; i <= 70; i++ {
		parts = append(parts, fmt.Sprintf("$x_%d$", i))
	}
	tt.SetClipboard(strings.Join(parts, " "))
	if !tt.Command("paste") {
		t.Fatal("paste batch >64 failed")
	}
	frames(tt, 2)
	_, atoms = docMathAttachments(t, a.ned.doc)
	if len(atoms) != 70 {
		t.Fatalf("batch paste got %d atoms, want 70", len(atoms))
	}
}
