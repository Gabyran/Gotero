package wos

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportGolden(t *testing.T) {
	nativetest.RunImportGolden(t, "Web_of_Science_Tagged")
}
