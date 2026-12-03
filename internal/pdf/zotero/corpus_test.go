package zotero

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/plugins/sqlite"
	"golang.org/x/text/unicode/norm"

	"gotero/internal/pdf"
)

const corpusMaxPages = 100

type corpusItem struct {
	id    int64
	key   string
	path  string
	pages int
}

func openReadOnly(t *testing.T, path string) *sqlite.DB {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Skipf("%s: %v", path, err)
	}
	db, err := sqlite.Open(context.Background(), "file:"+path+"?mode=ro", sqlite.OpenOptions{ReadOnly: true, BusyTimeout: 5 * time.Second})
	if err != nil {
		db, err = sqlite.Open(context.Background(), path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: 5 * time.Second})
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func rowInt(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	case string:
		i, _ := strconv.ParseInt(n, 10, 64)
		return i
	}
	return 0
}

func rowStr(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	}
	return ""
}

func foldToken(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r == 'ł' || r == 'Ł' {
			r = 'l'
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func tokenize(s string) []string {
	var out []string
	start := -1
	for i, r := range s {
		tok := unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Co, r) || unicode.Is(unicode.Mn, r)
		if tok && start < 0 {
			start = i
		} else if !tok && start >= 0 {
			if t := foldToken(s[start:i]); t != "" {
				out = append(out, t)
			}
			start = -1
		}
	}
	if start >= 0 {
		if t := foldToken(s[start:]); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func overlap(a, b []string) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	m := map[string]int{}
	for _, s := range a {
		m[s]++
	}
	common := 0
	for _, s := range b {
		if m[s] > 0 {
			m[s]--
			common++
		}
	}
	return float64(common) / float64(max(len(a), len(b)))
}

func equalTokens(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestZoteroCorpus(t *testing.T) {
	dir := os.Getenv("ZOTERO_CORPUS")
	if dir == "" {
		t.Skip("ZOTERO_CORPUS not set")
	}
	limit := 50
	if n, err := strconv.Atoi(os.Getenv("ZOTERO_CORPUS_N")); err == nil && n > 0 {
		limit = n
	}
	zdb := openReadOnly(t, filepath.Join(dir, "zotero.sqlite"))
	fdb := openReadOnly(t, filepath.Join(dir, "fulltext.sqlite"))
	ctx := context.Background()
	rows, err := zdb.Query(ctx, `SELECT ia.itemID, i.key, ia.path, IFNULL(ft.indexedPages, 0) FROM itemAttachments ia JOIN items i USING(itemID)
		LEFT JOIN fulltextItems ft USING(itemID) WHERE ia.contentType='application/pdf' AND ia.path LIKE 'storage:%'
		AND ia.itemID NOT IN (SELECT itemID FROM deletedItems) ORDER BY ia.itemID`)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := fdb.Query(ctx, `SELECT id FROM fulltextContent_docsize`)
	if err != nil {
		t.Fatal(err)
	}
	indexed := map[int64]bool{}
	for _, r := range idx.Values {
		indexed[rowInt(r[0])] = true
	}
	var items []corpusItem
	for _, r := range rows.Values {
		it := corpusItem{id: rowInt(r[0]), key: rowStr(r[1]), pages: int(rowInt(r[3]))}
		it.path = filepath.Join(dir, "storage", it.key, strings.TrimPrefix(rowStr(r[2]), "storage:"))
		if !indexed[it.id] {
			continue
		}
		if _, err := os.Stat(it.path); err != nil {
			continue
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		t.Skip("no indexed PDF attachments")
	}
	if len(items) > limit {
		picked := make([]corpusItem, limit)
		for i := range picked {
			picked[i] = items[i*len(items)/limit]
		}
		items = picked
	}
	if _, err := fdb.Execute(ctx, `CREATE VIRTUAL TABLE temp.ftv USING fts5vocab(main, fulltextContent, 'instance')`); err != nil {
		t.Fatal(err)
	}
	var exact, near, cacheExact, cacheTotal, refExact, refTotal, stale, failed int
	var sims []float64
	var renders []time.Duration
	var report []string
	start := time.Now()
	for _, it := range items {
		tr, err := fdb.Query(ctx, `SELECT term FROM temp.ftv WHERE doc=? ORDER BY offset`, it.id)
		if err != nil {
			t.Fatal(err)
		}
		want := make([]string, len(tr.Values))
		for i, r := range tr.Values {
			want[i] = foldToken(rowStr(r[0]))
		}
		name := filepath.Base(it.path)
		t0 := time.Now()
		doc, err := pdf.OpenFile(it.path, pdf.Options{})
		if err != nil {
			failed++
			report = append(report, fmt.Sprintf("%d %s %q: open: %v", it.id, it.key, name, err))
			continue
		}
		n := min(doc.NumPages(), corpusMaxPages)
		if it.pages > 0 {
			n = min(doc.NumPages(), it.pages)
		}
		pages := make([]int, n)
		for i := range pages {
			pages[i] = i
		}
		pctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		res, err := Fulltext(pctx, doc, pages)
		var rerr error
		var rt time.Duration
		r0 := time.Now()
		if p, err := doc.Page(0); err == nil {
			w, h := p.Size()
			dst := image.NewRGBA(image.Rect(0, 0, int(math.Ceil(w)), int(math.Ceil(h))))
			rerr = p.Render(pctx, dst, pdf.RenderOptions{Scale: 1})
			rt = time.Since(r0)
			renders = append(renders, rt)
		}
		cancel()
		doc.Close()
		if rerr != nil {
			failed++
			report = append(report, fmt.Sprintf("%d %s %q: render: %v", it.id, it.key, name, rerr))
		}
		if err != nil {
			failed++
			report = append(report, fmt.Sprintf("%d %s %q: fulltext: %v", it.id, it.key, name, err))
			continue
		}
		got := tokenize(res.Text)
		k := len(want) - 1
		trunc := k >= 0 && len(got) > len(want) && equalTokens(want[:k], got[:k]) && strings.HasPrefix(got[k], want[k])
		if trunc {
			want[k] = got[k]
			got = got[:len(want)]
		}
		sim := overlap(want, got)
		sims = append(sims, sim)
		ok := equalTokens(want, got)
		if ok {
			exact++
		}
		if sim >= 0.99 {
			near++
		}
		cache := "-"
		if b, err := os.ReadFile(filepath.Join(dir, "storage", it.key, ".zotero-ft-cache")); err == nil {
			cacheTotal++
			cache = "diff"
			if string(b) == res.Text {
				cacheExact++
				cache = "same"
			} else if !ok && equalTokens(want, tokenize(string(b))) {
				cache = "index"
				stale++
			}
		}
		ref := "-"
		if rd := os.Getenv("ZOTERO_CORPUS_REF"); rd != "" {
			if b, err := os.ReadFile(filepath.Join(rd, it.key+".txt")); err == nil {
				refTotal++
				ref = "diff"
				if string(b) == res.Text {
					refExact++
					ref = "same"
				}
			}
		}
		report = append(report, fmt.Sprintf("%d %s %q pages=%d/%d tokens=%d/%d sim=%.4f exact=%v truncated=%v cache=%s ref=%s render=%v total=%v",
			it.id, it.key, name, n, res.TotalPages, len(got), len(want), sim, ok, trunc, cache, ref, rt.Round(time.Millisecond), time.Since(t0).Round(time.Millisecond)))
	}
	sort.Float64s(sims)
	total := len(items)
	t.Logf("corpus %d docs in %v: exact %d (%.1f%%), sim>=0.99 %d (%.1f%%), failed %d, stale index %d, ft-cache identical %d/%d, reference identical %d/%d",
		total, time.Since(start).Round(time.Millisecond), exact, 100*float64(exact)/float64(total), near, 100*float64(near)/float64(total), failed, stale, cacheExact, cacheTotal, refExact, refTotal)
	if len(sims) > 0 {
		t.Logf("similarity min %.4f median %.4f", sims[0], sims[len(sims)/2])
	}
	if len(renders) > 0 {
		sort.Slice(renders, func(i, j int) bool { return renders[i] < renders[j] })
		t.Logf("first page render at 1x: median %v p90 %v max %v", renders[len(renders)/2].Round(time.Microsecond), renders[len(renders)*9/10].Round(time.Microsecond), renders[len(renders)-1].Round(time.Microsecond))
	}
	for _, r := range report {
		t.Log(r)
	}
	if failed > 0 {
		t.Errorf("%d documents failed to extract", failed)
	}
	if refExact < refTotal {
		t.Errorf("%d of %d documents differ from reference text", refTotal-refExact, refTotal)
	}
}
