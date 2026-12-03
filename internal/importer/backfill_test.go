package importer

import (
	"context"
	"errors"
	"image"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

func backfillStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	for i, key := range []string{"ATT00001", "ATT00002", "ATT00003"} {
		id := int64(i + 1)
		if err := st.Exec(`INSERT INTO items(id, key, library, type, parent, version, added, modified, title, listable) VALUES(?,?,'1','attachment',0,1,'2024-01-01 00:00:00','2024-01-01 00:00:00','paper.pdf',0)`, id, key); err != nil {
			t.Fatal(err)
		}
		if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,0,0,'application/pdf','storage:paper.pdf')`, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"ATT00001", "ATT00002"} {
		p := filepath.Join(dir, "storage", key)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "paper.pdf"), []byte("%PDF-1.7 fake"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetItemFullText(3, "already indexed"); err != nil {
		t.Fatal(err)
	}
	return st, dir
}

func TestBackfillWritesTextWithSource(t *testing.T) {
	st, _ := backfillStore(t)
	src := func(ctx context.Context, key string, data []byte) (string, int, error) {
		switch key {
		case "ATT00001":
			return "第一章 文心雕龙\n\n夫文心者，言为文之用心也。", 12, nil
		case "ATT00002":
			return "   ", 4, nil
		}
		return "", 0, errors.New("boom")
	}
	res, err := BackfillFullText(context.Background(), st, src, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Candidates != 2 || res.Filled != 1 || res.NoText != 1 {
		t.Fatalf("result = %+v", res)
	}
	if res.Chars == 0 || res.Pages != 12 {
		t.Fatalf("chars/pages = %+v", res)
	}
	ok, err := st.HasFullText(1)
	if err != nil || !ok {
		t.Fatalf("item 1 has text = %v %v", ok, err)
	}
	if ok, _ := st.HasFullText(2); ok {
		t.Fatal("empty text was written")
	}
}

type textEngine struct{ doc pdfapi.Document }

func (e textEngine) Open(ctx context.Context, r io.ReaderAt, size int64) (pdfapi.Document, error) {
	return e.doc, nil
}

type textDoc struct {
	pages int
}

func (d textDoc) PageCount() int                                        { return d.pages }
func (d textDoc) Size(int) (pdfapi.Size, error)                         { return pdfapi.Size{W: 612, H: 792}, nil }
func (d textDoc) Label(p int) (string, error)                           { return "1", nil }
func (d textDoc) Close() error                                          { return nil }
func (d textDoc) Outline(context.Context) ([]pdfapi.OutlineItem, error) { return nil, nil }
func (d textDoc) FileAnnotations(context.Context) ([]pdfapi.FileAnnotation, error) {
	return nil, nil
}
func (d textDoc) Render(ctx context.Context, req pdfapi.RenderRequest, dst *image.RGBA) error {
	return nil
}
func (d textDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) {
	return []pdfapi.Quad{{Text: "page " + itoa(page), Rects: []pdfapi.Rect{{X0: 0, Y0: 0, X1: 10, Y1: 10}}}}, nil
}
