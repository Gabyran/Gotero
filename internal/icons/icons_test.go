package icons

import (
	"io/fs"
	"strings"
	"testing"
)

func TestEveryIconParses(t *testing.T) {
	names, _ := fs.Glob(files, "svg/*.svg")
	if len(names) < 50 {
		t.Fatalf("only %d icons", len(names))
	}
	for _, n := range names {
		if Get(strings.TrimSuffix(strings.TrimPrefix(n, "svg/"), ".svg")) == nil {
			t.Fatal(n)
		}
	}
	for _, n := range itemTypes {
		if _, err := files.ReadFile("svg/" + n + ".svg"); err != nil {
			t.Errorf("item type icon %s missing", n)
		}
	}
}
