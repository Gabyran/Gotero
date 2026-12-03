package mab2

import (
	"fmt"
	"strings"
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportMAB2(t *testing.T) {
	nativetest.RunImportGolden(t, "MAB2")
}

func buildRecord(fields [][2]string) string {
	leader := "001namas" + "  " + "2" + "2" + fmt.Sprintf("%05d", 24+12*len(fields)+1) + "       "
	directory := strings.Builder{}
	content := strings.Builder{}
	position := 0
	for _, f := range fields {
		value := "  " + f[1] + fieldTerminator
		fmt.Fprintf(&directory, "%03s%04d%05d", f[0], len(value), position)
		content.WriteString(value)
		position += len(value)
	}
	return leader + directory.String() + fieldTerminator + content.String() + recordTerminator
}

func TestParseMAB2Record(t *testing.T) {
	text := buildRecord([][2]string{
		{"331", "\x1FaGrundlagen der Statistik"},
		{"100", "\x1FaDoe, John\x1Fb[Hrsg.]"},
		{"200", "\x1FaStatistik-Institut"},
		{"410", "\x1FaBerlin"},
		{"412", "\x1FaSpringer"},
		{"425", "\x1Fa1999"},
		{"540", "\x1Fa3-540-12345-6"},
		{"902", "\x1FaStatistik|c1"},
	})
	if !detect(text) {
		t.Fatalf("detect returned false")
	}
	items := Parse(text)
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	item := items[0]
	if item["itemType"] != "book" {
		t.Errorf("itemType = %v, want book", item["itemType"])
	}
	if item["title"] != "Grundlagen der Statistik" {
		t.Errorf("title = %v", item["title"])
	}
	if item["place"] != "Berlin" {
		t.Errorf("place = %v", item["place"])
	}
	if item["publisher"] != "Springer" {
		t.Errorf("publisher = %v", item["publisher"])
	}
	if item["date"] != "1999" {
		t.Errorf("date = %v", item["date"])
	}
	if item["ISBN"] != "3-540-12345-6" {
		t.Errorf("ISBN = %v", item["ISBN"])
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 2 {
		t.Fatalf("creators = %v, want 2", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Doe" || first["firstName"] != "John" || first["creatorType"] != "editor" {
		t.Errorf("first creator = %v", first)
	}
	second, _ := creators[1].(map[string]any)
	if second["lastName"] != "Statistik-Institut" || second["fieldMode"] != true {
		t.Errorf("second creator = %v", second)
	}
	tags, _ := item["tags"].([]any)
	if len(tags) != 1 || tags[0] != "Statistik" {
		t.Errorf("tags = %v", tags)
	}
}
