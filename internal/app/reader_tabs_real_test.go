package app

import (
	"runtime"
	"runtime/debug"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func libraryPDFs(t *testing.T, a *App, n int, where string) []int64 {
	t.Helper()
	rows, err := a.st.Query(`SELECT DISTINCT a.item AS id FROM attachments a JOIN items i ON i.id=a.item ` + where + ` AND a.content_type='application/pdf' AND a.path LIKE 'storage:%' AND i.deleted=0 ORDER BY a.item LIMIT 60`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for rows.Next() {
		ids = append(ids, rows.Int("id"))
	}
	var out []int64
	for _, id := range ids {
		key, err := a.st.ItemKey(id)
		if err != nil {
			continue
		}
		doc, dispose, err := a.openNativeDocument(key)
		if err != nil {
			continue
		}
		if doc == nil {
			continue
		}
		doc.Close()
		if dispose != nil {
			dispose()
		}
		out = append(out, id)
		if len(out) == n {
			break
		}
	}
	if len(out) < n {
		t.Skipf("only %d readable PDFs", len(out))
	}
	return out
}

func waitActivePage(tt *ui.Tester, a *App, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		tt.Frame()
		if r := a.activeReader(); r != nil && r.mainPane() != nil && r.mainPane().layout != nil && r.bmps[r.pageRequest(r.currentPage()).Key()] != nil {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return false
}

func freeRSS() int {
	runtime.GC()
	debug.FreeOSMemory()
	return nowRSSMB()
}
