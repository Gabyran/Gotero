package medline

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportGolden(t *testing.T) {
	nativetest.RunImportGolden(t, "MEDLINE_nbib")
}
