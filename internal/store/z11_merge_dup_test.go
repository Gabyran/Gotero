package store

import (
	"context"
	"slices"
	"testing"

	"gotero/internal/itemdata"
	"gotero/internal/sync"
)

func z11LibPutItem(t *testing.T, st *Store, key string, data map[string]any) int64 {
	t.Helper()
	data["key"] = key
	if err := st.PutObject(context.Background(), userLib, sync.TypeItem, &sync.Object{
		Key:     key,
		Version: 1,
		Synced:  true,
		Data:    data,
	}); err != nil {
		t.Fatal(err)
	}
	id, err := st.itemID(userLib, key)
	if err != nil || id == 0 {
		t.Fatalf("item %s lookup: id=%d err=%v", key, id, err)
	}
	return id
}

func z11LibActiveChildURLs(t *testing.T, st *Store, parent int64) []string {
	t.Helper()
	kids, err := st.childIDs([]int64{parent})
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, kid := range kids {
		ref, err := st.itemRef(kid)
		if err != nil {
			t.Fatal(err)
		}
		if ref.deleted {
			continue
		}
		kd, err := st.ItemData(kid)
		if err != nil {
			t.Fatal(err)
		}
		if itemdata.String(kd["itemType"]) == "attachment" && itemdata.String(kd["linkMode"]) == "linked_url" {
			urls = append(urls, itemdata.String(kd["url"]))
		}
	}
	slices.Sort(urls)
	return urls
}

func TestZ11LibMergeItemsKeepsDistinctWebLinkAttachments(t *testing.T) {
	st := openTestStore(t)
	master := z11LibPutItem(t, st, "MITEM001", map[string]any{
		"itemType": "journalArticle",
		"title":    "Master Paper",
	})
	other1 := z11LibPutItem(t, st, "OITEM001", map[string]any{
		"itemType": "journalArticle",
		"title":    "Other Paper 1",
	})
	other2 := z11LibPutItem(t, st, "OITEM002", map[string]any{
		"itemType": "journalArticle",
		"title":    "Other Paper 2",
	})

	z11LibPutItem(t, st, "WLINK001", map[string]any{
		"itemType":   "attachment",
		"parentItem": "MITEM001",
		"linkMode":   "linked_url",
		"title":      "Publisher Page",
		"url":        "https://example.org/paper/a",
	})
	z11LibPutItem(t, st, "WLINK002", map[string]any{
		"itemType":   "attachment",
		"parentItem": "OITEM001",
		"linkMode":   "linked_url",
		"title":      "Preprint Mirror",
		"url":        "https://arxiv.org/abs/2401.00001",
	})
	z11LibPutItem(t, st, "WLINK003", map[string]any{
		"itemType":   "attachment",
		"parentItem": "OITEM002",
		"linkMode":   "linked_url",
		"title":      "Dataset Link",
		"url":        "https://example.org/paper/a?format=supp",
	})

	if err := st.MergeItems(master, []int64{other1, other2}, nil); err != nil {
		t.Fatalf("MergeItems failed: %v", err)
	}

	got := z11LibActiveChildURLs(t, st, master)
	want := []string{
		"https://arxiv.org/abs/2401.00001",
		"https://example.org/paper/a",
		"https://example.org/paper/a?format=supp",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("active web link attachments = %v, want %v", got, want)
	}
}

func TestZ11LibMergeItemsDeduplicatesIdenticalWebLinkAttachments(t *testing.T) {
	st := openTestStore(t)
	master := z11LibPutItem(t, st, "MDUP0001", map[string]any{
		"itemType": "journalArticle",
		"title":    "Master Dedup",
	})
	other := z11LibPutItem(t, st, "ODUP0001", map[string]any{
		"itemType": "journalArticle",
		"title":    "Other Dedup",
	})

	z11LibPutItem(t, st, "WLKEEP01", map[string]any{
		"itemType":   "attachment",
		"parentItem": "MDUP0001",
		"linkMode":   "linked_url",
		"title":      "Canonical URL",
		"url":        "https://example.org/articles/42",
	})
	dupID := z11LibPutItem(t, st, "WLDUP001", map[string]any{
		"itemType":   "attachment",
		"parentItem": "ODUP0001",
		"linkMode":   "linked_url",
		"title":      "Duplicate URL",
		"url":        "  HTTPS://EXAMPLE.ORG:443/articles/42/  ",
	})
	z11LibPutItem(t, st, "WLKEEP02", map[string]any{
		"itemType":   "attachment",
		"parentItem": "ODUP0001",
		"linkMode":   "linked_url",
		"title":      "Different URL",
		"url":        "https://example.org/articles/42?lang=en",
	})

	if err := st.MergeItems(master, []int64{other}, nil); err != nil {
		t.Fatalf("MergeItems failed: %v", err)
	}

	got := z11LibActiveChildURLs(t, st, master)
	want := []string{
		"https://example.org/articles/42",
		"https://example.org/articles/42?lang=en",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("deduplicated web link attachments = %v, want %v", got, want)
	}

	dupRef, err := st.itemRef(dupID)
	if err != nil {
		t.Fatal(err)
	}
	if !dupRef.deleted {
		t.Fatalf("duplicate web link %d should be trashed", dupID)
	}
}

