//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo"
)

func menuLabels(items []*mygo.MenuItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it.Type == mygo.MenuItemSeparator {
			out = append(out, "-")
			continue
		}
		out = append(out, it.Label)
	}
	return out
}

func editMenuRotateBlock(t *testing.T, items []*mygo.MenuItem) []*mygo.MenuItem {
	t.Helper()
	for i, it := range items {
		if it.Label != "逆时针旋转" {
			continue
		}
		if i == 0 || i+2 >= len(items) || items[i+1].Label != "顺时针旋转" {
			t.Fatalf("编辑菜单的旋转项不成组：%v", menuLabels(items))
		}
		if items[i-1].Type != mygo.MenuItemSeparator {
			t.Fatalf("旋转项上方没有分隔符：%v", menuLabels(items))
		}
		return []*mygo.MenuItem{items[i-1], it, items[i+1]}
	}
	t.Fatalf("编辑菜单缺少逆时针旋转：%v", menuLabels(items))
	return nil
}

func editMenuRotateCheck(t *testing.T, items []*mygo.MenuItem, visible bool) {
	t.Helper()
	labels := []string{"分隔符", "逆时针旋转", "顺时针旋转"}
	for n, it := range editMenuRotateBlock(t, items) {
		if it.IsVisible() != visible {
			if visible {
				t.Fatalf("PDF 阅读器里“%s”不应隐藏", labels[n])
			}
			t.Fatalf("没有 PDF 阅读器时“%s”应隐藏", labels[n])
		}
	}
}
