package icons

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

func TestEveryIconParses(t *testing.T) {
	names, _ := fs.Glob(files, "svg/*.svg")
	if len(names) < 105 {
		t.Fatalf("only %d icons, want >= 105", len(names))
	}
	for _, n := range names {
		key := strings.TrimSuffix(strings.TrimPrefix(n, "svg/"), ".svg")
		s := Get(key)
		if s == nil {
			t.Fatal(n)
		}
		if u := s.Unsupported(); len(u) > 0 {
			t.Errorf("%s has unsupported SVG features: %v", n, u)
		}
	}
	for _, n := range itemTypes {
		if _, err := files.ReadFile("svg/" + n + ".svg"); err != nil {
			t.Errorf("item type icon %s missing", n)
		}
	}
}

func TestKubaiStaticIconsContract(t *testing.T) {
	fileSVG := Get("file")
	for _, key := range []string{"message-square-plus", "list-filter", "search-x", "star-filled"} {
		if got := Get(key); got == nil || got == fileSVG {
			t.Errorf("consolidated icon %q missing or fell back to file", key)
		}
	}
	names, _ := fs.Glob(files, "svg/*.svg")
	for _, n := range names {
		raw, err := files.ReadFile(n)
		if err != nil {
			t.Fatalf("read %s: %v", n, err)
		}
		text := string(raw)
		if strings.Contains(strings.ToLower(text), "lucide") {
			t.Errorf("%s still contains lucide attribution", n)
		}
		if !strings.Contains(text, `viewBox="0 0 24 24"`) {
			t.Errorf("%s missing 24x24 viewBox", n)
		}
		if strings.Contains(text, `stroke-width="2"`) {
			t.Errorf("%s still uses stroke-width=2 instead of 1.75", n)
		}
	}
	starRaw, err := files.ReadFile("svg/star-filled.svg")
	if err != nil {
		t.Fatalf("read star-filled.svg: %v", err)
	}
	if !strings.Contains(string(starRaw), `fill="currentColor"`) {
		t.Errorf("star-filled.svg should render filled currentColor shape")
	}
	lic, err := os.ReadFile("svg/LICENSE")
	if err != nil {
		t.Fatalf("read svg/LICENSE: %v", err)
	}
	licText := string(lic)
	if !strings.Contains(licText, "MIT") || !strings.Contains(licText, "Kubai") {
		t.Errorf("svg/LICENSE should carry Kubai Icons MIT notice")
	}
}
