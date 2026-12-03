package wordint

import (
	"path/filepath"
	"runtime"
	"testing"
)

func winTestJoin(t *testing.T, parts ...string) string {
	t.Helper()
	return filepath.Join(parts...)
}

func TestWinStartupDirsOrder(t *testing.T) {
	appData := winTestJoin(t, "C:", "Users", "gabi", "AppData", "Roaming")
	dirs := winStartupDirs([]string{
		winTestJoin(t, "D:", "Word", "STARTUP"),
		winTestJoin(t, "C:", "Program", "Files", "Word", "STARTUP"),
	}, appData)
	want := []string{
		winTestJoin(t, "D:", "Word", "STARTUP"),
		winTestJoin(t, "C:", "Program", "Files", "Word", "STARTUP"),
		winStartupFallbackDir(appData),
	}
	if len(dirs) != len(want) {
		t.Fatalf("得到 %d 个目录，应为 %d 个：%v", len(dirs), len(want), dirs)
	}
	for i := range want {
		if dirs[i] != want[i] {
			t.Fatalf("第 %d 个目录是 %s，应为 %s", i, dirs[i], want[i])
		}
	}
}

func TestWinStartupDirsDedup(t *testing.T) {
	appData := winTestJoin(t, "C:", "AppData", "Roaming")
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上 filepath.Clean 的盘符大小写和 Unix 不同")
	}
	dirs := winStartupDirs([]string{
		winTestJoin(t, "C:", "Word", "STARTUP"),
		winTestJoin(t, "C:", "Word", "STARTUP") + string(filepath.Separator),
		winTestJoin(t, "C:", "WORD", "startup"),
		"  ",
	}, appData)
	if len(dirs) != 2 {
		t.Fatalf("去重后应剩 2 个目录，实际 %v", dirs)
	}
}

func TestWinStartupDirsWithoutAppData(t *testing.T) {
	dirs := winStartupDirs(nil, "")
	if len(dirs) != 0 {
		t.Fatalf("没有 APPDATA 时不该有目录，实际 %v", dirs)
	}
	if winStartupFallbackDir("") != "" {
		t.Fatal("空 APPDATA 不该给出兜底目录")
	}
	if winStartupFallbackDir("   ") != "" {
		t.Fatal("空白 APPDATA 不该给出兜底目录")
	}
}

func TestWinTemplatePath(t *testing.T) {
	dir := winTestJoin(t, "C:", "Word", "STARTUP")
	got := winTemplatePath(dir)
	want := winTestJoin(t, dir, "Gotero.dotm")
	if got != want {
		t.Fatalf("模板路径是 %s，应为 %s", got, want)
	}
}

func TestWinLooksLikeOfficeVersion(t *testing.T) {
	cases := map[string]bool{
		"16.0":     true,
		"12.0":     true,
		"16":       false,
		"16.0.1":   false,
		"Common":   false,
		"":         false,
		"a.b":      false,
		"Word":     false,
		"16.0beta": false,
	}
	for in, want := range cases {
		if got := winLooksLikeOfficeVersion(in); got != want {
			t.Fatalf("winLooksLikeOfficeVersion(%q) = %v，应为 %v", in, got, want)
		}
	}
}

func TestWinWordOptionsKey(t *testing.T) {
	got := winWordOptionsKey("16.0")
	want := `Software\Microsoft\Office\16.0\Word\Options`
	if got != want {
		t.Fatalf("注册表路径是 %s，应为 %s", got, want)
	}
	if winStartupValueName() != "STARTUP-PATH" {
		t.Fatalf("启动目录的值名是 %s", winStartupValueName())
	}
}

func TestWinStoryHelpers(t *testing.T) {
	if winStoryIndexForNote(NoteFootnote) != winFootnoteStory {
		t.Fatal("脚注 story 编号不对")
	}
	if winStoryIndexForNote(NoteEndnote) != winEndnoteStory {
		t.Fatal("尾注 story 编号不对")
	}
	if winStoryIndexForNote(NoteNone) != winMainTextStory {
		t.Fatal("正文 story 编号不对")
	}
	if winNoteTypeFromStory(winFootnoteStory) != NoteFootnote {
		t.Fatal("脚注 story 没有映射回脚注")
	}
	if winNoteTypeFromStory(winEndnoteStory) != NoteEndnote {
		t.Fatal("尾注 story 没有映射回尾注")
	}
	if winNoteTypeFromStory(winMainTextStory) != NoteNone {
		t.Fatal("正文 story 不该映射成注释")
	}
	if got := winStoryNoteTypes(); len(got) != 3 || got[0] != NoteNone || got[1] != NoteFootnote || got[2] != NoteEndnote {
		t.Fatalf("story 类型列表不对：%v", got)
	}
}

func TestWinDocNameMatches(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{`C:\Users\gabi\文档.docx`, `c:\users\gabi\文档.docx`, true},
		{`C:\Users\gabi\文档.docx`, `C:/Users/gabi/文档.docx`, true},
		{`C:\Users\gabi\文档.docx`, `D:\备份\文档.docx`, true},
		{`  C:\a\b.docx  `, `C:\a\b.docx`, true},
		{`C:\a\b.docx`, `C:\a\c.docx`, false},
		{``, `C:\a\b.docx`, false},
		{`C:\a\b.docx`, ``, false},
	}
	for _, c := range cases {
		if got := winDocNameMatches(c.a, c.b); got != c.want {
			t.Fatalf("winDocNameMatches(%q, %q) = %v，应为 %v", c.a, c.b, got, c.want)
		}
	}
}

func TestWinParseVersion(t *testing.T) {
	cases := map[string]int32{
		"16.0":      16,
		" 15.0 ":    15,
		"12":        12,
		"":          0,
		"Word":      0,
		"16.0.4266": 16,
	}
	for in, want := range cases {
		if got := winParseVersion(in); got != want {
			t.Fatalf("winParseVersion(%q) = %d，应为 %d", in, got, want)
		}
	}
}

func TestWinPlaceholderMatch(t *testing.T) {
	phs := []string{"abcdef", "123456"}
	if !winPlaceholderMatch("https://www.zotero.org/abcdef", phs) {
		t.Fatal("结尾相同的占位符应当匹配")
	}
	if !winPlaceholderMatch(" https://www.zotero.org/123456 ", phs) {
		t.Fatal("带空格的地址也应当匹配")
	}
	if winPlaceholderMatch("https://www.zotero.org/xxxxxx", phs) {
		t.Fatal("不认识的地址不该匹配")
	}
	if winPlaceholderMatch("", phs) {
		t.Fatal("空地址不该匹配")
	}
	if winPlaceholderMatch("https://www.zotero.org/abcdef", []string{""}) {
		t.Fatal("空占位符不该匹配")
	}
}
