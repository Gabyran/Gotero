package cos

import (
	"bytes"
	"fmt"
	"math"
	"math/rand"
	"os"
	"testing"
)

type wp1Step struct {
	obj Object
	err error
	pos int
}

func wp1Drain(p *Parser, maxSteps int) []wp1Step {
	lx := p.Lexer()
	b := lx.Bytes()
	var out []wp1Step
	for len(out) < maxSteps {
		o, err := p.Parse()
		pos := lx.Pos()
		out = append(out, wp1Step{obj: o, err: err, pos: pos})
		if err != nil {
			if pos >= len(b) {
				break
			}
			lx.SetPos(pos + 1)
		}
	}
	return out
}

func wp1EqualObj(a, b Object) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	switch va := a.(type) {
	case Null:
		_, ok := b.(Null)
		return ok
	case Bool:
		vb, ok := b.(Bool)
		return ok && va == vb
	case Int:
		vb, ok := b.(Int)
		return ok && va == vb
	case Real:
		vb, ok := b.(Real)
		return ok && math.Float64bits(float64(va)) == math.Float64bits(float64(vb))
	case Name:
		vb, ok := b.(Name)
		return ok && va == vb
	case String:
		vb, ok := b.(String)
		return ok && va == vb
	case Keyword:
		vb, ok := b.(Keyword)
		return ok && va == vb
	case Ref:
		vb, ok := b.(Ref)
		return ok && va == vb
	case Array:
		vb, ok := b.(Array)
		if !ok || len(va) != len(vb) {
			return false
		}
		for i := range va {
			if !wp1EqualObj(va[i], vb[i]) {
				return false
			}
		}
		return true
	case Dict:
		vb, ok := b.(Dict)
		if !ok || len(va) != len(vb) {
			return false
		}
		for k, v := range va {
			v2, exists := vb[k]
			if !exists || !wp1EqualObj(v, v2) {
				return false
			}
		}
		return true
	}
	return false
}

func wp1EqualErr(a, b error) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Error() == b.Error()
}

func wp1AssertSameSequence(t *testing.T, label string, data []byte) {
	t.Helper()
	want := wp1Drain(NewParser(data), 100000)
	got := wp1Drain(NewContentParser(data), 100000)
	if len(got) != len(want) {
		t.Fatalf("%s: step count got %d want %d (input=%q)", label, len(got), len(want), data)
	}
	for i := range want {
		if !wp1EqualErr(got[i].err, want[i].err) {
			t.Fatalf("%s: step %d err got %v want %v (input=%q)", label, i, got[i].err, want[i].err, data)
		}
		if !wp1EqualObj(got[i].obj, want[i].obj) {
			t.Fatalf("%s: step %d obj got %#v (%T) want %#v (%T) (input=%q)", label, i, got[i].obj, got[i].obj, want[i].obj, want[i].obj, data)
		}
		if got[i].pos != want[i].pos {
			t.Fatalf("%s: step %d pos got %d want %d (input=%q)", label, i, got[i].pos, want[i].pos, data)
		}
	}
}

