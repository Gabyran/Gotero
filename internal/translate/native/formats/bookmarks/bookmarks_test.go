package bookmarks

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImport(t *testing.T) {
	nativetest.RunImportGolden(t, "Bookmarks")
}

func TestExport(t *testing.T) {
	nativetest.RunExportGolden(t, "Bookmarks")
}
