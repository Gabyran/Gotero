package pubmedxml

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportPubMedXML(t *testing.T) {
	nativetest.RunImportGolden(t, "PubMed_XML")
}
