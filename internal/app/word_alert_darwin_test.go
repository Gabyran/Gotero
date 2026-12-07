//go:build darwin && mygo_v0_pending

package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"gotero/internal/wordint"
)

func TestWordAlertForAutomationDenied(t *testing.T) {
	got := wordAlertFor(fmt.Errorf("打开文档: %w", wordint.ErrAutomationDenied))
	if !got.settings || !strings.Contains(got.body, "自动化") {
		t.Fatalf("got %+v", got)
	}
}

func TestWordAlertForArchMismatch(t *testing.T) {
	got := wordAlertFor(wordint.ErrArchMismatch)
	if got.settings || !strings.Contains(got.body, "Rosetta") {
		t.Fatalf("got %+v", got)
	}
}

func TestWordAlertForOther(t *testing.T) {
	got := wordAlertFor(errors.New("boom"))
	if got.settings || got.detail != "boom" {
		t.Fatalf("got %+v", got)
	}
}

func TestWordAlertNeeded(t *testing.T) {
	if wordAlertNeeded(errors.New("文档里已经提示过")) {
		t.Fatal("普通错误不用再弹窗")
	}
	if !wordAlertNeeded(&wordint.UnshownError{Err: errors.New("x")}) {
		t.Fatal("用户没看到的错误要弹窗")
	}
	if !wordAlertNeeded(wordint.ErrAutomationDenied) || !wordAlertNeeded(wordint.ErrArchMismatch) {
		t.Fatal("权限和架构错误要弹窗")
	}
}
