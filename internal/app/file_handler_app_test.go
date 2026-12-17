package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"gotero/internal/i18n"
)

func writeFakePDFViewer(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "opened.txt")
	if runtime.GOOS == "windows" {
		script := filepath.Join(dir, "fake-viewer.cmd")
		body := fmt.Sprintf("@echo off\r\n> \"%s\" <nul set /p=%%~1\r\n", out)
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return script, out
	}
	script := filepath.Join(dir, "fake-viewer.sh")
	tmpOut := out + ".tmp"
	escapedTmp := strings.ReplaceAll(tmpOut, "'", "'\"'\"'")
	escapedOut := strings.ReplaceAll(out, "'", "'\"'\"'")
	body := fmt.Sprintf("#!/bin/sh\nprintf '%%s' \"$1\" > '%s' && mv -f '%s' '%s'\n", escapedTmp, escapedTmp, escapedOut)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script, out
}

func waitRecordedPath(t *testing.T, recordFile string) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(recordFile)
		if err == nil && len(raw) > 0 {
			return strings.TrimSpace(string(raw))
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("custom PDF app did not record opened path in %s", recordFile)
	return ""
}

func TestPDFOpenWithCustomDefaultApp(t *testing.T) {
	a, _ := freshApp(t)
	pdfID, pdfPath := linkedAttachment(t, a, "paper.pdf", "application/pdf")

	var nativeOpened []int64
	var systemOpened []string
	a.openNative = func(id int64) { nativeOpened = append(nativeOpened, id) }
	a.openPath = func(p string) error { systemOpened = append(systemOpened, p); return nil }

	a.openAttachment(pdfID, "application/pdf")
	if len(nativeOpened) != 1 || nativeOpened[0] != pdfID {
		t.Fatalf("default PDF handler opened native=%v, want [%d]", nativeOpened, pdfID)
	}
	if len(systemOpened) != 0 {
		t.Fatalf("default PDF handler unexpectedly opened system=%v", systemOpened)
	}

	if err := a.st.SetPref(prefPDFHandler, "system"); err != nil {
		t.Fatal(err)
	}
	a.openAttachment(pdfID, "application/pdf")
	if len(systemOpened) != 1 || systemOpened[0] != pdfPath {
		t.Fatalf("system PDF handler opened %v, want [%q]", systemOpened, pdfPath)
	}
	if len(nativeOpened) != 1 {
		t.Fatalf("system PDF handler unexpectedly opened native=%v", nativeOpened)
	}

	viewer, recordFile := writeFakePDFViewer(t)
	if err := a.st.SetPref(prefPDFHandler, viewer); err != nil {
		t.Fatal(err)
	}
	a.openAttachment(pdfID, "application/pdf")
	if len(nativeOpened) != 1 {
		t.Fatalf("custom PDF app should not open native reader, got native=%v", nativeOpened)
	}
	if len(systemOpened) != 1 {
		t.Fatalf("custom PDF app should not open system default, got system=%v", systemOpened)
	}
	gotPath := waitRecordedPath(t, recordFile)
	wantAbs, err := filepath.Abs(pdfPath)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != wantAbs && gotPath != pdfPath {
		t.Fatalf("custom PDF app received %q, want %q", gotPath, wantAbs)
	}

	missingApp := filepath.Join(t.TempDir(), "MissingReader.app")
	if err := a.st.SetPref(prefPDFHandler, missingApp); err != nil {
		t.Fatal(err)
	}
	a.setStatus("")
	a.openAttachment(pdfID, "application/pdf")
	if len(nativeOpened) != 1 {
		t.Fatalf("missing custom app should not fall back to native reader, got native=%v", nativeOpened)
	}
	if len(systemOpened) != 1 {
		t.Fatalf("missing custom app should not fall back to system default, got system=%v", systemOpened)
	}
	if strings.TrimSpace(a.status) == "" {
		t.Fatal("missing custom app should report an error in status")
	}
}

func TestHandleURIOpenPDFUsesCustomDefaultApp(t *testing.T) {
	a, _ := freshApp(t)
	pdfID, pdfPath := linkedAttachment(t, a, "uri-paper.pdf", "application/pdf")
	key, err := a.st.ItemKey(pdfID)
	if err != nil {
		t.Fatal(err)
	}

	var nativeOpened []int64
	var systemOpened []string
	a.openNative = func(id int64) { nativeOpened = append(nativeOpened, id) }
	a.openPath = func(p string) error { systemOpened = append(systemOpened, p); return nil }

	viewer, recordFile := writeFakePDFViewer(t)
	if err := a.st.SetPref(prefPDFHandler, viewer); err != nil {
		t.Fatal(err)
	}

	if err := a.HandleURI("gotero://open-pdf/library/items/" + key); err != nil {
		t.Fatalf("HandleURI open-pdf with custom app failed: %v", err)
	}
	if len(nativeOpened) != 0 || len(systemOpened) != 0 {
		t.Fatalf("HandleURI open-pdf bypassed custom app: native=%v system=%v", nativeOpened, systemOpened)
	}
	gotPath := waitRecordedPath(t, recordFile)
	wantAbs, err := filepath.Abs(pdfPath)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != wantAbs && gotPath != pdfPath {
		t.Fatalf("HandleURI custom PDF app received %q, want %q", gotPath, wantAbs)
	}
}

