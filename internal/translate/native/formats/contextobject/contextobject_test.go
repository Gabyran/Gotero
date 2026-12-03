package contextobject

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportXMLContextObject(t *testing.T) {
	nativetest.RunImportGolden(t, "XML_ContextObject")
}
