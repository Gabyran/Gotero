package unixref

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportCrossrefUnixrefXML(t *testing.T) {
	nativetest.RunImportGolden(t, "Crossref_Unixref_XML")
}