func TestSettingsReaderPDFHandlerVisibleAndChooseCustomApp(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	a := st2cApp(t)
	a.set.pane = paneReader
	tt := newV1Tester(t, a.settingsView, 760, 1400)
	tt.Frame()

	if !tt.HasText("PDF 打开方式") {
		t.Fatalf("PDF 打开方式 must be directly visible in reader settings without expanding other files: %v", tt.Texts())
	}

	if err := clickPopUp(tt, "PDF 打开方式"); err != nil {
		t.Fatalf("open PDF handler select: %v", err)
	}
	for _, want := range []string{"Gotero 阅读器", "系统默认", "选择应用…"} {
		if !tt.HasText(want) {
			t.Fatalf("PDF handler menu missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("系统默认"); err != nil {
		t.Fatalf("select 系统默认: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefPDFHandler, ""); got != "system" {
		t.Fatalf("prefPDFHandler = %q, want system", got)
	}

	var gotDlgOpts mygo.OpenDialogOptions
	dlgCalls := 0
	pickResult := []string{"/Applications/PDF Expert.app"}
	a.imp.openDlg = func(o mygo.OpenDialogOptions) ([]string, error) {
		dlgCalls++
		gotDlgOpts = o
		return pickResult, nil
	}

	if err := clickPopUp(tt, "PDF 打开方式"); err != nil {
		t.Fatalf("reopen PDF handler select: %v", err)
	}
	if err := tt.Click("选择应用…"); err != nil {
		t.Fatalf("click 选择应用…: %v", err)
	}
	tt.Frame()
	tt.Frame()

	if dlgCalls != 1 {
		t.Fatalf("openDlg calls = %d, want 1", dlgCalls)
	}
	if strings.TrimSpace(gotDlgOpts.Title) == "" {
		t.Fatal("openDlg title should not be empty")
	}
	if runtime.GOOS == "darwin" {
		if len(gotDlgOpts.Filters) == 0 || len(gotDlgOpts.Filters[0].Extensions) == 0 || gotDlgOpts.Filters[0].Extensions[0] != "app" {
			t.Fatalf("darwin app picker filters = %+v, want .app filter", gotDlgOpts.Filters)
		}
	}
	if runtime.GOOS == "windows" {
		if len(gotDlgOpts.Filters) == 0 || len(gotDlgOpts.Filters[0].Extensions) == 0 || gotDlgOpts.Filters[0].Extensions[0] != "exe" {
			t.Fatalf("windows app picker filters = %+v, want .exe filter", gotDlgOpts.Filters)
		}
	}
	if got := a.st.Pref(prefPDFHandler, ""); got != "/Applications/PDF Expert.app" {
		t.Fatalf("prefPDFHandler = %q, want /Applications/PDF Expert.app", got)
	}
	if !tt.HasText("PDF Expert") {
		t.Fatalf("selected custom app name missing in UI: %v", tt.Texts())
	}
	if !tt.HasText("/Applications/PDF Expert.app") {
		t.Fatalf("selected custom app path description missing in UI: %v", tt.Texts())
	}

	pickResult = nil
	if err := clickPopUp(tt, "PDF 打开方式"); err != nil {
		t.Fatalf("open PDF handler select for cancel: %v", err)
	}
	if err := tt.Click("选择应用…"); err != nil {
		t.Fatalf("click 选择应用… for cancel: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if got := a.st.Pref(prefPDFHandler, ""); got != "/Applications/PDF Expert.app" {
		t.Fatalf("cancelling picker changed prefPDFHandler to %q", got)
	}
	if !tt.HasText("PDF Expert") {
		t.Fatalf("cancelling picker lost PDF Expert label: %v", tt.Texts())
	}

	pickResult = []string{`C:\Program Files\SumatraPDF\SumatraPDF.exe`}
	if err := clickPopUp(tt, "PDF 打开方式"); err != nil {
		t.Fatalf("open PDF handler select for second app: %v", err)
	}
	if err := tt.Click("选择应用…"); err != nil {
		t.Fatalf("click 选择应用… for second app: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if got := a.st.Pref(prefPDFHandler, ""); got != `C:\Program Files\SumatraPDF\SumatraPDF.exe` {
		t.Fatalf("prefPDFHandler = %q, want SumatraPDF.exe path", got)
	}
	if !tt.HasText("SumatraPDF") {
		t.Fatalf("Windows .exe custom app name missing in UI: %v", tt.Texts())
	}

	if err := clickPopUp(tt, "PDF 打开方式"); err != nil {
		t.Fatalf("open PDF handler select to reset: %v", err)
	}
	if err := tt.Click("Gotero 阅读器"); err != nil {
		t.Fatalf("select Gotero 阅读器: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefPDFHandler, ""); got != "" {
		t.Fatalf("prefPDFHandler = %q, want empty", got)
	}
	if tt.HasText(`C:\Program Files\SumatraPDF\SumatraPDF.exe`) {
		t.Fatalf("custom app path description should disappear when switched back to built-in reader: %v", tt.Texts())
	}
}

func TestSettingsReaderPDFHandlerEnglishLocale(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := st2cApp(t)
	a.set.pane = paneReader
	tt := newV1Tester(t, a.settingsView, 760, 1400)
	tt.Frame()

	if !tt.HasText("PDF Handler") {
		t.Fatalf("en-US reader pane missing PDF Handler: %v", tt.Texts())
	}
	if err := clickPopUp(tt, "PDF Handler"); err != nil {
		t.Fatalf("open PDF Handler popup in en-US: %v", err)
	}
	for _, want := range []string{"Gotero Reader", "System Default", "Choose Application…"} {
		if !tt.HasText(want) {
			t.Fatalf("en-US PDF Handler menu missing %q: %v", want, tt.Texts())
		}
	}
}
