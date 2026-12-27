package cite

import (
	"testing"
)

func TestZ11ExtendedDateSupport(t *testing.T) {
	parser, err := NewDateParser("en-US")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"range-en-dash", "1995\u20131996", `{"date-parts":[[1995],[1996]]}`},
		{"range-slash", "2021/2026", `{"date-parts":[[2021],[2026]]}`},
		{"range-condensed-short", "1995-96", `{"date-parts":[[1995],[1996]]}`},
		{"range-month-slash", "2021-01/2026-06", `{"date-parts":[[2021,1],[2026,6]]}`},
		{"range-circa-hyphen", "1995-1996~", `{"circa":true,"date-parts":[[1995],[1996]]}`},
		{"range-circa-en-dash", "1995\u20131996~", `{"circa":true,"date-parts":[[1995],[1996]]}`},
		{"approx-ca", "ca. 1995", `{"circa":true,"date-parts":[[1995]]}`},
		{"approx-tilde-prefix", "~2002", `{"circa":true,"date-parts":[[2002]]}`},
		{"approx-tilde-month", "2004-06~", `{"circa":true,"date-parts":[[2004,6]]}`},
		{"approx-ca-month", "ca. 2004-06", `{"circa":true,"date-parts":[[2004,6]]}`},
		{"bce", "429 BCE", `{"date-parts":[[-429]]}`},
		{"bce-dots", "429 B.C.E.", `{"date-parts":[[-429]]}`},
		{"bce-circa", "ca. 429 BCE", `{"circa":true,"date-parts":[[-429]]}`},
		{"bce-range", "429-400 BCE", `{"date-parts":[[-429],[-400]]}`},
		{"quoted-season", `"Spring 1999"`, `{"literal":"Spring 1999"}`},
		{"quoted-circa", `"ca. 1995"`, `{"literal":"ca. 1995"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mustJSON(t, parser.DateToCSL(tc.input, false))
			if got != tc.want {
				t.Fatalf("DateToCSL(%q) = %s, want %s", tc.input, got, tc.want)
			}
		})
	}
}

func TestZ11ExtendedDateItemToCSL(t *testing.T) {
	conv, err := NewConverter("en-US")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		date string
		want string
	}{
		{"range", "1995\u20131996", `{"date-parts":[[1995],[1996]]}`},
		{"slash", "2021/2026", `{"date-parts":[[2021],[2026]]}`},
		{"ca", "ca. 1995", `{"circa":true,"date-parts":[[1995]]}`},
		{"tilde", "~2002", `{"circa":true,"date-parts":[[2002]]}`},
		{"month-tilde", "2004-06~", `{"circa":true,"date-parts":[[2004,6]]}`},
		{"bce", "429 BCE", `{"date-parts":[[-429]]}`},
		{"quoted-spring", `"Spring 1999"`, `{"literal":"Spring 1999"}`},
		{"quoted-ca", `"ca. 1995"`, `{"literal":"ca. 1995"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			csl, err := conv.ItemToCSL(map[string]any{
				"key":      "K1",
				"itemType": "book",
				"title":    "Title",
				"date":     tc.date,
			})
			if err != nil {
				t.Fatal(err)
			}
			got := mustJSON(t, csl["issued"])
			if got != tc.want {
				t.Fatalf("ItemToCSL date %q issued = %s, want %s", tc.date, got, tc.want)
			}
		})
	}
}
