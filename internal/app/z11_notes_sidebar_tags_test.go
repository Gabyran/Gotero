package app

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func z11NotesMixedTagsApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "gotero.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(key, title string, tags ...map[string]any) {
		t.Helper()
		list := make([]any, 0, len(tags))
		for _, tg := range tags {
			list = append(list, tg)
		}
		now := time.Now().UTC().Format("2006-01-02 15:04:05")
		data := map[string]any{
			"itemType": "book", "title": title, "date": "2020", "key": key,
			"tags": list, "dateAdded": now, "dateModified": now,
		}
		if err := st.PutObject(ctx, wp2bTestLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMAAAA", "Alpha",
		map[string]any{"tag": "混合标签", "type": 1},
		map[string]any{"tag": "领域 / 混合", "type": 0},
		map[string]any{"tag": "仅手动"},
	)
	put("ITEMBBBB", "Beta",
		map[string]any{"tag": "混合标签", "type": 0},
		map[string]any{"tag": "纯自动", "type": 1},
	)
	put("ITEMCCCC", "Gamma",
		map[string]any{"tag": "领域/纯自动", "type": 1},
	)
	t.Cleanup(func() { st.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	wp2bInitApp(a)
	return a
}

func TestZ11NotesHidingAutomaticTagsPreservesManualAndCounts(t *testing.T) {
	a := z11NotesMixedTagsApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()

	a.wp2bSetTagPref("tagSelector.showAutomatic", &a.srch.showAuto, false)
	tt.Frame()

	if got := tagRowPaths(a); !slices.Equal(got, []string{"仅手动", "混合标签", "领域", "领域/混合"}) {
		t.Fatalf("nested rows with showAuto=false: %v", got)
	}
	if a.srch.tp.info["混合标签"].auto {
		t.Fatalf("混合标签 marked automatic: %+v", a.srch.tp.info["混合标签"])
	}
	if a.srch.tp.info["领域/混合"].auto {
		t.Fatalf("领域/混合 marked automatic: %+v", a.srch.tp.info["领域/混合"])
	}
	if a.srch.tp.info["领域"].count != 1 {
		t.Fatalf("领域 count = %d, want 1 (auto-only child should not inflate parent count)", a.srch.tp.info["领域"].count)
	}

	a.setTagNested(false)
	tt.Frame()
	if a.srch.tp.info["领域 / 混合"].auto {
		t.Fatalf("flat mode 领域 / 混合 marked automatic: %+v", a.srch.tp.info["领域 / 混合"])
	}
	if a.srch.tp.info["领域 / 混合"].count != 1 {
		t.Fatalf("flat mode 领域 / 混合 count = %d, want 1", a.srch.tp.info["领域 / 混合"].count)
	}
	var flat []string
	for _, s := range a.srch.shown {
		flat = append(flat, s.name)
	}
	if !slices.Contains(flat, "混合标签") || !slices.Contains(flat, "领域 / 混合") || !slices.Contains(flat, "仅手动") {
		t.Fatalf("flat shown missing manual tags: %v", flat)
	}
	if slices.Contains(flat, "纯自动") || slices.Contains(flat, "领域/纯自动") {
		t.Fatalf("flat shown leaked auto-only tags: %v", flat)
	}
}