func TestWP1ContentParserNoIndirectRef(t *testing.T) {
	src := []byte("1 0 R 42 65535 R")
	np := wp1Drain(NewParser(src), 32)
	if len(np) != 3 || !wp1EqualObj(np[0].obj, Ref{Num: 1, Gen: 0}) || !wp1EqualObj(np[1].obj, Ref{Num: 42, Gen: 65535}) || np[2].err == nil {
		t.Fatalf("NewParser indirect ref changed: %#v", np)
	}

	cp := wp1Drain(NewContentParser(src), 32)
	want := []Object{Int(1), Int(0), Keyword("R"), Int(42), Int(65535), Keyword("R")}
	if len(cp) != len(want)+1 {
		t.Fatalf("NewContentParser steps got %d want %d: %#v", len(cp), len(want)+1, cp)
	}
	for i, w := range want {
		if cp[i].err != nil || !wp1EqualObj(cp[i].obj, w) {
			t.Fatalf("step %d got (%#v, %v) want %#v", i, cp[i].obj, cp[i].err, w)
		}
	}

	arrSrc := []byte("[1 0 R 2 3 R]")
	arrNP, err := NewParser(arrSrc).Parse()
	if err != nil || !wp1EqualObj(arrNP, Array{Ref{Num: 1, Gen: 0}, Ref{Num: 2, Gen: 3}}) {
		t.Fatalf("NewParser array ref changed: %#v, %v", arrNP, err)
	}
	arrCP, err := NewContentParser(arrSrc).Parse()
	if err != nil || !wp1EqualObj(arrCP, Array{Int(1), Int(0), Keyword("R"), Int(2), Int(3), Keyword("R")}) {
		t.Fatalf("NewContentParser array got %#v, %v", arrCP, err)
	}

	dictSrc := []byte("<< /A 1 0 R /B 9 >>")
	dictNP, err := NewParser(dictSrc).Parse()
	if err != nil || !wp1EqualObj(dictNP, Dict{"A": Ref{Num: 1, Gen: 0}, "B": Int(9)}) {
		t.Fatalf("NewParser dict ref changed: %#v, %v", dictNP, err)
	}
	dictCP, err := NewContentParser(dictSrc).Parse()
	if err != nil || !wp1EqualObj(dictCP, Dict{"A": Int(1), "B": Int(9)}) {
		t.Fatalf("NewContentParser dict got %#v, %v", dictCP, err)
	}
}

