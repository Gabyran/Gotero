//go:build mygo_v0_pending

package app

import (
	"testing"
)

func menuTextIndex(texts []string, label string) int {
	for i := len(texts) - 1; i >= 0; i-- {
		if texts[i] == label {
			return i
		}
	}
	return -1
}

func assertMenuOrder(t *testing.T, texts []string, labels []string) {
	t.Helper()
	last := -1
	for _, label := range labels {
		i := menuTextIndex(texts, label)
		if i < 0 {
			t.Fatalf("menu lacks %q: %v", label, texts)
		}
		if i <= last {
			t.Fatalf("%q comes before the previous item: %v", label, labels)
		}
		last = i
	}
}
