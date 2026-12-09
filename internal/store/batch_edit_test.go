package store

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/sync"
)

func seedBatchEditItems(t *testing.T, st *Store) (int64, int64, int64, int64) {
	t.Helper()
	ctx := context.Background()
	items := []struct {
		key  string
		data map[string]any
	}{
		{
			key: "BATCH001",
			data: map[string]any{
				"itemType":         "journalArticle",
				"title":            "Alpha Paper on IEEE Standards",
				"publicationTitle": "IEEE Transactions on Testing",
				"publisher":        "Old Press",
				"language":         "en",
				"date":             "2021-05",
				"extra":            "note-one",
				"dateAdded":        "2024-01-01T00:00:00Z",
				"dateModified":     "2024-01-02T00:00:00Z",
			},
		},
		{
			key: "BATCH002",
			data: map[string]any{
				"itemType":         "journalArticle",
				"title":            "Beta Study of ieee Methods",
				"publicationTitle": "Journal of Applied Methods",
				"date":             "2022-09",
				"extra":            "note-two",
				"dateAdded":        "2024-01-01T00:00:00Z",
				"dateModified":     "2024-01-02T00:00:00Z",
			},
		},
		{
			key: "BATCH003",
			data: map[string]any{
				"itemType":         "journalArticle",
				"title":            "Gamma Review",
				"publicationTitle": "ACM Computing Surveys",
				"publisher":        "MIT Press",
				"language":         "en",
				"date":             "2023-11",
				"dateAdded":        "2024-01-01T00:00:00Z",
				"dateModified":     "2024-01-02T00:00:00Z",
			},
		},
		{
			key: "BATCH004",
			data: map[string]any{
				"itemType":     "book",
				"title":        "Delta Monograph",
				"publisher":    "Vallmar",
				"date":         "2020",
				"dateAdded":    "2024-01-01T00:00:00Z",
				"dateModified": "2024-01-02T00:00:00Z",
			},
		},
	}
	ids := make([]int64, len(items))
	for i, it := range items {
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{
			Key:     it.key,
			Version: 5,
			Synced:  true,
			Data:    it.data,
		}); err != nil {
			t.Fatal(err)
		}
		id, err := st.itemID(userLib, it.key)
		if err != nil || id == 0 {
			t.Fatalf("itemID %s: id=%d err=%v", it.key, id, err)
		}
		ids[i] = id
	}
	return ids[0], ids[1], ids[2], ids[3]
}

func fieldRowCount(t *testing.T, st *Store, id int64, name string) int64 {
	t.Helper()
	r, err := st.Query(`SELECT count(*) AS n FROM fields WHERE item=? AND name=?`, id, name)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		return 0
	}
	return r.Int("n")
}

