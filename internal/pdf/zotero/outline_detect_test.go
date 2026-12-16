package zotero

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"gotero/internal/pdf/text"
)

func TestParseTOCChinese(t *testing.T) {
	lines := []string{
		"前言 ................................... iv",
		"第一章 总论 ............................... 1",
		"  第一节 缘起 ............................. 3",
		"  第二节 方法 ............................. 7",
		"第二章 结果 .............................. 15",
	}
	want := []TOCEntry{
		{Title: "前言", Level: 1, PrintedPage: -4},
		{Title: "第一章 总论", Level: 1, PrintedPage: 1},
		{Title: "第一节 缘起", Level: 2, PrintedPage: 3},
		{Title: "第二节 方法", Level: 2, PrintedPage: 7},
		{Title: "第二章 结果", Level: 1, PrintedPage: 15},
	}
	if got := ParseTOC(lines); !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseTOC = %s, want %s", dumpTOC(got), dumpTOC(want))
	}
}

func TestParseTOCSpanishEnglish(t *testing.T) {
	lines := []string{
		"Capítulo 1 Introducción ....................... 1",
		"Capítulo 2 Método ............................. 9",
		"Chapter 3 Results ............................ 21",
		"1.1 Modelo base .............................. 10",
		"1.1.1 Detalle ................................ 11",
	}
	want := []int{1, 1, 1, 2, 3}
	got := ParseTOC(lines)
	if len(got) != len(want) {
		t.Fatalf("ParseTOC = %s, want %d entries", dumpTOC(got), len(want))
	}
	for i, e := range got {
		if e.Level != want[i] {
			t.Errorf("entry %q level = %d, want %d", e.Title, e.Level, want[i])
		}
	}
}

func TestBestPageOffsetPhysicalAhead(t *testing.T) {
	entries := []TOCEntry{
		{Title: "第一章 总论", Level: 1, PrintedPage: 1},
		{Title: "第二章 方法", Level: 1, PrintedPage: 7},
		{Title: "第三章 结果", Level: 1, PrintedPage: 15},
	}
	text := map[int]string{
		12: "第 一 章 总 论 的 正 文",
		18: "第 二 章 方 法 的 正 文",
		26: "第 三 章 结 果 的 正 文",
	}
	got := BestPageOffset(entries, 60, func(i int) string { return text[i] })
	if got != 12 {
		t.Fatalf("BestPageOffset = %d, want 12", got)
	}
	if items := TOCOutline(entries, got, 60); len(items) != 3 || items[0].Location.Position.PageIndex != 12 {
		t.Fatalf("TOCOutline = %s", dumpOutline(items))
	}
}

func TestDetectOutlineEnglishPaper(t *testing.T) {
	doc := openFixture(t, "en")
	items, err := DetectOutline(context.Background(), doc)
	if err != nil {
		t.Fatal(err)
	}
	var arch *OutlineItem
	var walk func(its []OutlineItem)
	walk = func(its []OutlineItem) {
		for i := range its {
			if strings.Contains(its[i].Title, "arXiv") || strings.Contains(its[i].Title, "Provided proper") {
				t.Errorf("noise in outline: %q", its[i].Title)
			}
			if its[i].Title == "3 Model Architecture" {
				arch = &its[i]
			}
			walk(its[i].Items)
		}
	}
	walk(items)
	if arch == nil {
		t.Fatalf("no Model Architecture chapter: %s", dumpOutline(items))
	}
	for _, prefix := range []string{"3.1", "3.2"} {
		found := false
		for _, sub := range arch.Items {
			if strings.HasPrefix(sub.Title, prefix) {
				found = true
			}
		}
		if !found {
			t.Errorf("%q missing under 3 Model Architecture: %s", prefix, dumpOutline(arch.Items))
		}
	}
	top := map[string]bool{}
	for _, it := range items {
		top[it.Title] = true
	}
	if !top["References"] {
		t.Errorf("References is not top-level: %s", dumpOutline(items))
	}
}

func TestDetectOutlineKeepsChapterAlsoUsedAsRunningHeader(t *testing.T) {
	views := make([][4]float64, 6)
	lines := make([][]detectLine, 6)
	for i := range views {
		views[i] = [4]float64{0, 0, 600, 800}
		lines[i] = []detectLine{mkLine(10, 400, 100, 500, strings.Repeat("bodyword ", 30), false)}
	}
	lines[1] = append(lines[1], mkLine(14, 400, 100, 400, "第一章 总论", false))
	for i := 2; i <= 5; i++ {
		lines[i] = append(lines[i], mkLine(14, 790, 100, 400, "第一章 总论", false))
	}
	items := outlineFromLines(lines, views)
	count := 0
	page := -1
	var walk func(its []OutlineItem)
	walk = func(its []OutlineItem) {
		for _, it := range its {
			if strings.Contains(it.Title, "第一章 总论") {
				count++
				page = it.Location.Position.PageIndex
			}
			walk(it.Items)
		}
	}
	walk(items)
	if count != 1 || page != 1 {
		t.Fatalf("count=%d page=%d, want one entry on page 1: %s", count, page, dumpOutline(items))
	}
}

