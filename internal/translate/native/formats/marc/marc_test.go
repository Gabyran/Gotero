package marc

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportMARC(t *testing.T) {
	nativetest.RunImportGolden(t, "MARC")
}

func TestImportMARCXML(t *testing.T) {
	nativetest.RunImportGolden(t, "MARCXML")
}
