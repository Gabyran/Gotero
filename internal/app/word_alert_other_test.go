//go:build !darwin && mygo_v0_pending

package app

import (
	"errors"
	"testing"

	"gotero/internal/wordint"
)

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
}
