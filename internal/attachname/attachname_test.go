package attachname

import (
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/platform"
)

func item(typ, title, date string, creators ...connector.Creator) connector.ItemData {
	return connector.ItemData{ItemType: typ, Title: title, Creators: creators, Extra: map[string]any{"date": date}}
}

func TestRename(t *testing.T) {
	elguera := connector.Creator{CreatorType: "author", FirstName: "Tomás", LastName: "Elguera"}
	berrio := connector.Creator{CreatorType: "author", FirstName: "Nuria", LastName: "Berrío"}
	ed := connector.Creator{CreatorType: "editor", LastName: "Ondarre"}
	cases := []struct {
		data connector.ItemData
		file string
		want string
	}{
		{item("book", "Geografía de la niebla", "1977", elguera), "scan.pdf", "Elguera - 1977 - Geografía de la niebla.pdf"},
		{item("journalArticle", "Ritmo y memoria", "2001-05-03", elguera, berrio), "a.pdf", "Elguera 和 Berrío - 2001 - Ritmo y memoria.pdf"},
		{item("book", "Antología breve", "May 1999", elguera, berrio, connector.Creator{CreatorType: "author", Name: "Colectivo"}), "x.epub", "Elguera 等 - 1999 - Antología breve.epub"},
		{item("book", "Cantos: Crítica/Ensayo?", "", ed), "x.pdf", "Ondarre - Cantos CríticaEnsayo.pdf"},
		{item("book", "Sin autor", "s.f."), "x.pdf", "Sin autor.pdf"},
		{item("book", "", ""), "keep.pdf", "keep.pdf"},
		{item("book", "Línea\nnueva\tcon​ cero", "2020", connector.Creator{CreatorType: "contributor", LastName: "Fraguas"}), "f.pdf", "Fraguas - 2020 - Línea nueva con cero.pdf"},
	}
	for _, c := range cases {
		if got := Rename(c.data, c.file); got != c.want {
			t.Errorf("Rename(%q) = %q, want %q", c.data.Title, got, c.want)
		}
	}
	long := item("book", strings.Repeat("palabra ", 30), "2010", elguera)
	got := Rename(long, "a.pdf")
	if want := "Elguera - 2010 - " + strings.TrimSpace(strings.Repeat("palabra ", 30)[:100]) + ".pdf"; got != want {
		t.Errorf("title truncated to 100: %q", got)
	}
}

func TestValidForWindows(t *testing.T) {
	cases := []struct{ in, want string }{
		{"正常标题", "正常标题"},
		{"CON", "_CON"},
		{"nul", "_nul"},
		{"Aux", "_Aux"},
		{"COM1", "_COM1"},
		{"LPT9", "_LPT9"},
		{"Console", "Console"},
		{"以点结尾...", "以点结尾"},
		{"以空格结尾   ", "以空格结尾"},
		{"Cantos: Crítica/Ensayo?", "Cantos CríticaEnsayo"},
		{"...", "_"},
		{strings.Repeat("长", 200), strings.Repeat("长", 120)},
	}
	for _, c := range cases {
		if got := ValidFor(platform.Windows, c.in); got != c.want {
			t.Errorf("ValidFor(windows, %q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestValidForKeepsDarwinNames(t *testing.T) {
	for _, name := range []string{"CON", "nul", "以点结尾..."} {
		if got := ValidFor(platform.Darwin, name); got != name {
			t.Errorf("ValidFor(darwin, %q) = %q", name, got)
		}
		if got := ValidFor(platform.Linux, name); got != name {
			t.Errorf("ValidFor(linux, %q) = %q", name, got)
		}
	}
}
