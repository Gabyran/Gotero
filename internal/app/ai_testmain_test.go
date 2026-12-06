package app

import (
	"os"
	"testing"

	"gotero/internal/importer"
)

func TestMain(m *testing.M) {
	runDarwinTrayHelperIfRequested()
	detectExternalAI = func() []importer.ExternalAISource { return nil }
	os.Exit(m.Run())
}
