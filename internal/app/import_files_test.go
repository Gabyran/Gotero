//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/translate"
)

type fileTranslator struct {
	mu    sync.Mutex
	order []string
	items map[string][]translate.Item
	errs  map[string]error
}

func (f *fileTranslator) Import(_ context.Context, _ []byte, opts translate.ImportOptions) (*translate.ImportResult, error) {
	f.mu.Lock()
	f.order = append(f.order, opts.Filename)
	f.mu.Unlock()
	if err := f.errs[opts.Filename]; err != nil {
		return nil, err
	}
	items, ok := f.items[opts.Filename]
	if !ok {
		return nil, translate.ErrNoTranslator
	}
	return &translate.ImportResult{Items: items}, nil
}

func (f *fileTranslator) Export(context.Context, []translate.Item, translate.ExportOptions) (*translate.ExportResult, error) {
	return nil, translate.ErrNoTranslator
}

func (f *fileTranslator) Lookup(context.Context, string) (*translate.LookupResult, error) {
	return nil, translate.ErrNoTranslator
}

const (
	sampleBibTex = "@article{sample,\n  author = {Doe, Jane},\n  title = {Item from bib file},\n  journal = {Journal of Samples},\n  year = {2020}\n}\n"
	sampleRIS    = "TY  - JOUR\nTI  - Item from ris file\nAU  - Roe, Richard\nPY  - 2019\nER  - \n"
)

func importTestApp(t *testing.T, tr translate.Translator) *App {
	t.Helper()
	a, _ := freshApp(t)
	a.imp.translator = func(context.Context) (translate.Translator, func(), error) { return tr, func() {}, nil }
	return a
}

func tempImportFile(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func importWithDialog(t *testing.T, a *App, paths ...string) mygo.OpenDialogOptions {
	t.Helper()
	var opts mygo.OpenDialogOptions
	a.imp.openDlg = func(o mygo.OpenDialogOptions) ([]string, error) {
		opts = o
		return paths, nil
	}
	a.importFile()
	if a.imp.impOpts != nil {
		tt := ui.NewTester(a.importOptionsView, 420, 160)
		if err := tt.Click("继续"); err != nil {
			t.Fatal(err)
		}
	}
	a.imp.wg.Wait()
	return opts
}

func collectionIDByName(t *testing.T, a *App, name string) int64 {
	t.Helper()
	colls, err := a.st.Collections(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range colls {
		if c.Name == name {
			return int64(c.ID)
		}
	}
	return 0
}

func itemCollections(t *testing.T, a *App, itemTitle string) []int64 {
	t.Helper()
	ctx := context.Background()
	items, err := a.st.Items(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Data.Title != itemTitle {
			continue
		}
		id, err := a.st.ItemIDByKey(1, it.Key)
		if err != nil {
			t.Fatal(err)
		}
		colls, err := a.st.ItemCollections(id)
		if err != nil {
			t.Fatal(err)
		}
		return colls
	}
	t.Fatalf("item %q not imported", itemTitle)
	return nil
}

func TestImportFilesIntoNewCollections(t *testing.T) {
	dir := t.TempDir()
	bib := tempImportFile(t, dir, "sample-bib.bib", sampleBibTex)
	ris := tempImportFile(t, dir, "sample-ris.ris", sampleRIS)
	tr := &fileTranslator{items: map[string][]translate.Item{
		"sample-bib.bib": {{"itemType": "journalArticle", "title": "Item from bib file"}},
		"sample-ris.ris": {
			{"itemType": "journalArticle", "title": "Item from ris file"},
			{"itemType": "book", "title": "Second item from ris file"},
		},
	}}
	a := importTestApp(t, tr)
	opts := importWithDialog(t, a, bib, ris)
	if !opts.Multiple {
		t.Fatal("import dialog should allow several files")
	}
	if len(tr.order) != 2 || tr.order[0] != "sample-bib.bib" || tr.order[1] != "sample-ris.ris" {
		t.Fatalf("import order %v", tr.order)
	}
	bibColl := collectionIDByName(t, a, "sample-bib")
	risColl := collectionIDByName(t, a, "sample-ris")
	if bibColl == 0 || risColl == 0 {
		t.Fatalf("collections bib=%d ris=%d", bibColl, risColl)
	}
	if got := itemCollections(t, a, "Item from bib file"); len(got) != 1 || got[0] != bibColl {
		t.Fatalf("bib item collections %v", got)
	}
	if got := itemCollections(t, a, "Item from ris file"); len(got) != 1 || got[0] != risColl {
		t.Fatalf("ris item collections %v", got)
	}
	if got := itemCollections(t, a, "Second item from ris file"); len(got) != 1 || got[0] != risColl {
		t.Fatalf("second ris item collections %v", got)
	}
	if !strings.Contains(a.status, "2 个文件") || !strings.Contains(a.status, "已导入 3 个条目") {
		t.Fatalf("status %q", a.status)
	}
}

func TestImportFilesKeepsGoingAfterBrokenFile(t *testing.T) {
	dir := t.TempDir()
	broken := tempImportFile(t, dir, "broken-file.bib", "@article{nope,\n  title = {\n")
	ris := tempImportFile(t, dir, "sample-ris.ris", sampleRIS)
	tr := &fileTranslator{
		items: map[string][]translate.Item{
			"sample-ris.ris": {{"itemType": "journalArticle", "title": "Item from ris file"}},
		},
		errs: map[string]error{"broken-file.bib": errors.New("cannot parse file")},
	}
	a := importTestApp(t, tr)
	importWithDialog(t, a, broken, ris)
	if collectionIDByName(t, a, "broken-file") != 0 {
		t.Fatal("broken file should not create a collection")
	}
	risColl := collectionIDByName(t, a, "sample-ris")
	if risColl == 0 {
		t.Fatal("good file should create a collection")
	}
	if got := itemCollections(t, a, "Item from ris file"); len(got) != 1 || got[0] != risColl {
		t.Fatalf("ris item collections %v", got)
	}
	if !strings.Contains(a.status, "已导入 1 个条目") || !strings.Contains(a.status, "1 个文件导入出错") {
		t.Fatalf("status %q", a.status)
	}
}
