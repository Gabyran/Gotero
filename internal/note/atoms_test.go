package note

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

const annotationNote = `<div data-citation-items="%5B%7B%22uris%22%3A%5B%22http%3A%2F%2Fzotero.org%2Fusers%2F1%2Fitems%2FPARKEY01%22%5D%7D%5D" data-schema-version="9"><h1>注释<br>(2024/10/1 15:11:33)</h1>
<p><span class="highlight" data-annotation="%7B%22annotationKey%22%3A%22A1%22%7D">“la luz &amp; la sombra”</span> <span class="citation" data-citation="%7B%22citationItems%22%3A%5B%5D%7D">(<span class="citation-item">O'Brien, 2016, p. 91</span>)</span> comentario</p>
<p><span class="underline" data-annotation="%7B%7D">“<strong>sub</strong>rayado”</span> <strong><span class="citation" data-citation="%7B%7D">(<span class="citation-item">Paz, p. 3</span>)</span></strong></p>
<p><img data-attachment-key="IMGKEY01" width="250" height="125" data-annotation="%7B%22annotationKey%22%3A%22A2%22%7D"><br><span class="citation" data-citation="%7B%7D">(<span class="citation-item">Paz, p. 4</span>)</span> figura</p>
</div>`

func TestZoteroAnnotationNoteIsEditable(t *testing.T) {
	n := Parse(annotationNote)
	if n.ReadOnly {
		t.Fatalf("annotation note opened read-only:\n%s\n---\n%s", Canon(annotationNote), Canon(n.HTML(n.Text)))
	}
	if out := n.HTML(n.Text); out != annotationNote {
		t.Fatalf("round trip changed bytes:\n%s\n---\n%s", annotationNote, out)
	}
	var atoms []*Atom
	tags := map[string]bool{}
	for _, p := range n.Text.Paragraphs() {
		for _, r := range p.Runs {
			if a, ok := AtomOf(r.Attributes.Attachment); ok {
				atoms = append(atoms, a)
				if r.Text != string(richtext.ObjectReplacement) {
					t.Errorf("atom run text %q", r.Text)
				}
			}
			if class, _, ok := ParseAnnotationTag(r.Attributes.Tag); ok {
				tags[class] = true
			}
		}
	}
	if len(atoms) != 4 {
		t.Fatalf("atoms %d", len(atoms))
	}
	if atoms[0].Kind != AtomCitation || atoms[0].Label != "(O'Brien, 2016, p. 91)" {
		t.Errorf("citation atom %+v", atoms[0])
	}
	if img := atoms[2]; img.Kind != AtomImage || img.Key != "IMGKEY01" || img.Width != 250 || img.Height != 125 || img.Annotation == "" {
		t.Errorf("image atom %+v", img)
	}
	if !tags["highlight"] || !tags["underline"] {
		t.Errorf("annotation tags %v", tags)
	}
	if !strings.Contains(n.Text.String(), "“la luz & la sombra” \uFFFC comentario") {
		t.Errorf("text %q", n.Text.String())
	}
}

func TestEditingAroundAnnotationsKeepsThem(t *testing.T) {
	n := Parse(annotationNote)
	text := n.Text
	at := strings.Index(text.String(), " comentario")
	end := len([]rune(text.String()[:at])) + len([]rune(" comentario"))
	text = text.ReplaceString(end, end, " y más", richtext.Attributes{})
	in := len([]rune(text.String()[:strings.Index(text.String(), "sombra")]))
	text = text.ReplaceString(in, in, "gran ", text.AttributesAt(in))
	out := n.HTML(text)
	for _, want := range []string{
		`<span class="highlight" data-annotation="%7B%22annotationKey%22%3A%22A1%22%7D">“la luz &amp; la gran sombra”</span>`,
		`(<span class="citation-item">O'Brien, 2016, p. 91</span>)</span> comentario y más</p>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("edited note lacks %q:\n%s", want, out)
		}
	}
	again := Parse(out)
	if again.ReadOnly || again.HTML(again.Text) != out {
		t.Fatal("edited note does not reach a fixed point")
	}
}
