//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCreateBibLocaleChangesOutput(t *testing.T) {
	a := prefsTestApp(t)
	ctx := context.Background()
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	id := saveArticle(t, a)
	items, err := a.copyItems(ctx, []int64{id})
	if err != nil {
		t.Fatal(err)
	}
	svc := quickCopyTestService(a)
	apa := bundledStyleID(t, a, "/apa")
	en, err := a.createBibWith(ctx, svc, items, apa, "en-US", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(en.Text, "&") {
		t.Fatalf("en-US bibliography lacks &: %q", en.Text)
	}
	zh, err := a.createBibWith(ctx, svc, items, apa, "zh-CN", false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(zh.Text, "&") || !strings.Contains(zh.Text, "和") {
		t.Fatalf("zh-CN bibliography keeps the latin delimiter: %q", zh.Text)
	}
	gb := bundledStyleID(t, a, "/china-national-standard-gb-t-7714-2015-numeric")
	locked, err := a.createBibWith(ctx, svc, items, gb, "en-US", false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(locked.Text, "&") || !strings.Contains(locked.Text, "和") {
		t.Fatalf("style with its own locale followed the chosen one: %q", locked.Text)
	}
}

func openCreateBibDialog(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	if err := tt.RightClick("Cuaderno de pruebas"); err != nil {
		t.Fatal(err)
	}
	if err := choosePopover(tt, "用所选条目创建参考文献表…"); err != nil {
		t.Fatal(err, tt.Texts())
	}
}
