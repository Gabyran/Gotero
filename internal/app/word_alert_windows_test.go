//go:build windows && mygo_v0_pending

package app

import (
	"errors"
	"strings"
	"testing"

	"gotero/internal/wordint"
)

func TestWordAlertWindowsMessages(t *testing.T) {
	cases := []struct {
		err   error
		title string
		want  string
	}{
		{wordint.ErrWordNotRunning, "Word 没打开", "先打开 Word"},
		{wordint.ErrWordNotInstalled, "没找到 Word", "Microsoft Word"},
		{wordint.ErrNoDocument, "Word 里没有文档", "新建或者打开"},
		{wordint.ErrDocumentReadOnly, "这个文档是只读的", "另存为"},
		{wordint.ErrDocumentProtected, "文档被保护了", "停止保护"},
		{wordint.ErrArchMismatch, "Gotero 和 Word 对不上", "位数"},
		{wordint.ErrAutomationDenied, "系统不让 Gotero 操作 Word", "信任列表"},
		{wordint.ErrMacrosDisabled, "Word 把宏关掉了", "宏设置"},
	}
	for _, c := range cases {
		content := wordAlertFor(c.err)
		if content.title != c.title {
			t.Fatalf("%v 的标题是 %q，应为 %q", c.err, content.title, c.title)
		}
		if !strings.Contains(content.body, c.want) {
			t.Fatalf("%v 的正文是 %q，应当提到 %q", c.err, content.body, c.want)
		}
		if !wordAlertNeeded(c.err) {
			t.Fatalf("%v 应当弹窗", c.err)
		}
	}
}

func TestWordAlertWindowsFallback(t *testing.T) {
	err := &wordint.UnshownError{Err: errors.New("connector: 连不上")}
	if !wordAlertNeeded(err) {
		t.Fatal("UnshownError 应当弹窗")
	}
	content := wordAlertFor(err)
	if content.title == "" || content.body == "" {
		t.Fatalf("兜底提示不该是空的：%+v", content)
	}
	other := errors.New("随便一个错误")
	if wordAlertNeeded(other) {
		t.Fatal("普通错误不该弹窗")
	}
	if wordAlertFor(other).title == "" {
		t.Fatal("兜底提示不该是空的")
	}
}
