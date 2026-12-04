package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOCRModelStatusAndUse(t *testing.T) {
	ocrTNoGUI(t)
	data := t.TempDir()
	e, stdout, stderr := ocrTEnv(t, data)

	if code := ocrTRun(t, e, "model", "status", "--json"); code != 0 {
		t.Fatalf("status exit %d, stderr %s", code, stderr)
	}
	var st ocrModelStatusOutput
	if err := json.Unmarshal(stdout.Bytes(), &st); err != nil {
		t.Fatalf("json %s: %v", stdout, err)
	}
	if len(st.Packs) < 2 {
		t.Fatalf("expected >=2 builtin packs, got %d", len(st.Packs))
	}
	if st.Config.Engine != "auto" {
		t.Fatalf("default engine = %q, want auto", st.Config.Engine)
	}

	stdout.Reset()
	stderr.Reset()
	if code := ocrTRun(t, e, "model", "use", "ppocrv5-mobile-cjk", "--json"); code != 0 {
		t.Fatalf("use exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stdout.String(), `"engine": "onnx"`) || !strings.Contains(stdout.String(), `"model": "ppocrv5-mobile-cjk"`) {
		t.Fatalf("unexpected use output: %s", stdout)
	}

	stdout.Reset()
	stderr.Reset()
	if code := ocrTRun(t, e, "model", "scan", t.TempDir(), "--json"); code != 0 {
		t.Fatalf("scan exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stdout.String(), `"matches": null`) && !strings.Contains(stdout.String(), `"matches": []`) {
		t.Fatalf("expected empty matches: %s", stdout)
	}
}