func TestBatchEditSetPreviewApplyAndUndo(t *testing.T) {
	st := openTestStore(t)
	id1, id2, id3, _ := seedBatchEditItems(t, st)

	spec := BatchEditSpec{
		ItemIDs: []int64{id1, id2, id3},
		Field:   "publisher",
		Mode:    BatchModeSet,
		Replace: "MIT Press",
	}
	diffs, err := st.PreviewBatchEdit(spec)
	if err != nil {
		t.Fatalf("PreviewBatchEdit: %v", err)
	}
	if len(diffs) != 2 {
		t.Fatalf("expected 2 diffs (skipping unchanged id3), got %d: %+v", len(diffs), diffs)
	}
	if diffs[0].ItemID != id1 || diffs[0].Before != "Old Press" || diffs[0].After != "MIT Press" {
		t.Fatalf("diff[0] = %+v", diffs[0])
	}
	if diffs[1].ItemID != id2 || diffs[1].Before != "" || diffs[1].After != "MIT Press" {
		t.Fatalf("diff[1] = %+v", diffs[1])
	}

	_, mod3Before, _ := st.ItemTimes(id3)
	snap, err := st.ApplyBatchEdit(spec)
	if err != nil {
		t.Fatalf("ApplyBatchEdit: %v", err)
	}
	if len(snap.Entries) != 2 {
		t.Fatalf("expected 2 undo entries, got %d", len(snap.Entries))
	}

	st = reopen(t, st)

	d1, err := st.Detail(id1)
	if err != nil {
		t.Fatal(err)
	}
	d2, err := st.Detail(id2)
	if err != nil {
		t.Fatal(err)
	}
	if fieldValue(d1.Fields, "publisher") != "MIT Press" {
		t.Fatalf("id1 publisher = %q", fieldValue(d1.Fields, "publisher"))
	}
	if fieldValue(d2.Fields, "publisher") != "MIT Press" {
		t.Fatalf("id2 publisher = %q", fieldValue(d2.Fields, "publisher"))
	}
	_, mod1, _ := st.ItemTimes(id1)
	if mod1 <= "2024-01-02 00:00:00" {
		t.Fatalf("id1 modified not updated: %q", mod1)
	}
	_, mod3, _ := st.ItemTimes(id3)
	if mod3 != mod3Before {
		t.Fatalf("unchanged id3 modified unexpectedly changed: %q != %q", mod3, mod3Before)
	}

	hits, err := st.Search("MIT Press", 10)
	if err != nil {
		t.Fatal(err)
	}
	hitIDs := map[int64]bool{}
	for _, h := range hits {
		hitIDs[h.ID] = true
	}
	if !hitIDs[id1] || !hitIDs[id2] || !hitIDs[id3] {
		t.Fatalf("search index not updated for MIT Press: %+v", hits)
	}

	if err := st.UndoBatchEdit(snap); err != nil {
		t.Fatalf("UndoBatchEdit: %v", err)
	}
	st = reopen(t, st)

	d1, _ = st.Detail(id1)
	if fieldValue(d1.Fields, "publisher") != "Old Press" {
		t.Fatalf("id1 publisher after undo = %q", fieldValue(d1.Fields, "publisher"))
	}
	d2, _ = st.Detail(id2)
	if fieldValue(d2.Fields, "publisher") != "" {
		t.Fatalf("id2 publisher after undo = %q", fieldValue(d2.Fields, "publisher"))
	}
	if cnt := fieldRowCount(t, st, id2, "publisher"); cnt != 0 {
		t.Fatalf("id2 missing field row not deleted on undo: count=%d", cnt)
	}
	data2, err := st.ItemData(id2)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := data2["publisher"]; exists {
		t.Fatalf("id2 ItemData still has publisher key after undo: %v", data2["publisher"])
	}
}

func TestBatchEditPrefixAndSuffix(t *testing.T) {
	st := openTestStore(t)
	id1, id2, _, _ := seedBatchEditItems(t, st)

	prefixSpec := BatchEditSpec{
		ItemIDs: []int64{id1, id2},
		Field:   "extra",
		Mode:    BatchModePrefix,
		Replace: "[Pre] ",
	}
	snapPrefix, err := st.ApplyBatchEdit(prefixSpec)
	if err != nil {
		t.Fatal(err)
	}
	d1, _ := st.Detail(id1)
	d2, _ := st.Detail(id2)
	if fieldValue(d1.Fields, "extra") != "[Pre] note-one" || fieldValue(d2.Fields, "extra") != "[Pre] note-two" {
		t.Fatalf("prefix failed: id1=%q id2=%q", fieldValue(d1.Fields, "extra"), fieldValue(d2.Fields, "extra"))
	}

	suffixSpec := BatchEditSpec{
		ItemIDs: []int64{id1, id2},
		Field:   "extra",
		Mode:    BatchModeSuffix,
		Replace: " [End]",
	}
	snapSuffix, err := st.ApplyBatchEdit(suffixSpec)
	if err != nil {
		t.Fatal(err)
	}
	d1, _ = st.Detail(id1)
	if fieldValue(d1.Fields, "extra") != "[Pre] note-one [End]" {
		t.Fatalf("suffix failed: %q", fieldValue(d1.Fields, "extra"))
	}

	if err := st.UndoBatchEdit(snapSuffix); err != nil {
		t.Fatal(err)
	}
	if err := st.UndoBatchEdit(snapPrefix); err != nil {
		t.Fatal(err)
	}
	d1, _ = st.Detail(id1)
	d2, _ = st.Detail(id2)
	if fieldValue(d1.Fields, "extra") != "note-one" || fieldValue(d2.Fields, "extra") != "note-two" {
		t.Fatalf("undo prefix/suffix failed: id1=%q id2=%q", fieldValue(d1.Fields, "extra"), fieldValue(d2.Fields, "extra"))
	}
}

