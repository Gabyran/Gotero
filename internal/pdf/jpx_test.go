package pdf

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"testing"
)

func readPPM(t *testing.T, path string) (w, h int, pix []byte) {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(bytes.NewReader(data))
	var magic string
	var maxv int
	if _, err := fmt.Fscan(br, &magic, &w, &h, &maxv); err != nil || magic != "P6" {
		t.Fatalf("bad ppm %v", err)
	}
	br.ReadByte()
	pix = make([]byte, w*h*3)
	if _, err := br.Read(pix); err != nil {
		t.Fatal(err)
	}
	return w, h, pix
}
