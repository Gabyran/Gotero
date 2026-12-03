package sfnt

type postNames struct {
	kind  int
	count int
	index []byte
	strs  string
	offs  []uint32
}

func (f *Font) initPost() {
	p := f.post
	var pn postNames
	switch u32(p, 0) {
	case 0x00010000:
		pn.kind, pn.count = 1, len(macGlyphNames)
		if f.numGlyphs > 0 && f.numGlyphs < pn.count {
			pn.count = f.numGlyphs
		}
	case 0x00020000:
		if len(p) < 34 {
			break
		}
		n := min(u16(p, 32), (len(p)-34)/2)
		pn.kind, pn.count, pn.index = 2, n, p[34:34+2*n]
		area := p[34+2*n:]
		k := 0
		for i := 0; i < len(area); i += 1 + int(area[i]) {
			k++
		}
		pn.strs = string(area)
		pn.offs = make([]uint32, 0, k)
		for i := 0; i < len(area); i += 1 + int(area[i]) {
			pn.offs = append(pn.offs, uint32(i))
		}
	case 0x00025000:
		if len(p) < 34 {
			break
		}
		n := min(u16(p, 32), len(p)-34)
		pn.kind, pn.count, pn.index = 25, n, p[34:34+n]
	}
	f.postNames = pn
}

func (f *Font) GlyphName(gid int) string {
	f.postOnce.Do(f.initPost)
	pn := &f.postNames
	if gid < 0 || gid >= pn.count {
		return ""
	}
	switch pn.kind {
	case 1:
		return macGlyphNames[gid]
	case 2:
		i := u16(pn.index, 2*gid)
		if i < len(macGlyphNames) {
			return macGlyphNames[i]
		}
		i -= len(macGlyphNames)
		if i >= len(pn.offs) {
			return ""
		}
		o := int(pn.offs[i])
		e := min(o+1+int(pn.strs[o]), len(pn.strs))
		return pn.strs[o+1 : e]
	case 25:
		i := gid + int(int8(pn.index[gid]))
		if i >= 0 && i < len(macGlyphNames) {
			return macGlyphNames[i]
		}
	}
	return ""
}

func (f *Font) GlyphByName(name string) (int, bool) {
	f.byNameOnce.Do(func() {
		f.postOnce.Do(f.initPost)
		m := make(map[string]int, f.postNames.count)
		for gid := 0; gid < f.postNames.count; gid++ {
			s := f.GlyphName(gid)
			if s == "" {
				continue
			}
			if _, ok := m[s]; !ok {
				m[s] = gid
			}
		}
		f.byName = m
	})
	if g, ok := f.byName[name]; ok {
		return g, true
	}
	if name == ".notdef" && f.numGlyphs > 0 {
		return 0, true
	}
	return 0, false
}

var macGlyphNames = [258]string{
	".notdef", ".null", "nonmarkingreturn", "space", "exclam", "quotedbl", "numbersign", "dollar",
	"percent", "ampersand", "quotesingle", "parenleft", "parenright", "asterisk", "plus", "comma",
	"hyphen", "period", "slash", "zero", "one", "two", "three", "four",
	"five", "six", "seven", "eight", "nine", "colon", "semicolon", "less",
	"equal", "greater", "question", "at", "A", "B", "C", "D",
	"E", "F", "G", "H", "I", "J", "K", "L",
	"M", "N", "O", "P", "Q", "R", "S", "T",
	"U", "V", "W", "X", "Y", "Z", "bracketleft", "backslash",
	"bracketright", "asciicircum", "underscore", "grave", "a", "b", "c", "d",
	"e", "f", "g", "h", "i", "j", "k", "l",
	"m", "n", "o", "p", "q", "r", "s", "t",
	"u", "v", "w", "x", "y", "z", "braceleft", "bar",
	"braceright", "asciitilde", "Adieresis", "Aring", "Ccedilla", "Eacute", "Ntilde", "Odieresis",
	"Udieresis", "aacute", "agrave", "acircumflex", "adieresis", "atilde", "aring", "ccedilla",
	"eacute", "egrave", "ecircumflex", "edieresis", "iacute", "igrave", "icircumflex", "idieresis",
	"ntilde", "oacute", "ograve", "ocircumflex", "odieresis", "otilde", "uacute", "ugrave",
	"ucircumflex", "udieresis", "dagger", "degree", "cent", "sterling", "section", "bullet",
	"paragraph", "germandbls", "registered", "copyright", "trademark", "acute", "dieresis", "notequal",
	"AE", "Oslash", "infinity", "plusminus", "lessequal", "greaterequal", "yen", "mu",
	"partialdiff", "summation", "product", "pi", "integral", "ordfeminine", "ordmasculine", "Omega",
	"ae", "oslash", "questiondown", "exclamdown", "logicalnot", "radical", "florin", "approxequal",
	"Delta", "guillemotleft", "guillemotright", "ellipsis", "nonbreakingspace", "Agrave", "Atilde", "Otilde",
	"OE", "oe", "endash", "emdash", "quotedblleft", "quotedblright", "quoteleft", "quoteright",
	"divide", "lozenge", "ydieresis", "Ydieresis", "fraction", "currency", "guilsinglleft", "guilsinglright",
	"fi", "fl", "daggerdbl", "periodcentered", "quotesinglbase", "quotedblbase", "perthousand", "Acircumflex",
	"Ecircumflex", "Aacute", "Edieresis", "Egrave", "Iacute", "Icircumflex", "Idieresis", "Igrave",
	"Oacute", "Ocircumflex", "apple", "Ograve", "Uacute", "Ucircumflex", "Ugrave", "dotlessi",
	"circumflex", "tilde", "macron", "breve", "dotaccent", "ring", "cedilla", "hungarumlaut",
	"ogonek", "caron", "Lslash", "lslash", "Scaron", "scaron", "Zcaron", "zcaron",
	"brokenbar", "Eth", "eth", "Yacute", "yacute", "Thorn", "thorn", "minus",
	"multiply", "onesuperior", "twosuperior", "threesuperior", "onehalf", "onequarter", "threequarters", "franc",
	"Gbreve", "gbreve", "Idotaccent", "Scedilla", "scedilla", "Cacute", "cacute", "Ccaron",
	"ccaron", "dcroat",
}
