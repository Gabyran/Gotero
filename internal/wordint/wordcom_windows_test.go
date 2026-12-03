//go:build windows

package wordint

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func wordTestOpener(t *testing.T) Opener {
	t.Helper()
	opener, err := NewDylibOpener("")
	if err != nil {
		t.Fatalf("起 COM 线程失败：%v", err)
	}
	return opener
}

func wordTestSkip(err error) bool {
	return errors.Is(err, ErrWordNotRunning) ||
		errors.Is(err, ErrWordNotInstalled) ||
		errors.Is(err, ErrArchMismatch) ||
		errors.Is(err, ErrNoDocument) ||
		errors.Is(err, errNoActiveDocument) ||
		errors.Is(err, ErrMacrosDisabled)
}

func TestWordIntegrationReadDocument(t *testing.T) {
	opener := wordTestOpener(t)
	doc, err := opener.Open("WinWord", "")
	if err != nil {
		if wordTestSkip(err) {
			t.Skipf("这台机器上没有可用的 Word 文档：%v", err)
		}
		t.Fatalf("打开文档失败：%v", err)
	}
	defer doc.Close()

	if err := doc.Activate(); err != nil {
		t.Errorf("激活文档失败：%v", err)
	}
	if _, err := doc.DocumentData(); err != nil {
		t.Errorf("读文档设置失败：%v", err)
	}
	if _, err := doc.CanInsertField(FieldTypeField); err != nil {
		t.Errorf("判断能否插入域失败：%v", err)
	}
	fields, err := doc.Fields(FieldTypeField)
	if err != nil {
		t.Fatalf("遍历域失败：%v", err)
	}
	for i, f := range fields {
		code, err := f.Code()
		if err != nil {
			t.Fatalf("第 %d 个域读代码失败：%v", i, err)
		}
		if !strings.HasPrefix(code, "ITEM") && !strings.HasPrefix(code, "CITATION") &&
			!strings.HasPrefix(code, "BIBL") && !strings.HasPrefix(code, "CSL_") {
			t.Errorf("第 %d 个域代码不像 Gotero 的：%q", i, code)
		}
		if _, err := f.NoteIndex(); err != nil {
			t.Errorf("第 %d 个域读注释序号失败：%v", i, err)
		}
		if _, err := f.Text(); err != nil {
			t.Errorf("第 %d 个域读文字失败：%v", i, err)
		}
		f.Close()
	}
	if _, err := doc.CursorInField(FieldTypeField); err != nil {
		t.Errorf("读光标所在域失败：%v", err)
	}
	if _, err := doc.Fields(FieldTypeBookmark); err != nil {
		t.Errorf("遍历书签失败：%v", err)
	}
}

func TestWordIntegrationRoundTrip(t *testing.T) {
	if os.Getenv("GOTERO_WORD_TEST") != "1" {
		t.Skip("会改动 Word 里当前打开文档的内容，设 GOTERO_WORD_TEST=1 才跑")
	}
	opener := wordTestOpener(t)
	doc, err := opener.Open("WinWord", "")
	if err != nil {
		if wordTestSkip(err) {
			t.Skipf("这台机器上没有可用的 Word 文档：%v", err)
		}
		t.Fatalf("打开文档失败：%v", err)
	}
	defer doc.Close()

	if ok, err := doc.CanInsertField(FieldTypeField); err != nil || !ok {
		t.Skipf("光标位置不能插域（%v/%v）", ok, err)
	}
	field, err := doc.InsertField(FieldTypeField, NoteNone)
	if err != nil {
		t.Fatalf("插入域失败：%v", err)
	}
	defer field.Close()

	code := `ITEM CSL_CITATION {"citationID":"goteroTest","citationItems":[]}`
	if err := field.SetCode(code); err != nil {
		t.Fatalf("写域代码失败：%v", err)
	}
	got, err := field.Code()
	if err != nil {
		t.Fatalf("读域代码失败：%v", err)
	}
	if got != code {
		t.Fatalf("域代码往返后是 %q，应为 %q", got, code)
	}
	if err := field.SetText("测试文字 (Test 2024)", false); err != nil {
		t.Fatalf("写域文字失败：%v", err)
	}
	text, err := field.Text()
	if err != nil {
		t.Fatalf("读域文字失败：%v", err)
	}
	if !strings.Contains(text, "测试文字") {
		t.Fatalf("域文字是 %q", text)
	}
	if idx, err := field.NoteIndex(); err != nil || idx != 0 {
		t.Fatalf("正文里的域注释序号应为 0，实际 %d/%v", idx, err)
	}
	if err := field.Delete(); err != nil {
		t.Fatalf("删除域失败：%v", err)
	}
}

func TestWordIntegrationUninstaller(t *testing.T) {
	dirs := winStartupDirList()
	if len(dirs) == 0 {
		t.Skip("这台机器上没找到 Word 的启动目录")
	}
	tmpl, ok := winTemplateBytes()
	if !ok {
		t.Skip("这一版没有打包 Windows 的 Word 模板")
	}
	if len(tmpl) == 0 {
		t.Fatal("模板是空的")
	}
}
