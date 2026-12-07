//go:build mygo_v0_pending

package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func headerLeft(t *testing.T, f *libFixture, label string) float32 {
	t.Helper()
	r, ok := f.tt.Find(label)
	if !ok {
		t.Fatalf("表头缺少 %q: %v", label, f.tt.Texts())
	}
	return r.X
}

func savedLayoutOrder(t *testing.T, a *App) []string {
	t.Helper()
	raw := a.st.Pref(tableLayoutPref, "")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var lay savedTableLayout
	if err := json.Unmarshal([]byte(raw), &lay); err != nil {
		t.Fatalf("表布局偏好 %q: %v", raw, err)
	}
	return lay.Order
}
