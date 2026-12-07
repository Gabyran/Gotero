package app

import (
	"strings"
	"testing"
)

func TestMainWindowChromeMarginalia(t *testing.T) {
	oldSplit, oldStacked := splitPct, splitStackedPct
	t.Cleanup(func() { splitPct, splitStackedPct = oldSplit, oldStacked })

	a := testApp(t)
	tt := newV1Tester(t, a.mainTestView, 1400, 800)
	stepFrames(tt, 4)

	if tt.HasText("gotero") {
		t.Fatalf("toolbar should not show 'gotero'; texts=%v", tt.Texts())
	}

	var countItemsText int
	var hasScope, hasLibCap, hasNotes, hasAnns, hasAtts bool
	for _, txt := range tt.Texts() {
		switch txt {
		case "3 个条目":
			countItemsText++
		case "我的文库":
			hasScope = true
		case "文库":
			hasLibCap = true
		case "1 条笔记":
			hasNotes = true
		case "0 条批注":
			hasAnns = true
		case "1 个附件":
			hasAtts = true
		}
		if strings.Contains(txt, "3 个条目") && strings.Contains(txt, "笔记") {
			t.Fatalf("statusbar right side should not repeat item count: %q", txt)
		}
	}
	if !hasScope {
		t.Fatalf("missing scope name '我的文库' in %v", tt.Texts())
	}
	if !hasLibCap {
		t.Fatalf("missing sidebar caption '文库' in %v", tt.Texts())
	}
	if countItemsText != 2 {
		t.Fatalf("expected '3 个条目' twice (toolbar + statusbar left), got %d in %v", countItemsText, tt.Texts())
	}
	if !hasNotes || !hasAnns || !hasAtts {
		t.Fatalf("missing statusbar stats (notes=%v anns=%v atts=%v) in %v", hasNotes, hasAnns, hasAtts, tt.Texts())
	}

	// Verify scope title sits in the toolbar (below the top chrome) and caption sits in the 212px sidebar.
	topH := float32(0)
	var foundToolbarScope bool
	for _, info := range tt.AccessAll() {
		if info.Name == "我的文库" && info.Bounds.Y >= topH && info.Bounds.Y < topH+46 {
			foundToolbarScope = true
		}
		if info.Name == "3 个条目" && info.Bounds.Y > 770 && info.Bounds.X > 200 {
			t.Fatalf("statusbar repeated '3 个条目' on the right: %+v", info.Bounds)
		}
	}
	if !foundToolbarScope {
		t.Fatalf("toolbar scope '我的文库' not found in toolbar Y=[%.0f,%.0f)", topH, topH+46)
	}

	// Clicking a sidebar collection switches the item list.
	if err := tt.Click("诗歌"); err != nil {
		t.Fatalf("click sidebar collection: %v", err)
	}
	stepFrames(tt, 3)
	if a.sig().cur.Peek().kind != "coll" || a.sig().cur.Peek().name != "诗歌" || len(a.sig().items.Peek()) != 1 {
		t.Fatalf("after clicking collection: cur=%+v items=%d", a.sig().cur.Peek(), len(a.sig().items.Peek()))
	}

	// Clicking a system item ("未分类条目") and back to "我的文库".
	if err := tt.Click("未分类条目"); err != nil {
		t.Fatalf("click unfiled: %v", err)
	}
	stepFrames(tt, 2)
	if a.sig().cur.Peek().name != "未分类条目" || len(a.sig().items.Peek()) != 2 {
		t.Fatalf("after clicking unfiled: cur=%+v items=%d", a.sig().cur.Peek(), len(a.sig().items.Peek()))
	}

	// Dark mode renders cleanly without panics.
	tt.SetDark(true)
	stepFrames(tt, 3)
	if img := tt.Image(); img == nil {
		t.Fatal("dark mode produced nil image")
	}
}
