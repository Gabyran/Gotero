package sfnt

import (
	"strings"
	"unicode/utf16"
)

func (f *Font) PostScriptName() string { return f.Name(6) }

func (f *Font) FamilyName() string {
	if s := f.Name(1); s != "" {
		return s
	}
	return f.Name(16)
}

func nameRank(pid, eid, lang int) int {
	switch pid {
	case 3:
		switch eid {
		case 1, 10:
			if lang == 0x409 {
				return 0
			}
			return 3
		case 0:
			return 4
		}
	case 0:
		return 2
	case 1:
		if eid == 0 {
			if lang == 0 {
				return 1
			}
			return 5
		}
		return 6
	}
	return -1
}

func (f *Font) Name(id int) string {
	t := f.table("name")
	n := u16(t, 2)
	if lim := (len(t) - 6) / 12; n > lim {
		n = lim
	}
	base := u16(t, 4)
	best, bestRank := "", 99
	for i := 0; i < n; i++ {
		r := 6 + 12*i
		if u16(t, r+6) != id {
			continue
		}
		pid, eid := u16(t, r), u16(t, r+2)
		rank := nameRank(pid, eid, u16(t, r+4))
		if rank < 0 || rank >= bestRank {
			continue
		}
		o := base + u16(t, r+10)
		if o >= len(t) {
			continue
		}
		b := t[o:min(o+u16(t, r+8), len(t))]
		var s string
		switch {
		case pid == 0 || pid == 3:
			s = decodeUTF16(b)
		case eid == 0:
			s = decodeMacRoman(b)
		default:
			s = decodeASCII(b)
		}
		s = strings.TrimSpace(strings.ReplaceAll(s, "\x00", ""))
		if s != "" {
			best, bestRank = s, rank
		}
	}
	return best
}

func decodeUTF16(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
	}
	return string(utf16.Decode(u))
}

func decodeMacRoman(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b))
	for _, c := range b {
		if c < 0x80 {
			sb.WriteByte(c)
		} else {
			sb.WriteRune(rune(macRoman[c-0x80]))
		}
	}
	return sb.String()
}

func decodeASCII(b []byte) string {
	for _, c := range b {
		if c >= 0x80 {
			return ""
		}
	}
	return string(b)
}

var macRoman = [128]uint16{
	0x00C4, 0x00C5, 0x00C7, 0x00C9, 0x00D1, 0x00D6, 0x00DC, 0x00E1,
	0x00E0, 0x00E2, 0x00E4, 0x00E3, 0x00E5, 0x00E7, 0x00E9, 0x00E8,
	0x00EA, 0x00EB, 0x00ED, 0x00EC, 0x00EE, 0x00EF, 0x00F1, 0x00F3,
	0x00F2, 0x00F4, 0x00F6, 0x00F5, 0x00FA, 0x00F9, 0x00FB, 0x00FC,
	0x2020, 0x00B0, 0x00A2, 0x00A3, 0x00A7, 0x2022, 0x00B6, 0x00DF,
	0x00AE, 0x00A9, 0x2122, 0x00B4, 0x00A8, 0x2260, 0x00C6, 0x00D8,
	0x221E, 0x00B1, 0x2264, 0x2265, 0x00A5, 0x00B5, 0x2202, 0x2211,
	0x220F, 0x03C0, 0x222B, 0x00AA, 0x00BA, 0x03A9, 0x00E6, 0x00F8,
	0x00BF, 0x00A1, 0x00AC, 0x221A, 0x0192, 0x2248, 0x2206, 0x00AB,
	0x00BB, 0x2026, 0x00A0, 0x00C0, 0x00C3, 0x00D5, 0x0152, 0x0153,
	0x2013, 0x2014, 0x201C, 0x201D, 0x2018, 0x2019, 0x00F7, 0x25CA,
	0x00FF, 0x0178, 0x2044, 0x20AC, 0x2039, 0x203A, 0xFB01, 0xFB02,
	0x2021, 0x00B7, 0x201A, 0x201E, 0x2030, 0x00C2, 0x00CA, 0x00C1,
	0x00CB, 0x00C8, 0x00CD, 0x00CE, 0x00CF, 0x00CC, 0x00D3, 0x00D4,
	0xF8FF, 0x00D2, 0x00DA, 0x00DB, 0x00D9, 0x0131, 0x02C6, 0x02DC,
	0x00AF, 0x02D8, 0x02D9, 0x02DA, 0x00B8, 0x02DD, 0x02DB, 0x02C7,
}
