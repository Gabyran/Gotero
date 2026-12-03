package mets

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportMETS(t *testing.T) {
	nativetest.RunImportGolden(t, "METS")
}
