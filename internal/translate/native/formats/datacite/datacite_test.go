package datacite

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImport(t *testing.T) {
	nativetest.RunImportGolden(t, "Datacite_JSON")
}
