package cli

import "testing"

func TestRunMainURIPassthrough(t *testing.T) {
	dir := t.TempDir()

	for _, arg := range []string{
		"gotero://select/items/ABCD1234",
		"GOTERO://select/library/items/ABCD1234",
		"zotero://open-pdf/items/ATT00001?page=3",
	} {
		handled, code, guiDir := RunMain([]string{arg}, dir, MainHooks{})
		if handled || code != 0 || guiDir != dir {
			t.Fatalf("RunMain(%q) = (handled=%v, code=%d, guiDir=%q), want (false, 0, %q)", arg, handled, code, guiDir, dir)
		}
	}

	handled, code, _, _ := unifiedRun(t, dir, "", "help")
	if !handled || code != 0 {
		t.Fatalf("RunMain(help) = (handled=%v, code=%d), want (true, 0)", handled, code)
	}
}
