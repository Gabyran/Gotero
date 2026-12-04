package i18n

import (
	"encoding/json"
	"io/fs"
	"testing"
)

func TestLocaleOverlaysMerged(t *testing.T) {
	for _, loc := range Supported() {
		names, err := fs.Glob(localeFS, "locales/"+loc.Code+".*.json")
		if err != nil {
			t.Fatal(err)
		}
		cat := CatalogFor(loc.Code)
		for _, name := range names {
			data, err := localeFS.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			extra := map[string]string{}
			if err := json.Unmarshal(data, &extra); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for k, v := range extra {
				if !cat.Has(k) || cat.T(k) != v {
					t.Errorf("%s: key %q not merged into %s catalog", name, k, loc.Code)
				}
			}
		}
	}
}