func TestDetectOutlineDropsParagraphs(t *testing.T) {
	views := [][4]float64{{0, 0, 600, 800}}
	lines := [][]detectLine{{
		mkLine(10, 760, 100, 500, strings.Repeat("bodyword ", 30), false),
		mkLine(20, 700, 100, 400, "这是第一行", false),
		mkLine(20, 675, 100, 400, "这是第二行", false),
		mkLine(20, 650, 100, 400, "这是第三行", false),
		mkLine(20, 500, 100, 400, "这是甲段", false),
		mkLine(20, 475, 100, 400, "这是乙段", false),
	}}
	items := outlineFromLines(lines, views)
	if len(items) != 1 {
		t.Fatalf("outline = %s, want a single merged entry", dumpOutline(items))
	}
	if got := items[0].Title; got != "这是甲段这是乙段" {
		t.Fatalf("merged title = %q", got)
	}
}

func TestDetectLinesSplitsColumns(t *testing.T) {
	var chars []text.Char
	chars = append(chars, mkChars("Results", 12, 700, 50, true)...)
	chars = append(chars, mkChars("plain body text", 12, 700, 400, false)...)
	lines := detectLines(chars)
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2: %+v", len(lines), lines)
	}
	if !strings.Contains(lines[0].text, "Results") || !strings.Contains(lines[1].text, "body") {
		t.Fatalf("lines = %q | %q", lines[0].text, lines[1].text)
	}
}

func mkLine(size, baseline, x0, x1 float64, s string, bold bool) detectLine {
	l := detectLine{
		size:     size,
		baseline: baseline,
		rect:     [4]float64{x0, baseline - size*0.8, x1, baseline + size*0.2},
		text:     s,
		bold:     bold,
	}
	for _, r := range s {
		if !unicode.IsSpace(r) {
			l.chars++
			if bold {
				l.boldChars++
			}
		}
	}
	return l
}

func mkChars(s string, size, baseline, x0 float64, bold bool) []text.Char {
	out := make([]text.Char, 0, len(s))
	x := x0
	for _, r := range s {
		w := size * 0.5
		out = append(out, text.Char{
			C:        string(r),
			Rect:     [4]float64{x, baseline - size*0.8, x + w, baseline + size*0.2},
			FontSize: size,
			Baseline: baseline,
			Bold:     bold,
			FontName: "Test-Bold",
		})
		x += w
	}
	return out
}

func dumpTOC(entries []TOCEntry) string {
	var b strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&b, "%d/%d:%q ", e.Level, e.PrintedPage, e.Title)
	}
	return b.String()
}

func dumpOutline(items []OutlineItem) string {
	var b strings.Builder
	var walk func(its []OutlineItem, depth int)
	walk = func(its []OutlineItem, depth int) {
		for _, it := range its {
			page := -1
			if it.Location != nil {
				page = it.Location.Position.PageIndex
			}
			fmt.Fprintf(&b, "\n%s%d:%q", strings.Repeat("  ", depth), page, it.Title)
			walk(it.Items, depth+1)
		}
	}
	walk(items, 0)
	return b.String()
}

func TestDetectOutlineOCRLayerIgnoresLineHeightNoise(t *testing.T) {
	line := func(y, size float64, s string) detectLine {
		return detectLine{baseline: y, size: size, rect: [4]float64{60, y, 500, y + size}, text: s, chars: len([]rune(s)), ocr: true}
	}
	var page []detectLine
	page = append(page, line(700, 24.5, "第一章 爆炸文学的起源"))
	y := 660.0
	for i := 0; i < 400; i++ {
		size := []float64{11, 11, 11, 12.5, 14.5, 16}[i%6]
		page = append(page, line(y, size, "鲁尔福的叙述打破了生者与死者之间的界线时间在其中失去了顺序"))
		y -= 0.1
	}
	next := []detectLine{line(700, 26, "第二章 结语")}
	view := [4]float64{0, 0, 595, 842}
	items := outlineFromLines([][]detectLine{page, next}, [][4]float64{view, view})
	if len(items) != 2 || items[0].Title != "第一章 爆炸文学的起源" || items[1].Title != "第二章 结语" {
		t.Fatalf("items = %+v", items)
	}
}

func TestParseTOCOCRLeaderDots(t *testing.T) {
	got := ParseTOC([]string{"第一章 爆炸文学的起源 ・・・・・・・ 1", "第二章 结语 ．．．．．．． 25"})
	if len(got) != 2 || got[0].Title != "第一章 爆炸文学的起源" || got[0].PrintedPage != 1 || got[1].PrintedPage != 25 {
		t.Fatalf("entries = %+v", got)
	}
}

