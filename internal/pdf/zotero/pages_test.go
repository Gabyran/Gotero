package zotero

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
)

func wtRotations(t *testing.T, d *pdf.Document) []int {
	t.Helper()
	out := make([]int, d.NumPages())
	for i := range out {
		p, err := d.Page(i)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = p.Rotate
	}
	return out
}

func TestRotatePages(t *testing.T) {
	for _, xs := range []bool{false, true} {
		t.Run(fmt.Sprint("xrefStream=", xs), func(t *testing.T) {
			orig := wtDoc(xs)
			doc := wtOpen(t, orig, "")
			if got := fmt.Sprint(wtRotations(t, doc)); got != "[90 270 0 0 0]" {
				t.Fatalf("source rotations = %s", got)
			}
			out, err := RotatePages(context.Background(), doc, []int{0, 1, 2, 2}, 90)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(out, orig) {
				t.Fatal("rotation must be an incremental update")
			}
			d := wtOpen(t, out, "")
			if got := fmt.Sprint(wtRotations(t, d)); got != "[180 0 180 0 0]" {
				t.Fatalf("rotations = %s", got)
			}
			for i, want := range []int64{180, 0, 180} {
				p, _ := d.Page(i)
				if r, ok := p.Dict["Rotate"].(cos.Int); !ok || int64(r) != want {
					t.Errorf("page %d own /Rotate = %v, want %d", i, p.Dict["Rotate"], want)
				}
			}
			if strings.Contains(string(out[len(orig):]), "\n3 0 obj") {
				t.Error("intermediate node must not be touched")
			}
			out, err = RotatePages(context.Background(), doc, []int{3}, 450)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprint(wtRotations(t, wtOpen(t, out, ""))); got != "[90 270 0 90 0]" {
				t.Fatalf("rotations after 450 = %s", got)
			}
			out, err = RotatePages(context.Background(), doc, []int{4}, 0)
			if err != nil {
				t.Fatal(err)
			}
			if p, _ := wtOpen(t, out, "").Page(4); p.Dict["Rotate"] != cos.Int(0) {
				t.Errorf("rotate by 0 must still write /Rotate 0, got %v", p.Dict["Rotate"])
			}
		})
	}
}

func wtContents(d *pdf.Document, i int) (string, error) {
	p, err := d.Page(i)
	if err != nil {
		return "", err
	}
	b, err := p.Contents()
	return string(b), err
}

type wtLabel struct {
	idx   int64
	s, p  string
	start int64
}

func wtPageLabels(t *testing.T, d *pdf.Document) []wtLabel {
	t.Helper()
	pl := wtDict(d, d.Catalog()["PageLabels"])
	if pl == nil {
		return nil
	}
	if pl["Kids"] != nil {
		t.Fatal("PageLabels must be flattened")
	}
	nums, _ := cos.AsArray(d.Resolve(pl["Nums"]))
	var out []wtLabel
	for i := 0; i+1 < len(nums); i += 2 {
		k, _ := cos.AsInt(d.Resolve(nums[i]))
		v := wtDict(d, nums[i+1])
		s, _ := cos.AsName(d.Resolve(v["S"]))
		st, _ := cos.AsInt(d.Resolve(v["St"]))
		out = append(out, wtLabel{int64(k), string(s), wtStr(d, v["P"]), int64(st)})
	}
	return out
}

func wtAllText(t *testing.T, d *pdf.Document) string {
	t.Helper()
	var b strings.Builder
	c := d.COS()
	c.ForEachObject(func(r cos.Ref) {
		o, err := c.Get(r)
		if err != nil {
			return
		}
		if s, ok := o.(*cos.Stream); ok {
			data, _ := c.StreamData(s)
			b.Write(data)
		}
	})
	return b.String()
}

func wtOutlineTargets(t *testing.T, d *pdf.Document) []int {
	t.Helper()
	pages := map[uint32]int{}
	for i := 0; i < d.NumPages(); i++ {
		p, _ := d.Page(i)
		pages[p.Ref.Num] = i
	}
	target := func(o cos.Object) int {
		arr, _ := cos.AsArray(d.Resolve(o))
		if len(arr) == 0 {
			return -1
		}
		r, ok := arr[0].(cos.Ref)
		if !ok {
			return -2
		}
		if i, ok := pages[r.Num]; ok {
			return i
		}
		return -3
	}
	var out []int
	ol := wtDict(d, d.Catalog()["Outlines"])
	for it, n := wtDict(d, ol["First"]), 0; it != nil && n < 100; it, n = wtDict(d, it["Next"]), n+1 {
		if it["Dest"] != nil {
			out = append(out, target(it["Dest"]))
		} else {
			out = append(out, target(wtDict(d, it["A"])["D"]))
		}
	}
	return out
}

