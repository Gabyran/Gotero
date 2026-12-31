package render

import (
	"testing"

	"gotero/internal/pdf/cos"
)

func TestTextCacheStaysWithinBudgetAndEmptiesOnClear(t *testing.T) {
	c := NewCache(0)
	c.markNoTextForm(cos.Ref{Num: 7})
	for page := uint64(0); page < 10; page++ {
		c.StoreText(page, page, 1<<20)
	}
	if pages, bytes := c.TextStats(); pages != 4 || bytes != 4<<20 {
		t.Fatalf("text cache holds %d pages, %d bytes; want 4 pages, 4 MiB", pages, bytes)
	}
	if _, ok := c.LookupText(5); ok {
		t.Fatal("oldest page survived eviction")
	}
	if got, ok := c.LookupText(9); !ok || got != uint64(9) {
		t.Fatalf("newest page = %v, %v", got, ok)
	}
	c.StoreText(9, "again", 1<<20)
	if pages, bytes := c.TextStats(); pages != 4 || bytes != 4<<20 {
		t.Fatalf("storing a page twice counted it twice: %d pages, %d bytes", pages, bytes)
	}
	c.Clear()
	if pages, bytes := c.TextStats(); pages != 0 || bytes != 0 || c.isNoTextForm(cos.Ref{Num: 7}) {
		t.Fatalf("Clear left %d pages, %d bytes, known-empty form %v", pages, bytes, c.isNoTextForm(cos.Ref{Num: 7}))
	}
}
