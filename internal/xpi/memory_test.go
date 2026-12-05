package xpi

import (
	"testing"

	"github.com/dop251/goja"
)

func TestSharedShimProgramsAndCompactCompile(t *testing.T) {
	first, err := loadShimPrograms()
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadShimPrograms()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) == 0 || len(first) != len(second) {
		t.Fatalf("unexpected shim counts: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i].prg != second[i].prg {
			t.Fatalf("shim %q was recompiled instead of shared", first[i].name)
		}
	}

	prg, err := goja.CompileCompact("test.js", `function add(a, b) { return a + b; } add(2, 3);`, false)
	if err != nil {
		t.Fatal(err)
	}
	rt := goja.New()
	v, err := rt.RunProgram(prg)
	if err != nil {
		t.Fatal(err)
	}
	if v.ToInteger() != 5 {
		t.Fatalf("got %v, want 5", v)
	}
}