func TestParseTOCRomanHomoglyphs(t *testing.T) {
	lines := []string{
		"Preface .................................. \u0456x",
		"Foreword ................................. \u0406\u0425",
		"Acknowledgments .......................... \u03bdii",
		"Introduction ............................. 1",
	}
	want := []TOCEntry{
		{Title: "Preface", Level: 1, PrintedPage: -9},
		{Title: "Foreword", Level: 1, PrintedPage: -9},
		{Title: "Acknowledgments", Level: 1, PrintedPage: -7},
		{Title: "Introduction", Level: 1, PrintedPage: 1},
	}
	if got := ParseTOC(lines); !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseTOC = %s, want %s", dumpTOC(got), dumpTOC(want))
	}
}

func TestParseTOCWatermarksBetweenTitleAndPage(t *testing.T) {
	lines := []string{
		"CONTENTS",
		"The Best Magic Site",
		"Preface",
		"\u0456x",
		"Oil Strike",
		"example.com 91",
		"Traveling Together",
		"The Best Magic Site",
		"122",
		"www.example.org",
		"Final Routine",
		"150",
	}
	want := []TOCEntry{
		{Title: "Preface", Level: 1, PrintedPage: -9},
		{Title: "Oil Strike", Level: 1, PrintedPage: 91},
		{Title: "Traveling Together", Level: 1, PrintedPage: 122},
		{Title: "Final Routine", Level: 1, PrintedPage: 150},
	}
	if got := ParseTOC(lines); !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseTOC = %s, want %s", dumpTOC(got), dumpTOC(want))
	}
}

func TestParseTOCAllCapsHierarchyAndIndent(t *testing.T) {
	lines := []string{
		"PREFACE .................................. ix",
		"PART ONE: FUNDAMENTALS ................... 1",
		"Basic Handling ........................... 3",
		"  Palm Variation ......................... 7",
		"  Double Lift ............................ 12",
		"SECTION: ADVANCED WORK ................... 45",
		"Oil Strike ............................... 91",
		"  Sub Variation .......................... 95",
	}
	want := []TOCEntry{
		{Title: "PREFACE", Level: 1, PrintedPage: -9},
		{Title: "PART ONE: FUNDAMENTALS", Level: 1, PrintedPage: 1},
		{Title: "Basic Handling", Level: 2, PrintedPage: 3},
		{Title: "Palm Variation", Level: 3, PrintedPage: 7},
		{Title: "Double Lift", Level: 3, PrintedPage: 12},
		{Title: "SECTION: ADVANCED WORK", Level: 1, PrintedPage: 45},
		{Title: "Oil Strike", Level: 2, PrintedPage: 91},
		{Title: "Sub Variation", Level: 3, PrintedPage: 95},
	}
	if got := ParseTOC(lines); !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseTOC = %s, want %s", dumpTOC(got), dumpTOC(want))
	}
}

func TestParseTOCMissingPageOnSectionHeader(t *testing.T) {
	lines := []string{
		"PART ONE: BASICS ......................... 1",
		"Oil Strike ............................... 91",
		"TOQUE: ADVANCED CARD WORK",
		"Traveling Together ....................... 122",
		"Double Lift .............................. 130",
		"TRAILING UNPAGED HEADING",
	}
	want := []TOCEntry{
		{Title: "PART ONE: BASICS", Level: 1, PrintedPage: 1},
		{Title: "Oil Strike", Level: 2, PrintedPage: 91},
		{Title: "TOQUE: ADVANCED CARD WORK", Level: 1, PrintedPage: 122},
		{Title: "Traveling Together", Level: 2, PrintedPage: 122},
		{Title: "Double Lift", Level: 2, PrintedPage: 130},
	}
	if got := ParseTOC(lines); !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseTOC = %s, want %s", dumpTOC(got), dumpTOC(want))
	}
}

func TestBestPageOffsetCaseInsensitive(t *testing.T) {
	entries := []TOCEntry{
		{Title: "Oil Strike", Level: 2, PrintedPage: 91},
		{Title: "Traveling Together", Level: 2, PrintedPage: 122},
		{Title: "Final Routine", Level: 2, PrintedPage: 150},
	}
	text := map[int]string{
		100: "OIL STRIKE A CLASSIC ROUTINE",
		131: "TRAVELING TOGETHER OPENING PHASE",
		159: "FINAL ROUTINE CLOSING SEQUENCE",
	}
	got := BestPageOffset(entries, 180, func(i int) string { return text[i] })
	if got != 10 {
		t.Fatalf("BestPageOffset = %d, want 10", got)
	}
}
