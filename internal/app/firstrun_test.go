//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"
)

func TestFreshLibraryHasBundledCitationStyle(t *testing.T) {
	a := prefsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	style, err := a.st.Get(ctx, defaultQuickStyle)
	if err != nil {
		t.Fatalf("default style %s missing: %v", defaultQuickStyle, err)
	}
	if !style.HasBibliography {
		t.Fatal("default style has no bibliography")
	}
	if style.XML == "" {
		t.Fatal("default style has no CSL source")
	}
	styles, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(styles) == 0 {
		t.Fatal("no styles were installed")
	}
	if f := a.quickCopyFormat(ctx); f.style != defaultQuickStyle {
		t.Fatalf("quick copy style %q want %q", f.style, defaultQuickStyle)
	}
}
