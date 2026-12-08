package app

import (
	"slices"
	"strings"
	"testing"
	"unicode"

	"gotero/internal/i18n"
)

func wp4ContainsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func wp4AssertNoHan(t *testing.T, area string, texts []string) {
	t.Helper()
	for _, txt := range texts {
		if wp4ContainsHan(txt) {
			t.Fatalf("%s leaked Han text %q in en-US locale (all: %v)", area, txt, texts)
		}
	}
}

func wp4AssertHas(t *testing.T, area string, texts []string, wants ...string) {
	t.Helper()
	joined := strings.Join(texts, "\n")
	for _, w := range wants {
		if !slices.Contains(texts, w) && !strings.Contains(joined, w) {
			t.Fatalf("%s missing %q in en-US locale; texts=%v", area, w, texts)
		}
	}
}

func TestUXWP4EnUSLocalizationCoverage(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	t.Run("vocab", func(t *testing.T) {
		a := emptyApp(t)
		a.vocabReload()
		tt := newV1Tester(t, a.vocabView, 980, 680)
		tt.Frame()
		texts := tt.Texts()
		wp4AssertHas(t, "vocab", texts,
			"Vocabulary", "Export CSV", "Export Anki TSV",
			"Vocabulary List", "Review", "Select All", "Clear Selection",
			`No vocabulary yet. Select text in the reader and click "Add to Vocabulary".`,
		)
		a.vocabSig().tab.Set(1)
		tt.Frame()
		rtexts := tt.Texts()
		wp4AssertHas(t, "vocab-review", rtexts, "No vocabulary due for review today.", "Restart Review")
		wp4AssertNoHan(t, "vocab", append(texts, rtexts...))
	})

	t.Run("matrix", func(t *testing.T) {
		a := emptyApp(t)
		one := putBook(t, a, "First Book", "Author One", "2001")
		two := putBook(t, a, "Second Book", "Author Two", "2002")
		ids := []int64{savedItemID(t, a, one.Key), savedItemID(t, a, two.Key)}
		if !a.matrixLoad(ids) {
			t.Fatal("matrix did not load")
		}
		tt := newV1Tester(t, a.matrixView, 1080, 680)
		for range 3 {
			tt.Frame()
		}
		texts := tt.Texts()
		wp4AssertHas(t, "matrix", texts,
			"Literature Matrix", "Items", "Title", "Creators", "Year",
			"Add Column", "Rename Column", "Delete Column",
			"Export CSV…", "Export Markdown…",
		)
		wp4AssertNoHan(t, "matrix", texts)
	})

	t.Run("flow_reader", func(t *testing.T) {
		r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", nil, nil)
		r.setSideOpen(true)
		r.setSideTab(1)
		tt := newV1Tester(t, r.view, 1000, 700)
		flowSettle(tt, 6)
		texts := tt.Texts()
		wp4AssertHas(t, "flow_reader", texts,
			"Find Options",
			"No annotations yet",
			"Select text or use annotation tools from the toolbar",
		)

		r.query = "zzznomatch"
		if got := r.hitLabel(); got != "Not found" {
			t.Fatalf("flow hitLabel = %q, want %q", got, "Not found")
		}
		if got := annotKindName("highlight"); got != "Highlight" {
			t.Fatalf("annotKindName(highlight) = %q, want Highlight", got)
		}
	})

	t.Run("tabs_manager", func(t *testing.T) {
		a, ids := tabsApp(t, 2)
		for _, id := range ids {
			a.openTab(id)
		}
		tt := newV1Tester(t, a.tabManagerView, 720, 560)
		wp3bSettle(tt, 3)
		texts := tt.Texts()
		wp4AssertHas(t, "tabs_manager", texts,
			"0 selected", "Select All", "Clear Selection",
			"New Group", "Close Selected", "Switch",
		)
		wp4AssertNoHan(t, "tabs_manager", texts)
	})

	t.Run("tag_ops", func(t *testing.T) {
		a, _ := freshApp(t)
		a.srch.tagOp.autoAsk = true
		a.srch.tagOp.autoCount = 2
		tt := newV1Tester(t, a.tagselDialogs, 480, 320)
		tt.Frame()
		texts := tt.Texts()
		wp4AssertHas(t, "tag_ops-auto", texts,
			"Delete Automatic Tags",
			"Are you sure you want to delete 2 automatic tags in this library?",
			"Cancel", "OK",
		)
		wp4AssertNoHan(t, "tag_ops-auto", texts)

		a2, _ := freshApp(t)
		a2.srch.tp.qt.open = true
		a2.srch.tp.qt.sig().open.Set(true)
		qt := newV1Tester(t, a2.tagselDialogs, 480, 360)
		qt.Frame()
		qtexts := qt.Texts()
		wp4AssertHas(t, "tag_ops-quick", qtexts,
			"Tag Selected Items",
			"Up/Down to select, Enter to confirm",
			"Close",
		)
		wp4AssertNoHan(t, "tag_ops-quick", qtexts)
	})
}
