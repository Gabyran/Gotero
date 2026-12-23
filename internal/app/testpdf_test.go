package app

import (
	"os"
	"path/filepath"
	gosync "sync"
	"testing"
)

var (
	testPDFOnce gosync.Once
	testPDFData []byte
	testPDFErr  error
)

func testPDFBytes(t *testing.T) []byte {
	t.Helper()
	testPDFOnce.Do(func() {
		testPDFData, testPDFErr = os.ReadFile(filepath.Join("..", "recognize", "testdata", "plain.pdf"))
	})
	if testPDFErr != nil {
		t.Fatal(testPDFErr)
	}
	return testPDFData
}
