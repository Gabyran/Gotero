package type1

import (
	"bytes"
	"fmt"
)

func encrypt(src []byte, key uint16) []byte {
	out := make([]byte, len(src))
	r := key
	for i, p := range src {
		c := p ^ byte(r>>8)
		out[i] = c
		r = (uint16(c)+r)*cryptC1 + cryptC2
	}
	return out
}

func csNum(v int) []byte {
	switch {
	case v >= -107 && v <= 107:
		return []byte{byte(v + 139)}
	case v >= 108 && v <= 1131:
		v -= 108
		return []byte{byte(v>>8 + 247), byte(v)}
	case v >= -1131 && v <= -108:
		v = -v - 108
		return []byte{byte(v>>8 + 251), byte(v)}
	}
	return []byte{255, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

func charstring(parts ...any) []byte {
	var b []byte
	for _, p := range parts {
		switch v := p.(type) {
		case int:
			b = append(b, csNum(v)...)
		case byte:
			b = append(b, v)
		}
	}
	return encrypt(append([]byte{0, 0, 0, 0}, b...), charKey)
}

const (
	hsbw      byte = 13
	rmoveto   byte = 21
	rlineto   byte = 5
	closepath byte = 9
	endchar   byte = 14
	callsubr  byte = 10
	ret       byte = 11
)

func buildFont(binaryEexec bool) []byte {
	var priv bytes.Buffer
	priv.WriteString("dup /Private 8 dict dup begin\n/RD{string currentfile exch readstring pop}executeonly def\n/ND{noaccess def}executeonly def\n/NP{noaccess put}executeonly def\n/lenIV 4 def\n")
	subr := charstring(0, 300, rlineto, ret)
	fmt.Fprintf(&priv, "/Subrs 1 array\ndup 0 %d RD ", len(subr))
	priv.Write(subr)
	priv.WriteString(" NP\nND\n2 index /CharStrings 2 dict dup begin\n")
	glyphs := map[string][]byte{
		".notdef": charstring(0, 250, hsbw, endchar),
		"A":       charstring(0, 500, hsbw, 100, 0, rmoveto, 200, 0, rlineto, 0, callsubr, closepath, endchar),
	}
	for _, n := range []string{".notdef", "A"} {
		cs := glyphs[n]
		fmt.Fprintf(&priv, "/%s %d RD ", n, len(cs))
		priv.Write(cs)
		priv.WriteString(" ND\n")
	}
	priv.WriteString("end\nend\nreadonly put\nnoaccess put\ndup /FontName get exch definefont pop\nmark currentfile closefile\n")
	enc := encrypt(append([]byte("abcd"), priv.Bytes()...), eexecKey)
	var out bytes.Buffer
	out.WriteString("%!PS-AdobeFont-1.0: Test 001\n12 dict begin\n/FontName /TestFont def\n/FontType 1 def\n/FontMatrix [0.001 0 0 0.001 0 0] readonly def\n/FontBBox {0 0 500 700} readonly def\n/Encoding 256 array\n0 1 255 {1 index exch /.notdef put} for\ndup 65 /A put\nreadonly def\ncurrentdict end\ncurrentfile eexec\n")
	if binaryEexec {
		out.Write(enc)
	} else {
		for i, c := range enc {
			fmt.Fprintf(&out, "%02x", c)
			if i%32 == 31 {
				out.WriteByte('\n')
			}
		}
	}
	out.WriteString("\n" + string(bytes.Repeat([]byte("0"), 512)) + "\ncleartomark\n")
	return out.Bytes()
}