func TestWP1ContentParserDifferentialCorpus(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			"all_operators",
			"q Q cm m l c v y h re f F f* S s B B* b b* n W W* w J j M d ri i gs CS cs SC SCN sc scn G g RG rg K k sh Do BT ET Tc Tw Tz TL Tf Tr Ts Td TD Tm T* Tj TJ ' \" d0 d1 BMC BDC EMC MP DP BX EX BI ID EI",
		},
		{
			"keywords_booleans_null",
			"true false null trueX falseX nullX True FALSE NULL",
		},
		{
			"numbers_fixed_and_edge",
			"0 -0 +0 1 -1 20 255 256 -256 4095 4096 999999 -999999 0.0 -0.0 +0.0 .5 -.5 +.5 5. -5. 00000000000000000000.5 15.81 -15.81 1603.98 2816.1499 0.561 0.1 151.199 0.0000000000000000000001 0.00000000000000000000001 9007199254740991 9007199254740992 900719925474099.1 900719925474098.9 9223372036854775799 -9223372036854775799 9223372036854775800 9999999999999999999999",
		},
		{
			"numbers_quirks",
			"1.2.3 1.2.3.4 1.2.3e4 1.5e2 1.5e-2 1.5E+10 1.5e2foo 1.5e999 1e5 --5 +-5 -+5 ++5 --1.5e2 + - . -. +. .. +abc -foo .bar 123abc 1.2abc -0.000000000000000000000000",
		},
		{
			"strings_and_escapes",
			`(hello) (a(b(c))d) (\n\r\t\b\f\\\(\)\101\7\00\089) (line1\` + "\r\n" + `line2\` + "\n" + `line3) <48656c6c6f> <486> <48 65 zz 6c> <4865`,
		},
		{
			"unterminated_literal_string",
			"1 2 (unterminated string",
		},
		{
			"names",
			"/F1 /A#20B /Bad#ZZ / #20 /TT0 /DeviceRGB /GS0 /",
		},
		{
			"comments_and_whitespace",
			"\x00\t\f\r\n % comment 1\n1 2%comment2\r3.5 %eof comment",
		},
		{
			"delimiters_and_malformed",
			"] >> > ) { } [1 2 >> 3] [1 2 endobj 3] << /A >> << /A null /B 1 >> << 123 /K 4 >> << /K ] /M 2 >> << /K endobj /X 1 >>",
		},
		{
			"nested_arrays_and_dicts",
			"[(Hello) -20.5 (World) 120] TJ /Span << /MCID 0 /Arr [1 2.5 (x) << /Sub true >>] >> BDC",
		},
		{
			"deep_nesting_error",
			string(bytes.Repeat([]byte("["), 70)) + "1" + string(bytes.Repeat([]byte("]"), 70)),
		},
		{
			"vector_circle_sequence",
			"0 TL\nq\n0.1 0 0 0.1 0 0 cm\n0.561 0.231 0.322 rg\nq 1 0 0 1 1603.98 2816.1499 cm\n0 0 m\n4.19 0 8.22 1.67 11.18 4.63 c\n14.15 7.6 15.81 11.62 15.81 15.81 c\nh\nf\nQ\nQ\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wp1AssertSameSequence(t, tc.name, []byte(tc.src))
		})
	}
}

func TestWP1ContentParserDifferentialFuzzRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	tokPool := []string{
		"0", "1", "-1", "20", "4095", "4096", "-257", "99999",
		"0.0", "-0.0", "15.81", "-15.81", ".5", "5.", "1.2.3", "1.5e2", "1e5",
		"--3", "+-", ".", "+", "-", "123abc", "9223372036854775800",
		"q", "Q", "cm", "m", "l", "c", "h", "f", "S", "re", "rg", "BT", "ET", "TJ", "Do",
		"true", "false", "null", "endobj", "stream",
		"[", "]", "<<", ">>", "{", "}", ">", ")",
		"/F1", "/A#20B", "/",
		"(abc)", "(a(b)\\n\\101)", "<4142>", "<414>",
		"% comment\n", " ", "\n", "\r\n", "\t", "\x00",
	}

	for i := 0; i < 300; i++ {
		var buf bytes.Buffer
		nToks := 5 + rng.Intn(60)
		for j := 0; j < nToks; j++ {
			buf.WriteString(tokPool[rng.Intn(len(tokPool))])
			if rng.Intn(3) != 0 {
				buf.WriteByte(' ')
			}
		}
		wp1AssertSameSequence(t, fmt.Sprintf("structured_%d", i), buf.Bytes())
	}

	for i := 0; i < 200; i++ {
		raw := make([]byte, 1+rng.Intn(160))
		for j := range raw {
			b := byte(rng.Intn(256))
			if b == 'R' {
				b = 'X'
			}
			raw[j] = b
		}
		wp1AssertSameSequence(t, fmt.Sprintf("raw_%d", i), raw)
	}
}

func TestWP1ContentParserLexerPosSync(t *testing.T) {
	src := []byte("q 1 0 0 1 10.5 20.25 cm BI /W 1 /H 1 ID \x01\x02\x03 EI 0 0 m 5.5 6.5 l S Q")
	pRef := NewParser(src)
	pFast := NewContentParser(src)
	for {
		o1, e1 := pRef.Parse()
		o2, e2 := pFast.Parse()
		if !wp1EqualErr(e1, e2) || !wp1EqualObj(o1, o2) || pRef.Lexer().Pos() != pFast.Lexer().Pos() {
			t.Fatalf("mismatch: ref=(%#v,%v,%d) fast=(%#v,%v,%d)", o1, e1, pRef.Lexer().Pos(), o2, e2, pFast.Lexer().Pos())
		}
		if e1 != nil {
			break
		}
		if kw, ok := o1.(Keyword); ok && kw == "BI" {
			idx := bytes.Index(src[pRef.Lexer().Pos():], []byte("EI"))
			if idx < 0 {
				t.Fatal("missing EI")
			}
			jump := pRef.Lexer().Pos() + idx + 2
			pRef.Lexer().SetPos(jump)
			pFast.Lexer().SetPos(jump)
		}
	}
}

func wp1BuildSyntheticVectorStream(circles int) []byte {
	var buf bytes.Buffer
	buf.Grow(circles * 320)
	buf.WriteString("0 TL\nq\n0.1 0 0 0.1 0 0 cm\n0.561 0.231 0.322 rg\n")
	for i := 0; i < circles; i++ {
		x := 100.25 + float64(i)*0.37
		y := 200.50 + float64(i%997)*0.41
		fmt.Fprintf(&buf, "q 1 0 0 1 %.2f %.4f cm\n", x, y)
		buf.WriteString("0 0 m\n4.19 0 8.22 1.67 11.18 4.63 c\n14.15 7.6 15.81 11.62 15.81 15.81 c\n15.81 20 14.15 24.03 11.18 26.99 c\n8.22 29.96 4.19 31.62 0 31.62 c\n-4.19 31.62 -8.22 29.96 -11.18 26.99 c\n-14.15 24.03 -15.81 20 -15.81 15.81 c\n-15.81 11.62 -14.15 7.6 -11.18 4.63 c\n-8.22 1.67 -4.19 0 0 0 c\nh\nf\nQ\n")
		fmt.Fprintf(&buf, "q 1 0 0 1 %.2f %.4f cm\n", x, y)
		buf.WriteString("0 0 m\n4.19 0 8.22 1.67 11.18 4.63 c\n14.15 7.6 15.81 11.62 15.81 15.81 c\nh\nS\nQ\n")
	}
	buf.WriteString("Q\n")
	return buf.Bytes()
}

func wp1CountTokens(newFn func([]byte) *Parser, data []byte) int {
	p := newFn(data)
	lx := p.Lexer()
	n := 0
	for {
		_, err := p.Parse()
		if err != nil {
			if lx.Pos() >= len(data) {
				break
			}
			lx.SetPos(lx.Pos() + 1)
			continue
		}
		n++
	}
	return n
}

func TestWP1ContentParserAllocReduction(t *testing.T) {
	data := wp1BuildSyntheticVectorStream(2000)
	wantCount := wp1CountTokens(NewParser, data)
	gotCount := wp1CountTokens(NewContentParser, data)
	if gotCount != wantCount {
		t.Fatalf("token count mismatch: got %d want %d", gotCount, wantCount)
	}

	baseAllocs := testing.AllocsPerRun(3, func() {
		wp1CountTokens(NewParser, data)
	})
	fastAllocs := testing.AllocsPerRun(3, func() {
		wp1CountTokens(NewContentParser, data)
	})
	ratio := baseAllocs / math.Max(fastAllocs, 1)
	if ratio < 20 {
		t.Fatalf("alloc reduction ratio = %.2fx (base=%.0f, fast=%.0f), want >= 20x", ratio, baseAllocs, fastAllocs)
	}

	repeated := bytes.Repeat([]byte("q 1 0 0 1 10 20 cm 0 0 m 4.19 0 8.22 1.67 11.18 4.63 c h f Q\n"), 1000)
	repAllocs := testing.AllocsPerRun(3, func() {
		wp1CountTokens(NewContentParser, repeated)
	})
	if repAllocs >= 100 {
		t.Fatalf("repeated marker stream allocs = %.0f, want < 100", repAllocs)
	}
}

func BenchmarkWP1ContentParserSynthetic(b *testing.B) {
	data := wp1BuildSyntheticVectorStream(5000)
	b.Run("NewParser", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for i := 0; i < b.N; i++ {
			wp1CountTokens(NewParser, data)
		}
	})
	b.Run("NewContentParser", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for i := 0; i < b.N; i++ {
			wp1CountTokens(NewContentParser, data)
		}
	})
}

func wp1LoadLargestContentStream(b *testing.B) []byte {
	b.Helper()
	path := os.Getenv("GOTERO_VECTOR_SAMPLE")
	if path == "" {
		b.Skip("GOTERO_VECTOR_SAMPLE not set")
	}
	doc, err := OpenFile(path, Options{})
	if err != nil {
		b.Fatalf("open sample: %v", err)
	}
	defer doc.Close()

	var best []byte
	for num := uint32(1); num < uint32(len(doc.xref)); num++ {
		if doc.xref[num].typ == entryFree {
			continue
		}
		o := doc.Resolve(Ref{Num: num, Gen: doc.xref[num].gen})
		st, ok := o.(*Stream)
		if !ok {
			continue
		}
		if st.Dict["Subtype"] == Name("Image") {
			continue
		}
		if st.RawLength() < 1<<20 {
			continue
		}
		dec, derr := doc.StreamData(st)
		if derr != nil {
			continue
		}
		if len(dec) > len(best) {
			best = dec
		}
	}
	if len(best) < 40<<20 {
		b.Fatalf("expected >=40MB content stream in sample, got %d bytes", len(best))
	}
	return best
}

func BenchmarkWP1ContentParserSample44MB(b *testing.B) {
	data := wp1LoadLargestContentStream(b)
	b.Run("NewParser", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for i := 0; i < b.N; i++ {
			wp1CountTokens(NewParser, data)
		}
	})
	b.Run("NewContentParser", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for i := 0; i < b.N; i++ {
			wp1CountTokens(NewContentParser, data)
		}
	})
}
