package store

import (
	"context"
	"fmt"
	"math/rand"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"gotero/internal/sync"
)

func seedSearchBenchStore(t testing.TB, n int) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "search.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	methods := []string{"Transformer", "Graph Neural Network", "Diffusion Model", "Contrastive Learning", "Federated Learning", "深度学习", "图神经网络", "扎根理论"}
	topics := []string{"Medical Image Segmentation", "Protein Folding", "Climate Modelling", "Credit Risk", "医学影像分割", "乡村治理", "碳排放"}
	lasts := []string{"Smith", "García", "Müller", "Chen", "Wang", "Johnson", "张", "李"}
	r := rand.New(rand.NewSource(7))
	objs := make([]*sync.Object, 0, n)
	for i := 1; i <= n; i++ {
		m, tp := r.Intn(len(methods)), r.Intn(len(topics))
		var cr []any
		for c := 0; c < 1+r.Intn(3); c++ {
			cr = append(cr, map[string]any{"creatorType": "author", "firstName": string(rune('A' + r.Intn(26))), "lastName": lasts[r.Intn(len(lasts))]})
		}
		objs = append(objs, &sync.Object{
			Key:     fmt.Sprintf("SR%06d", i),
			Version: 1,
			Synced:  true,
			Data: map[string]any{
				"itemType":         "journalArticle",
				"title":            fmt.Sprintf("%s for %s Study %d", methods[m], topics[tp], i),
				"publicationTitle": "Journal of " + topics[r.Intn(len(topics))],
				"date":             strconv.Itoa(1990 + r.Intn(36)),
				"abstractNote":     "model data results method analysis performance evidence baseline significant",
				"creators":         cr,
				"tags":             []any{map[string]any{"tag": []string{"精读", "基线", "待读"}[r.Intn(3)]}},
				"dateAdded":        "2026-10-01 09:30:00",
				"dateModified":     "2026-10-01 09:30:00",
			},
		})
	}
	if _, err := st.putItemObjects(context.Background(), sync.Library{Type: sync.UserLibrary, ID: 1}, objs); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSetPrefDoesNotInvalidateCorpus(t *testing.T) {
	st := seedSearchBenchStore(t, 50)
	defer st.Close()
	c1, err := st.corpus()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetPref("table.sort", "date:desc"); err != nil {
		t.Fatal(err)
	}
	c2, err := st.corpus()
	if err != nil {
		t.Fatal(err)
	}
	if c1 != c2 {
		t.Fatalf("SetPref invalidated search corpus")
	}
}

func TestQuickSearchModesParity(t *testing.T) {
	st := seedSearchBenchStore(t, 300)
	defer st.Close()
	queries := []string{"transformer", "医学影像", "johnson", "diffusion climate", "乡村治理", "garcía 2019", "protein", "federated credit", "SR000010"}
	for _, mode := range []string{ModeTitleCreatorYear, ModeFields, ModeEverything} {
		for _, q := range queries {
			r1, err := st.Find(QuickConditions(mode, q), FindOptions{})
			if err != nil {
				t.Fatalf("mode=%s q=%q: %v", mode, q, err)
			}
			st.ReleaseSearchCache()
			r2, err := st.Find(QuickConditions(mode, q), FindOptions{})
			if err != nil {
				t.Fatalf("mode=%s q=%q rebuild: %v", mode, q, err)
			}
			if !slices.Equal(r1.Top, r2.Top) {
				t.Fatalf("mode=%s q=%q mismatch: %d vs %d", mode, q, len(r1.Top), len(r2.Top))
			}
		}
	}
}

func BenchmarkFind10k(b *testing.B) {
	st := seedSearchBenchStore(b, 10000)
	defer st.Close()
	_, err := st.corpus()
	if err != nil {
		b.Fatal(err)
	}
	qs := []string{"transformer", "医学影像", "johnson", "diffusion climate", "乡村治理", "garcía 2019", "protein", "federated credit"}
	conds := make([][]Condition, len(qs))
	for i, q := range qs {
		conds[i] = QuickConditions(ModeTitleCreatorYear, q)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := st.Find(conds[i%len(conds)], FindOptions{}); err != nil {
			b.Fatal(err)
		}
	}
}