func TestZ11LibMergeItemsRejectsDirectMergeOfDistinctWebLinkAttachments(t *testing.T) {
	st := openTestStore(t)
	wlA := z11LibPutItem(t, st, "DIRWL001", map[string]any{
		"itemType": "attachment",
		"linkMode": "linked_url",
		"title":    "Link A",
		"url":      "https://example.com/alpha",
	})
	wlB := z11LibPutItem(t, st, "DIRWL002", map[string]any{
		"itemType": "attachment",
		"linkMode": "linked_url",
		"title":    "Link B",
		"url":      "https://example.com/beta",
	})
	fileAtt := z11LibPutItem(t, st, "DIRFL001", map[string]any{
		"itemType":    "attachment",
		"linkMode":    "imported_file",
		"title":       "Paper.pdf",
		"contentType": "application/pdf",
		"filename":    "paper.pdf",
	})

	if err := st.MergeItems(wlA, []int64{wlB}, nil); err == nil {
		t.Fatal("expected MergeItems on two web link attachments with different URLs to fail")
	}
	refB, err := st.itemRef(wlB)
	if err != nil {
		t.Fatal(err)
	}
	if refB.deleted {
		t.Fatal("rejected merge must not trash wlB")
	}

	if err := st.MergeItems(wlA, []int64{fileAtt}, nil); err == nil {
		t.Fatal("expected MergeItems mixing linked_url and imported_file attachment to fail")
	}
	refF, err := st.itemRef(fileAtt)
	if err != nil {
		t.Fatal(err)
	}
	if refF.deleted {
		t.Fatal("rejected merge must not trash fileAtt")
	}
}

func TestZ11LibDupISBNBoundaryNormalizationAndValidation(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "isbn10 with uppercase X check digit", raw: "0-8044-2957-X", want: "9780804429573"},
		{name: "isbn10 with lowercase x check digit", raw: "080442957x", want: "9780804429573"},
		{name: "isbn13 matching X-check isbn10", raw: "978-0-8044-2957-3", want: "9780804429573"},
		{name: "isbn10 with spaces and 0 check digit", raw: "0 321 14653 0", want: "9780321146533"},
		{name: "isbn13 with nbsp", raw: "978\u00a00\u00a0321\u00a014653\u00a03", want: "9780321146533"},
		{name: "isbn13 with en-dash", raw: "978\u20130\u2013306\u201340615\u20137", want: "9780306406157"},
		{name: "valid 979 isbn13", raw: "979-10-90636-07-1", want: "9791090636071"},
		{name: "13 non-digit characters", raw: "NOTANISBN1234", want: ""},
		{name: "13 digits wrong prefix", raw: "1234567890128", want: ""},
		{name: "13 digits invalid check digit", raw: "9780306406158", want: ""},
		{name: "10 chars invalid check char Z", raw: "0-306-40615-Z", want: ""},
		{name: "10 digits invalid check digit", raw: "0-306-40615-9", want: ""},
		{name: "10 chars X not at end", raw: "0-8044-295X-0", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := dupISBN(tc.raw); got != tc.want {
				t.Fatalf("dupISBN(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}

	multiCases := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "slash separated",
			raw:  "0-8044-2957-X / 979-10-90636-07-1",
			want: []string{"9780804429573", "9791090636071"},
		},
		{
			name: "space separated",
			raw:  "978-0-306-40615-7 979-10-90636-07-1",
			want: []string{"9780306406157", "9791090636071"},
		},
		{
			name: "prefix and binding qualifiers",
			raw:  "ISBN: 0-306-40615-2 (pbk.), 978-3-16-148410-0 (hardcover)",
			want: []string{"9780306406157", "9783161484100"},
		},
		{
			name: "deduplicates equivalent 10 and 13",
			raw:  "0-306-40615-2; 978-0-306-40615-7",
			want: []string{"9780306406157"},
		},
	}
	for _, tc := range multiCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := dupISBNs(tc.raw); !slices.Equal(got, tc.want) {
				t.Fatalf("dupISBNs(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestZ11LibFindDuplicatesISBN10XAnd979AndMultiISBN(t *testing.T) {
	st := openTestStore(t)
	a := z11LibPutItem(t, st, "ISBNX001", map[string]any{
		"itemType": "book",
		"title":    "Book X Alpha",
		"ISBN":     "0-8044-2957-x",
	})
	b := z11LibPutItem(t, st, "ISBNX002", map[string]any{
		"itemType": "book",
		"title":    "Completely Different Title",
		"ISBN":     "978-0-8044-2957-3",
	})
	c := z11LibPutItem(t, st, "ISBN9791", map[string]any{
		"itemType": "book",
		"title":    "French 979 Edition",
		"ISBN":     "979-10-90636-07-1",
	})
	d := z11LibPutItem(t, st, "ISBN9792", map[string]any{
		"itemType": "book",
		"title":    "Multi ISBN Entry",
		"ISBN":     "978-0-306-40615-7 / 9791090636071",
	})
	z11LibPutItem(t, st, "ISBNBAD1", map[string]any{
		"itemType": "book",
		"title":    "Garbage One",
		"ISBN":     "NOTANISBN1234",
	})
	z11LibPutItem(t, st, "ISBNBAD2", map[string]any{
		"itemType": "book",
		"title":    "Garbage Two",
		"ISBN":     "NOTANISBN1234",
	})

	groups, err := st.FindDuplicates(1)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]int64{{a, b}, {c, d}}
	if len(groups) != len(want) {
		t.Fatalf("FindDuplicates groups = %v, want %v", groups, want)
	}
	for i := range want {
		if !slices.Equal(groups[i], want[i]) {
			t.Fatalf("group %d = %v, want %v", i, groups[i], want[i])
		}
	}
}
