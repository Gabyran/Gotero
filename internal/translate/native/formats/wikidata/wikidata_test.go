package wikidata

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestExport(t *testing.T) {
	nativetest.RunExportGolden(t, "Wikidata_QuickStatements")
}
