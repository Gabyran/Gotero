package ocr

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

func guidOf(s string) guid {
	var g guid
	var b [16]byte
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '-' {
			continue
		}
		v, ok := hexDigit(c)
		if !ok || n >= 32 {
			return guid{}
		}
		if n%2 == 0 {
			b[n/2] = v << 4
		} else {
			b[n/2] |= v
		}
		n++
	}
	if n != 32 {
		return guid{}
	}
	g.Data1 = uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	g.Data2 = uint16(b[4])<<8 | uint16(b[5])
	g.Data3 = uint16(b[6])<<8 | uint16(b[7])
	copy(g.Data4[:], b[8:])
	return g
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

var (
	iidOcrEngineStatics       = guidOf("5bffa85a-3384-3540-9940-699120d428a8")
	iidLanguageFactory        = guidOf("9b0252ac-0c27-44f8-b792-9793fb66c63e")
	iidSoftwareBitmapFactory  = guidOf("c99feb69-2d62-4d47-a6b3-4fdb6a07fdf8")
	iidMemoryBufferByteAccess = guidOf("5b0d3235-4dba-4d44-865e-8f1d0e4fd04d")
	iidClosable               = guidOf("30d5a829-7fa4-4026-83bb-d75bae4ea99e")
	iidMemoryBuffer           = guidOf("fbc4dd2a-245b-11e4-af98-689423260cf8")
	iidAsyncInfo              = guidOf("00000036-0000-0000-c000-000000000046")
)
