package langtr

import "testing"

func TestCleanSpanishHyphenation(t *testing.T) {
	cases := []struct{ in, want string }{
		{"La tra-\nducción es un arte.", "La traducción es un arte."},
		{"El texto\ncontinúa aquí.", "El texto continúa aquí."},
		{"El texto termina.\nNueva frase.", "El texto termina.\nNueva frase."},
		{"Primer párrafo.\n\nSegundo párrafo.", "Primer párrafo.\n\nSegundo párrafo."},
		{"in-\nfeliz", "infeliz"},
	}
	for _, c := range cases {
		if got := Clean(c.in); got != c.want {
			t.Errorf("Clean(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanEnglishHyphenation(t *testing.T) {
	cases := []struct{ in, want string }{
		{"hyphen-\nation", "hyphenation"},
		{"the quick\nbrown fox", "the quick brown fox"},
		{"One sentence.\nAnother one.", "One sentence.\nAnother one."},
		{"A para-\ngraph with a dash - and more.", "A paragraph with a dash - and more."},
		{"soft\u00adhyphen", "softhyphen"},
		{"Windows\r\nline\r\nbreaks", "Windows line breaks"},
	}
	for _, c := range cases {
		if got := Clean(c.in); got != c.want {
			t.Errorf("Clean(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanChinese(t *testing.T) {
	cases := []struct{ in, want string }{
		{"这是一段\n中文。", "这是一段中文。"},
		{"第一句。\n第二句。", "第一句。\n第二句。"},
		{"第一段。\n\n第二段。", "第一段。\n\n第二段。"},
		{"书-\n名", "书名"},
	}
	for _, c := range cases {
		if got := Clean(c.in); got != c.want {
			t.Errorf("Clean(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanExtractsFromPDFLines(t *testing.T) {
	in := "Cervantes y la novela moderna\nIntroducción\n\nEl Quijote es una obra tra-\nscendental para la literatura."
	want := "Cervantes y la novela moderna Introducción\n\nEl Quijote es una obra trascendental para la literatura."
	if got := Clean(in); got != want {
		t.Fatalf("Clean() = %q, want %q", got, want)
	}
}
