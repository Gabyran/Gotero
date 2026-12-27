package store

import "testing"

func TestZ11ParseQuickSearchTokensAndAST(t *testing.T) {
	t.Run("mixed free text and short prefixes with quotes range and negation", func(t *testing.T) {
		q := `crispr by:smith tag:"to read" year:1970-2000 -tag:draft`
		got := ParseQuickSearch(q)
		if !got.HasSyntax {
			t.Fatalf("expected HasSyntax=true for %q", q)
		}
		if got.Root == nil {
			t.Fatalf("expected non-nil AST Root for %q", q)
		}
		type wantCond struct {
			start, end int
			raw        string
			field      string
			op         string
			val        string
			valEnd     string
			negated    bool
			valid      bool
		}
		wants := []wantCond{
			{7, 15, "by:smith", "creator", "contains", "smith", "", false, true},
			{16, 29, `tag:"to read"`, "tag", "is", "to read", "", false, true},
			{30, 44, "year:1970-2000", "year", "between", "1970", "2000", false, true},
			{45, 55, "-tag:draft", "tag", "is", "draft", "", true, true},
		}
		if len(got.Conditions) != len(wants) {
			t.Fatalf("conditions len = %d, want %d: %+v", len(got.Conditions), len(wants), got.Conditions)
		}
		runes := []rune(q)
		for i, w := range wants {
			c := got.Conditions[i]
			if c.Start != w.start || c.End != w.end {
				t.Errorf("cond[%d] span = [%d,%d], want [%d,%d]", i, c.Start, c.End, w.start, w.end)
			}
			if string(runes[c.Start:c.End]) != w.raw || c.Raw != w.raw {
				t.Errorf("cond[%d] raw = %q (slice %q), want %q", i, c.Raw, string(runes[c.Start:c.End]), w.raw)
			}
			if c.Field != w.field || c.Operator != w.op || c.Value != w.val || c.ValueEnd != w.valEnd || c.Negated != w.negated || c.Valid != w.valid {
				t.Errorf("cond[%d] = %+v, want %+v", i, c, w)
			}
		}
	})

	t.Run("natural language grouping and same-field value disjunction", func(t *testing.T) {
		q := "creator is smith and (tag is foo or bar)"
		got := ParseQuickSearch(q)
		if !got.HasSyntax || got.Root == nil {
			t.Fatalf("expected valid syntax AST: %+v", got)
		}
		if len(got.Conditions) != 3 {
			t.Fatalf("conditions = %+v, want 3 conditions", got.Conditions)
		}
		if got.Conditions[0].Start != 0 || got.Conditions[0].End != 16 || got.Conditions[0].Field != "creator" || got.Conditions[0].Value != "smith" || !got.Conditions[0].Valid {
			t.Errorf("cond[0] = %+v", got.Conditions[0])
		}
		if got.Conditions[1].Start != 22 || got.Conditions[1].End != 32 || got.Conditions[1].Field != "tag" || got.Conditions[1].Value != "foo" || !got.Conditions[1].Valid {
			t.Errorf("cond[1] = %+v", got.Conditions[1])
		}
		if got.Conditions[2].Start != 36 || got.Conditions[2].End != 39 || got.Conditions[2].Field != "tag" || got.Conditions[2].Value != "bar" || !got.Conditions[2].Valid {
			t.Errorf("cond[2] = %+v", got.Conditions[2])
		}
	})

	t.Run("natural language between ranges and unicode rune spans", func(t *testing.T) {
		q := "tag:poesía added between 2024-02 and 2024-06 and number of tags between 2 and 5"
		got := ParseQuickSearch(q)
		if !got.HasSyntax || len(got.Conditions) != 3 {
			t.Fatalf("got = %+v", got)
		}
		runes := []rune(q)
		if string(runes[got.Conditions[0].Start:got.Conditions[0].End]) != "tag:poesía" || got.Conditions[0].Value != "poesía" {
			t.Errorf("unicode cond[0] = %+v", got.Conditions[0])
		}
		if string(runes[got.Conditions[1].Start:got.Conditions[1].End]) != "added between 2024-02 and 2024-06" ||
			got.Conditions[1].Field != "dateAdded" || got.Conditions[1].Operator != "between" ||
			got.Conditions[1].Value != "2024-02" || got.Conditions[1].ValueEnd != "2024-06" || !got.Conditions[1].Valid {
			t.Errorf("between date cond[1] = %+v", got.Conditions[1])
		}
		if string(runes[got.Conditions[2].Start:got.Conditions[2].End]) != "number of tags between 2 and 5" ||
			got.Conditions[2].Field != "numTags" || got.Conditions[2].Operator != "between" ||
			got.Conditions[2].Value != "2" || got.Conditions[2].ValueEnd != "5" || !got.Conditions[2].Valid {
			t.Errorf("between count cond[2] = %+v", got.Conditions[2])
		}
	})

	t.Run("invalid or incomplete prefixes marked invalid and plain text has no syntax", func(t *testing.T) {
		incomplete := ParseQuickSearch("year:notayear tag:")
		if incomplete.HasSyntax {
			t.Fatalf("expected HasSyntax=false when all conditions invalid/incomplete: %+v", incomplete)
		}
		if len(incomplete.Conditions) != 2 || incomplete.Conditions[0].Valid || incomplete.Conditions[1].Valid {
			t.Fatalf("expected 2 invalid conditions, got %+v", incomplete.Conditions)
		}

		plain := ParseQuickSearch("attention is all you need and transformers")
		if plain.HasSyntax || len(plain.Conditions) != 0 {
			t.Fatalf("expected plain text to have HasSyntax=false and 0 conditions: %+v", plain)
		}
	})
}

func TestZ11ParseQuickSearchNumericAndInvalidTextComparisons(t *testing.T) {
	vol := ParseQuickSearch("volume > 5")
	if !vol.HasSyntax || len(vol.Conditions) != 1 {
		t.Fatalf("expected valid numeric comparison for 'volume > 5', got %+v", vol)
	}
	if vol.Conditions[0].Field != "volume" || vol.Conditions[0].Operator != ">" || vol.Conditions[0].Value != "5" || !vol.Conditions[0].Valid {
		t.Fatalf("unexpected volume condition: %+v", vol.Conditions[0])
	}

	for _, bad := range []string{"title > foo", "creator >= smith", "tag < draft", "volume > notanumber"} {
		got := ParseQuickSearch(bad)
		if got.HasSyntax {
			t.Errorf("%q should have HasSyntax=false, got %+v", bad, got)
		}
		for _, c := range got.Conditions {
			if c.Valid {
				t.Errorf("%q produced Valid=true condition %+v", bad, c)
			}
		}
	}
}
