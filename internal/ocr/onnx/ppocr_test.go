package onnx

import (
	"context"
	"image"
	"image/draw"
	_ "image/png"
	"os"
	"strings"
	"testing"
	"time"
)

func TestExtractTextBoxesSynthetic(t *testing.T) {
	w, h := 64, 64
	prob := make([]float32, w*h)
	for y := 10; y < 18; y++ {
		for x := 8; x < 48; x++ {
			prob[y*w+x] = 0.9
		}
	}
	for y := 36; y < 44; y++ {
		for x := 12; x < 52; x++ {
			prob[y*w+x] = 0.85
		}
	}
	boxes := extractTextBoxes(prob, w, h, 640, 640, 0.3, 0.5, 1.6)
	if len(boxes) != 2 {
		t.Fatalf("got %d boxes (%v), want 2", len(boxes), boxes)
	}
	if boxes[0].Min.Y >= boxes[1].Min.Y {
		t.Fatalf("boxes not sorted top-to-bottom: %v", boxes)
	}
}

func TestDecodeCTCLine(t *testing.T) {
	vocab := parseVocab("A\nB\n中\n文")
	classes := len(vocab)
	steps := 8
	logits := make([]float32, steps*classes)
	// Sequence: A, A (dup), blank, B, space, 中, 文, blank
	seq := []int{1, 1, 0, 2, len(vocab) - 1, 3, 4, 0}
	for step, idx := range seq {
		logits[step*classes+idx] = 0.95
	}
	line, ok := decodeCTCLine(logits, steps, classes, vocab, image.Rect(100, 200, 500, 240), 1.0)
	if !ok {
		t.Fatal("decodeCTCLine returned false")
	}
	if line.Text != "AB 中文" {
		t.Fatalf("text = %q, want %q", line.Text, "AB 中文")
	}
	if len(line.Words) != 3 {
		t.Fatalf("words = %+v, want 3 (AB, 中, 文)", line.Words)
	}
	if line.Words[0].Text != "AB" || line.Words[1].Text != "中" || line.Words[2].Text != "文" {
		t.Fatalf("word texts = %+v", line.Words)
	}
}

func TestPPOCRv5RealONNXIntegration(t *testing.T) {
	rtLib := os.Getenv("GOTERO_TEST_ORT_LIB")
	detPath := os.Getenv("GOTERO_TEST_DET_ONNX")
	recPath := os.Getenv("GOTERO_TEST_REC_ONNX")
	imgPath := os.Getenv("GOTERO_TEST_IMG")
	if rtLib == "" || detPath == "" || recPath == "" || imgPath == "" {
		t.Skip("set GOTERO_TEST_ORT_LIB, GOTERO_TEST_DET_ONNX, GOTERO_TEST_REC_ONNX, GOTERO_TEST_IMG to run real ONNX integration test")
	}

	eng, err := OpenEngine(EngineOptions{
		RuntimePath: rtLib,
		DetPath:     detPath,
		RecPath:     recPath,
		Threads:     4,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	f, err := os.Open(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	decoded, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := decoded.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), decoded, b.Min, draw.Src)

	t0 := time.Now()
	lines, err := eng.Recognize(context.Background(), rgba)
	dt := time.Since(t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 {
		t.Fatal("recognized 0 lines")
	}
	var all strings.Builder
	for i, l := range lines {
		all.WriteString(l.Text)
		all.WriteByte('\n')
		if i < 6 {
			t.Logf("line[%d] conf=%.2f box=%v text=%q", i, l.Confidence, l.Bounds, l.Text)
		}
	}
	t.Logf("Pure-Go purego ONNX PP-OCRv5: %d lines in %v", len(lines), dt.Round(time.Millisecond))
	if want := os.Getenv("GOTERO_TEST_EXPECT"); want != "" && !strings.Contains(all.String(), want) {
		t.Fatalf("output missing %q:\n%s", want, all.String())
	}
}
