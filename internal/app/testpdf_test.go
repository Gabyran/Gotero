package app

import (
	"os"
	"path/filepath"
	"testing"
)

func testPDFBytes(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "recognize", "testdata", "plain.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