func wtCheckTree(t *testing.T, d *pdf.Document) {
	t.Helper()
	var walk func(o cos.Object, parent cos.Ref, depth int) int
	walk = func(o cos.Object, parent cos.Ref, depth int) int {
		n := wtDict(d, o)
		if depth > 10 || n == nil {
			t.Fatal("broken page tree")
		}
		if depth > 0 {
			if pr, _ := n["Parent"].(cos.Ref); pr != parent {
				t.Errorf("parent = %v, want %v", n["Parent"], parent)
			}
		}
		if ty, _ := cos.AsName(n["Type"]); ty == "Page" {
			return 1
		}
		kids, _ := cos.AsArray(d.Resolve(n["Kids"]))
		total := 0
		ref, _ := o.(cos.Ref)
		for _, k := range kids {
			total += walk(k, ref, depth+1)
		}
		if c, _ := cos.AsInt(n["Count"]); c != total || total == 0 {
			t.Errorf("node %v /Count = %d, leaves = %d", o, c, total)
		}
		return total
	}
	if got := walk(d.Catalog()["Pages"], cos.Ref{}, 0); got != d.NumPages() {
		t.Errorf("tree leaves = %d, pages = %d", got, d.NumPages())
	}
}

func TestDeletePages(t *testing.T) {
	for _, xs := range []bool{false, true} {
		t.Run(fmt.Sprint("xrefStream=", xs), func(t *testing.T) {
			doc := wtOpen(t, wtDoc(xs), "")
			if got := wtPageLabels(t, doc); fmt.Sprint(got) != "[{0 r  0} {2 D  0} {4 A X- 3}]" {
				t.Fatalf("source labels = %v", got)
			}
			out, err := DeletePages(context.Background(), doc, []int{3, 1, 1, 42, -1})
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range []string{"W-UNIQ-P1", "W-UNIQ-P3"} {
				if bytes.Contains(out, []byte(s)) {
					t.Errorf("deleted content %s still in output", s)
				}
			}
			for _, s := range []string{"W-UNIQ-P0", "W-UNIQ-P2", "W-UNIQ-P4"} {
				if !bytes.Contains(out, []byte(s)) {
					t.Errorf("kept content %s missing", s)
				}
			}
			d := wtOpen(t, out, "")
			if d.COS().Repaired() || d.COS().UsesXRefStream() {
				t.Fatal("rewrite must be a clean classic xref file")
			}
			if d.NumPages() != 3 {
				t.Fatalf("pages = %d", d.NumPages())
			}
			for i, want := range []string{"W-UNIQ-P0", "W-UNIQ-P2", "W-UNIQ-P4"} {
				if c, _ := wtContents(d, i); !strings.Contains(c, want) {
					t.Errorf("page %d content = %q", i, c)
				}
			}
			if got := fmt.Sprint(wtRotations(t, d)); got != "[90 0 0]" {
				t.Errorf("rotations = %s", got)
			}
			wtCheckTree(t, d)
			if got := wtPageLabels(t, d); fmt.Sprint(got) != "[{0 r  1} {1 D  1} {2 A X- 3}]" {
				t.Errorf("labels = %v", got)
			}
			if got := fmt.Sprint(wtOutlineTargets(t, d)); got != "[0 0 1 0 2]" {
				t.Errorf("outline targets = %s", got)
			}
			link := wtFind(t, wtAnnots(t, d, 2), "Link")
			dest, _ := cos.AsArray(d.Resolve(link["Dest"]))
			p0, _ := d.Page(0)
			if len(dest) == 0 || dest[0] != p0.Ref {
				t.Errorf("link dest = %v, want first page %v", dest, p0.Ref)
			}
			if sq := wtFind(t, wtAnnots(t, d, 1), "Square"); sq["P"] == nil {
				t.Error("annotation /P lost")
			}
			info := wtDict(d, d.COS().Trailer()["Info"])
			if wtStr(d, info["Title"]) != "W Test" {
				t.Error("Info lost")
			}
		})
	}
}

func TestDeletePagesEncrypted(t *testing.T) {
	for _, fx := range wtEncrypted {
		t.Run(fx.name, func(t *testing.T) {
			doc := wtOpen(t, wtFixture(t, fx.name), fx.pw)
			if got := wtAllText(t, doc); !strings.Contains(got, "W-UNIQ-P1") {
				t.Fatal("fixture content not readable")
			}
			out, err := DeletePages(context.Background(), doc, []int{1})
			if err != nil {
				t.Fatal(err)
			}
			d := wtOpen(t, out, "")
			if d.COS().Encrypted() || d.COS().Trailer()["Encrypt"] != nil {
				t.Fatal("rewritten output must be decrypted")
			}
			if d.NumPages() != 3 {
				t.Fatalf("pages = %d", d.NumPages())
			}
			all := wtAllText(t, d)
			if strings.Contains(all, "W-UNIQ-P1") || bytes.Contains(out, []byte("W-UNIQ-P1")) {
				t.Error("deleted content still present")
			}
			for _, s := range []string{"W-UNIQ-P0", "W-UNIQ-P2", "W-UNIQ-P3"} {
				if !strings.Contains(all, s) {
					t.Errorf("kept content %s missing", s)
				}
			}
			wtCheckTree(t, d)
			if got := fmt.Sprint(wtPageLabels(t, d)); got != "[{0 r  1} {1 D  1}]" {
				t.Errorf("labels = %s", got)
			}
			if got := fmt.Sprint(wtOutlineTargets(t, d)); got != "[0 0 1 2]" {
				t.Errorf("outline targets = %s", got)
			}
		})
	}
}
