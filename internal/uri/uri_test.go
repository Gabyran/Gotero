package uri

import "testing"

func TestParseValidURIs(t *testing.T) {
	cases := []struct {
		raw  string
		want Action
	}{
		{
			raw: "gotero://select/items/ABCD1234",
			want: Action{
				Kind:   SelectItem,
				Scheme: "gotero",
				Key:    "ABCD1234",
			},
		},
		{
			raw: "zotero://select/items/ABCD1234",
			want: Action{
				Kind:   SelectItem,
				Scheme: "zotero",
				Key:    "ABCD1234",
			},
		},
		{
			raw: "GOTERO://SELECT/LIBRARY/ITEMS/Item_Key-01",
			want: Action{
				Kind:   SelectItem,
				Scheme: "gotero",
				Key:    "Item_Key-01",
			},
		},
		{
			raw: "Zotero://Select/Library/Items/WXYZ5678",
			want: Action{
				Kind:   SelectItem,
				Scheme: "zotero",
				Key:    "WXYZ5678",
			},
		},
		{
			raw: "gotero://select/groups/42/items/GRP00001",
			want: Action{
				Kind:    SelectItem,
				Scheme:  "gotero",
				GroupID: "42",
				Key:     "GRP00001",
			},
		},
		{
			raw: "gotero://select/library/collections/COLL0001",
			want: Action{
				Kind:   SelectCollection,
				Scheme: "gotero",
				Key:    "COLL0001",
			},
		},
		{
			raw: "zotero://select/library/collections/COLL_02",
			want: Action{
				Kind:   SelectCollection,
				Scheme: "zotero",
				Key:    "COLL_02",
			},
		},
		{
			raw: "zotero://select/collections/COLL0003",
			want: Action{
				Kind:   SelectCollection,
				Scheme: "zotero",
				Key:    "COLL0003",
			},
		},
		{
			raw: "gotero://open-pdf/items/ATT00001?page=3&annotation=ABCD1234",
			want: Action{
				Kind:          OpenPDF,
				Scheme:        "gotero",
				Key:           "ATT00001",
				Page:          3,
				AnnotationKey: "ABCD1234",
			},
		},
		{
			raw: "zotero://open-pdf/items/ATT00001?page=3&annotation=ABCD1234",
			want: Action{
				Kind:          OpenPDF,
				Scheme:        "zotero",
				Key:           "ATT00001",
				Page:          3,
				AnnotationKey: "ABCD1234",
			},
		},
		{
			raw: "gotero://open-pdf/library/items/ATT00002",
			want: Action{
				Kind:   OpenPDF,
				Scheme: "gotero",
				Key:    "ATT00002",
			},
		},
		{
			raw: "zotero://open-pdf/library/items/ATT00003?page=1",
			want: Action{
				Kind:   OpenPDF,
				Scheme: "zotero",
				Key:    "ATT00003",
				Page:   1,
			},
		},
		{
			raw: "gotero://open-pdf/library/items/ATT00004?annotation=ANN_01",
			want: Action{
				Kind:          OpenPDF,
				Scheme:        "gotero",
				Key:           "ATT00004",
				AnnotationKey: "ANN_01",
			},
		},
	}
	for _, tc := range cases {
		got, err := Parse(tc.raw)
		if err != nil {
			t.Fatalf("Parse(%q) returned unexpected error: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("Parse(%q) = %+v, want %+v", tc.raw, got, tc.want)
		}
	}
}

func TestParseRejectsInvalidURIs(t *testing.T) {
	bad := []string{
		"",
		"   ",
		"http://select/items/ABCD1234",
		"https://zotero.org/items/ABCD1234",
		"file:///tmp/x.pdf",
		"foo://select/items/ABCD1234",
		"gotero:select/items/ABCD1234",
		"gotero:///select/items/ABCD1234",
		"gotero://delete/items/ABCD1234",
		"gotero://item/ABCD1234",
		"gotero://select/notes/ABCD1234",
		"gotero://open-pdf/collections/COLL0001",
		"gotero://select/library",
		"gotero://select/items",
		"gotero://select/items/",
		"gotero://select/library/items/",
		"gotero://select/library/collections/",
		"gotero://open-pdf/items/",
		"gotero://select/items/ABCD1234/extra",
		"gotero://select/items/..",
		"gotero://select/items/.",
		"gotero://select/library/../items/ABCD1234",
		"gotero://select/items/ABCD..1234",
		"gotero://select/items/%2e%2e",
		"gotero://select/items/ABCD%2F1234",
		"gotero://select/items/ABCD\\1234",
		"gotero://select/items/ABCD$1234",
		"gotero://select/items/ABCD%201234",
		"gotero://open-pdf/items/ATT00001?page=0",
		"gotero://open-pdf/items/ATT00001?page=-3",
		"gotero://open-pdf/items/ATT00001?page=abc",
		"gotero://open-pdf/items/ATT00001?page=",
		"gotero://open-pdf/items/ATT00001?annotation=",
		"gotero://open-pdf/items/ATT00001?annotation=../bad",
		"gotero://open-pdf/items/ATT00001?page=2&annotation=bad.key",
		"gotero://select/groups/../items/ABCD1234",
		"gotero://select/groups/abc/items/ABCD1234",
	}
	for _, raw := range bad {
		if got, err := Parse(raw); err == nil {
			t.Fatalf("Parse(%q) succeeded with %+v, want error", raw, got)
		}
	}
}

func TestFormatRoundTrip(t *testing.T) {
	itemURI := FormatSelectItem("ABCD_12-34")
	if itemURI == "" {
		t.Fatal("FormatSelectItem returned empty string")
	}
	if !HasScheme(itemURI) {
		t.Fatalf("FormatSelectItem(%q) missing scheme", itemURI)
	}
	gotItem, err := Parse(itemURI)
	if err != nil {
		t.Fatalf("Parse(FormatSelectItem) error: %v", err)
	}
	wantItem := Action{Kind: SelectItem, Scheme: "gotero", Key: "ABCD_12-34"}
	if gotItem != wantItem {
		t.Fatalf("round-trip item = %+v, want %+v", gotItem, wantItem)
	}

	pdfURI := FormatOpenPDF("ATT00001", 3, "ANNOT-01")
	if pdfURI == "" {
		t.Fatal("FormatOpenPDF returned empty string")
	}
	gotPDF, err := Parse(pdfURI)
	if err != nil {
		t.Fatalf("Parse(FormatOpenPDF) error: %v", err)
	}
	wantPDF := Action{Kind: OpenPDF, Scheme: "gotero", Key: "ATT00001", Page: 3, AnnotationKey: "ANNOT-01"}
	if gotPDF != wantPDF {
		t.Fatalf("round-trip pdf = %+v, want %+v", gotPDF, wantPDF)
	}

	plainPDFURI := FormatOpenPDF("ATT00002", 0, "")
	gotPlain, err := Parse(plainPDFURI)
	if err != nil {
		t.Fatalf("Parse(FormatOpenPDF plain) error: %v", err)
	}
	wantPlain := Action{Kind: OpenPDF, Scheme: "gotero", Key: "ATT00002"}
	if gotPlain != wantPlain {
		t.Fatalf("round-trip plain pdf = %+v, want %+v", gotPlain, wantPlain)
	}

	if got := FormatSelectItem(""); got != "" {
		t.Fatalf("FormatSelectItem empty = %q, want empty", got)
	}
	if got := FormatSelectItem("../bad"); got != "" {
		t.Fatalf("FormatSelectItem traversal = %q, want empty", got)
	}
	if got := FormatOpenPDF("../bad", 1, ""); got != "" {
		t.Fatalf("FormatOpenPDF bad key = %q, want empty", got)
	}
	if got := FormatOpenPDF("ATT00001", 1, "../bad"); got != "" {
		t.Fatalf("FormatOpenPDF bad annot = %q, want empty", got)
	}
}

func TestHasScheme(t *testing.T) {
	if !HasScheme("gotero://select/items/ABC") {
		t.Fatal("expected gotero:// to match")
	}
	if !HasScheme("ZOTERO://open-pdf/items/ABC") {
		t.Fatal("expected ZOTERO:// to match")
	}
	if !HasScheme("  gotero://open-pdf/library/items/ABC ") {
		t.Fatal("expected trimmed gotero:// to match")
	}
	if HasScheme("/tmp/style.csl") {
		t.Fatal("unexpected match for .csl path")
	}
	if HasScheme("https://zotero.org/styles") {
		t.Fatal("unexpected match for https URL")
	}
}
