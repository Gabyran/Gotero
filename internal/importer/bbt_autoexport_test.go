package importer

import (
	"encoding/json"
	"strings"
	"testing"

	"gotero/internal/autobib"
	"gotero/model"
)

func TestBBTAutoExportsBecomeAutobibTargets(t *testing.T) {
	job := func(v map[string]any) string {
		b, _ := json.Marshal(v)
		return string(b)
	}
	all := map[string]any{
		bbtAutoExportPrefix + "a": job(map[string]any{"path": "/thesis/refs.bib", "type": "collection", "id": 7, "translatorID": bbtTranslatorBibLaTeX, "enabled": true}),
		bbtAutoExportPrefix + "b": job(map[string]any{"path": "/all.bib", "type": "library", "id": 1, "translatorID": bbtTranslatorBibTeX}),
		bbtAutoExportPrefix + "c": job(map[string]any{"path": "/all.json", "type": "library", "id": 1, "translatorID": "f4b52ab0-f878-4556-85a0-c7aeedd09dfc"}),
		bbtAutoExportPrefix + "d": job(map[string]any{"path": "/old.bib", "type": "collection", "id": 9, "translatorID": bbtTranslatorBibTeX, "enabled": false}),
		bbtAutoExportPrefix + "e": job(map[string]any{"path": "/gone.bib", "type": "collection", "id": 99, "translatorID": bbtTranslatorBibTeX}),
	}
	c := newPrefCollector()
	jobs := parseBBTAutoExports(all, c)
	if len(jobs) != 3 {
		t.Fatalf("jobs = %+v", jobs)
	}
	if b := c.bits[familyBBT]; b == nil || len(b.dropped) != 2 {
		t.Fatalf("dropped = %+v", b)
	}
	cols := []model.Collection{{ID: 7, Key: "THESIS01", Library: 1, Name: "毕业论文"}}
	libs := []model.Library{{ID: 1, Type: "user"}}
	ps := &ProfileSummary{BBTAutoExports: jobs, Receipts: []PluginReceipt{{ID: "better-bibtex@iris-advies.com", Family: familyBBT}}}
	rs := addBBTAutoExportPref(ps, cols, libs)
	if len(ps.MappedPrefs) != 1 || ps.MappedPrefs[0].TargetKey != autobib.PrefKey {
		t.Fatalf("prefs = %+v", ps.MappedPrefs)
	}
	var targets []autobib.Target
	if err := json.Unmarshal([]byte(ps.MappedPrefs[0].Value), &targets); err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("targets = %+v", targets)
	}
	got := map[string]autobib.Target{}
	for _, tg := range targets {
		if tg.ID == "" {
			t.Fatalf("target 没有 ID：%+v", tg)
		}
		got[tg.Path] = tg
	}
	if tg := got["/thesis/refs.bib"]; tg.Format != autobib.FormatBibLaTeX || tg.CollectionKey != "THESIS01" || tg.LibraryID != 1 || tg.ScopeName != "毕业论文" {
		t.Fatalf("collection target = %+v", tg)
	}
	if tg := got["/all.bib"]; tg.Format != autobib.FormatBibTeX || tg.CollectionKey != "" || tg.ScopeName != "我的文库" {
		t.Fatalf("library target = %+v", tg)
	}
	if len(rs[0].Dropped) != 1 || !strings.Contains(rs[0].Dropped[0], "/gone.bib") {
		t.Fatalf("receipt = %+v", rs[0])
	}
	if len(ps.Receipts[0].Dropped) != 0 {
		t.Fatal("不该改动原回执")
	}
}