func TestBatchEditFindReplaceLiteralAndCaseSensitivity(t *testing.T) {
	st := openTestStore(t)
	id1, id2, id3, _ := seedBatchEditItems(t, st)

	csSpec := BatchEditSpec{
		ItemIDs:       []int64{id1, id2, id3},
		Field:         "title",
		Mode:          BatchModeFindReplace,
		Find:          "IEEE",
		Replace:       "ACM",
		UseRegex:      false,
		CaseSensitive: true,
	}
	csDiffs, err := st.PreviewBatchEdit(csSpec)
	if err != nil {
		t.Fatal(err)
	}
	if len(csDiffs) != 1 || csDiffs[0].ItemID != id1 || csDiffs[0].After != "Alpha Paper on ACM Standards" {
		t.Fatalf("case-sensitive diffs = %+v", csDiffs)
	}

	ciSpec := BatchEditSpec{
		ItemIDs:       []int64{id1, id2, id3},
		Field:         "title",
		Mode:          BatchModeFindReplace,
		Find:          "IEEE",
		Replace:       "$ACM",
		UseRegex:      false,
		CaseSensitive: false,
	}
	snap, err := st.ApplyBatchEdit(ciSpec)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Entries) != 2 {
		t.Fatalf("expected 2 case-insensitive matches, got %d", len(snap.Entries))
	}
	d1, _ := st.Detail(id1)
	d2, _ := st.Detail(id2)
	if d1.Title != "Alpha Paper on $ACM Standards" || d2.Title != "Beta Study of $ACM Methods" {
		t.Fatalf("literal case-insensitive replace failed: %q / %q", d1.Title, d2.Title)
	}
	if err := st.UndoBatchEdit(snap); err != nil {
		t.Fatal(err)
	}
	d2, _ = st.Detail(id2)
	if d2.Title != "Beta Study of ieee Methods" {
		t.Fatalf("title after undo = %q", d2.Title)
	}
}

func TestBatchEditFindReplaceRegexAndInvalidRegexNoOp(t *testing.T) {
	st := openTestStore(t)
	id1, id2, _, _ := seedBatchEditItems(t, st)

	badSpec := BatchEditSpec{
		ItemIDs:  []int64{id1, id2},
		Field:    "date",
		Mode:     BatchModeFindReplace,
		Find:     "([0-9]+",
		Replace:  "$1",
		UseRegex: true,
	}
	if _, err := st.PreviewBatchEdit(badSpec); err == nil {
		t.Fatal("expected error for invalid regex in PreviewBatchEdit")
	}
	if _, err := st.ApplyBatchEdit(badSpec); err == nil {
		t.Fatal("expected error for invalid regex in ApplyBatchEdit")
	}
	d1, _ := st.Detail(id1)
	if fieldValue(d1.Fields, "date") != "2021-05" {
		t.Fatalf("invalid regex mutated field: %q", fieldValue(d1.Fields, "date"))
	}
	if keys := pending(t, st); len(keys) != 0 {
		t.Fatalf("invalid regex dirtied unsynced state: %v", keys)
	}

	goodSpec := BatchEditSpec{
		ItemIDs:  []int64{id1, id2},
		Field:    "date",
		Mode:     BatchModeFindReplace,
		Find:     `^(\d{4})-(\d{2})$`,
		Replace:  "$1/$2",
		UseRegex: true,
	}
	snap, err := st.ApplyBatchEdit(goodSpec)
	if err != nil {
		t.Fatal(err)
	}
	d1, _ = st.Detail(id1)
	d2, _ := st.Detail(id2)
	if fieldValue(d1.Fields, "date") != "2021/05" || fieldValue(d2.Fields, "date") != "2022/09" {
		t.Fatalf("regex replace failed: %q / %q", fieldValue(d1.Fields, "date"), fieldValue(d2.Fields, "date"))
	}
	if err := st.UndoBatchEdit(snap); err != nil {
		t.Fatal(err)
	}
	d1, _ = st.Detail(id1)
	if fieldValue(d1.Fields, "date") != "2021-05" {
		t.Fatalf("date after undo = %q", fieldValue(d1.Fields, "date"))
	}
}

