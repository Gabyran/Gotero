package cos

import (
	"path/filepath"
)

func testdata(name string) string {
	return filepath.Join("..", "..", "reader", "testdata", name)
}
