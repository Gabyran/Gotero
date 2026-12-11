package nreader

import (
	"encoding/json"
	"testing"
)

func TestInkPositionJSONDefaultWidth(t *testing.T) {
	raw := InkPositionJSON(0, [][]Point{{{X: 10, Y: 20}, {X: 30, Y: 40}}}, 800)
	var ip InkPosition
	if err := json.Unmarshal(raw, &ip); err != nil {
		t.Fatal(err)
	}
	if ip.Width != 0.5 {
		t.Fatalf("InkPositionJSON default width = %v, want 0.5", ip.Width)
	}
}