func TestBatchEditClearAndSafetyGuards(t *testing.T) {
	st := openTestStore(t)
	id1, _, id3, id4 := seedBatchEditItems(t, st)

	for _, badField := range []string{"", "key", "itemType", "version", "dateAdded", "dateModified", "creators", "tags", "collections", "notARealZoteroField"} {
		spec := BatchEditSpec{
			ItemIDs: []int64{id1},
			Field:   badField,
			Mode:    BatchModeSet,
			Replace: "hacked",
		}
		if _, err := st.PreviewBatchEdit(spec); err == nil {
			t.Fatalf("PreviewBatchEdit allowed disallowed field %q", badField)
		}
		if _, err := st.ApplyBatchEdit(spec); err == nil {
			t.Fatalf("ApplyBatchEdit allowed disallowed field %q", badField)
		}
	}

	citeSpec := BatchEditSpec{
		ItemIDs: []int64{id1},
		Field:   "citationKey",
		Mode:    BatchModeSet,
		Replace: "alpha2021",
	}
	citeSnap, err := st.ApplyBatchEdit(citeSpec)
	if err != nil {
		t.Fatalf("explicit citationKey edit failed: %v", err)
	}
	d1, _ := st.Detail(id1)
	if fieldValue(d1.Fields, "citationKey") != "alpha2021" {
		t.Fatalf("citationKey = %q", fieldValue(d1.Fields, "citationKey"))
	}
	if err := st.UndoBatchEdit(citeSnap); err != nil {
		t.Fatal(err)
	}
	if cnt := fieldRowCount(t, st, id1, "citationKey"); cnt != 0 {
		t.Fatalf("citationKey not removed on undo: count=%d", cnt)
	}

	clearSpec := BatchEditSpec{
		ItemIDs: []int64{id1, id3},
		Field:   "language",
		Mode:    BatchModeClear,
	}
	clearSnap, err := st.ApplyBatchEdit(clearSpec)
	if err != nil {
		t.Fatal(err)
	}
	d1, _ = st.Detail(id1)
	if fieldValue(d1.Fields, "language") != "" {
		t.Fatalf("language not cleared: %q", fieldValue(d1.Fields, "language"))
	}
	if err := st.UndoBatchEdit(clearSnap); err != nil {
		t.Fatal(err)
	}
	d1, _ = st.Detail(id1)
	if fieldValue(d1.Fields, "language") != "en" {
		t.Fatalf("language not restored on undo: %q", fieldValue(d1.Fields, "language"))
	}

	mixedSpec := BatchEditSpec{
		ItemIDs: []int64{id1, id4},
		Field:   "publicationTitle",
		Mode:    BatchModeSet,
		Replace: "Unified Journal",
	}
	mixedDiffs, err := st.PreviewBatchEdit(mixedSpec)
	if err != nil {
		t.Fatal(err)
	}
	if len(mixedDiffs) != 1 || mixedDiffs[0].ItemID != id1 {
		t.Fatalf("expected only journalArticle id1 affected for publicationTitle, got %+v", mixedDiffs)
	}
	if _, err := st.ApplyBatchEdit(mixedSpec); err != nil {
		t.Fatal(err)
	}
	obj4, _, err := st.GetObject(context.Background(), userLib, sync.TypeItem, "BATCH004")
	if err != nil {
		t.Fatal(err)
	}
	if err := sync.MustSchema().ValidateItem(obj4.Data); err != nil {
		t.Fatalf("book item invalidated: %v", err)
	}
}

func TestBatchEditAtomicityOnFailure(t *testing.T) {
	st := openTestStore(t)
	id1, _, _, _ := seedBatchEditItems(t, st)

	spec := BatchEditSpec{
		ItemIDs: []int64{id1, 999999},
		Field:   "publisher",
		Mode:    BatchModeSet,
		Replace: "Atomic Press",
	}
	_, err := st.ApplyBatchEdit(spec)
	if err == nil {
		t.Fatal("expected error when an item ID does not exist")
	}
	d1, _ := st.Detail(id1)
	if got := fieldValue(d1.Fields, "publisher"); got != "Old Press" {
		t.Fatalf("partial write leaked on error: publisher=%q", got)
	}
	if keys := pending(t, st); len(keys) != 0 {
		t.Fatalf("partial unsynced state on error: %v", keys)
	}
	if !strings.Contains(err.Error(), "999999") {
		t.Fatalf("unexpected error: %v", err)
	}
}
