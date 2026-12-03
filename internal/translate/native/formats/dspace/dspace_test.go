package dspace

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportDSpaceIntermediateMetadata(t *testing.T) {
	nativetest.RunImportGolden(t, "DSpace_Intermediate_Metadata")
}
