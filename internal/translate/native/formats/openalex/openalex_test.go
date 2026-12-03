package openalex

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImport(t *testing.T) {
	nativetest.RunImportGolden(t, "OpenAlex_JSON")
}
