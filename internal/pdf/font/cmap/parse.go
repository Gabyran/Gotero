package cmap

import (
	"gotero/internal/pdf/cos"
)

func Parse(data []byte, resolve func(name string) (*CMap, error)) (*CMap, error) {
	c := New()
	lx := cos.NewLexer(data)
	var stack []cos.Token
	var use string
	pop := func() (cos.Token, bool) {
		if len(stack) == 0 {
			return cos.Token{}, false
		}
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		return t, true
	}
	for {
		t, err := lx.Next()
		if err != nil || t.Kind == cos.TokEOF {
			break
		}
		if t.Kind != cos.TokKeyword {
			if n := len(stack); n > 0 && stack[n-1].Kind == cos.TokName {
				switch string(stack[n-1].Data) {
				case "Registry":
					if t.Kind == cos.TokString {
						c.Registry = string(t.Data)
					}
				case "Ordering":
					if t.Kind == cos.TokString {
						c.Ordering = string(t.Data)
					}
				case "Supplement":
					if t.Kind == cos.TokInt {
						c.Supplement = int(t.Int)
					}
				}
			}
			if len(stack) > 64 {
				stack = stack[1:]
			}
			stack = append(stack, t)
			continue
		}
		switch string(t.Data) {
		case "def":
			if len(stack) >= 2 {
				v, _ := pop()
				k, _ := pop()
				if k.Kind == cos.TokName {
					switch string(k.Data) {
					case "CMapName":
						if v.Kind == cos.TokName {
							c.Name = string(v.Data)
						}
					case "WMode":
						if v.Kind == cos.TokInt {
							c.Vertical = v.Int == 1
						}
					case "Registry":
						c.Registry = string(v.Data)
					case "Ordering":
						c.Ordering = string(v.Data)
					case "Supplement":
						c.Supplement = int(v.Int)
					}
				}
			}
			stack = stack[:0]
		case "usecmap":
			if t, ok := pop(); ok && t.Kind == cos.TokName {
				use = string(t.Data)
			}
		case "begincodespacerange":
			stack = stack[:0]
			for {
				a, ok := readStr(lx)
				if !ok {
					break
				}
				b, ok := readStr(lx)
				if !ok {
					break
				}
				c.AddSpace(len(a), toInt(a), toInt(b))
			}
		case "begincidrange", "beginnotdefrange":
			notdef := string(t.Data) == "beginnotdefrange"
			stack = stack[:0]
			for {
				a, ok := readStr(lx)
				if !ok {
					break
				}
				b, ok := readStr(lx)
				if !ok {
					break
				}
				v, err := lx.Next()
				if err != nil || v.Kind != cos.TokInt {
					break
				}
				if !notdef {
					c.MapCID(toInt(a), toInt(b), uint32(v.Int))
				}
			}
		case "begincidchar":
			stack = stack[:0]
			for {
				a, ok := readStr(lx)
				if !ok {
					break
				}
				v, err := lx.Next()
				if err != nil || v.Kind != cos.TokInt {
					break
				}
				code := toInt(a)
				c.MapCID(code, code, uint32(v.Int))
			}
		case "beginbfchar":
			stack = stack[:0]
		bf:
			for {
				a, ok := readStr(lx)
				if !ok {
					break
				}
				v, err := lx.Next()
				if err != nil {
					break
				}
				switch v.Kind {
				case cos.TokString:
					c.MapUnicode(toInt(a), string(v.Data))
				case cos.TokName:
					c.MapUnicode(toInt(a), nameToUTF16(string(v.Data)))
				default:
					break bf
				}
			}
		case "beginbfrange":
			stack = stack[:0]
			for {
				a, ok := readStr(lx)
				if !ok {
					break
				}
				b, ok := readStr(lx)
				if !ok {
					break
				}
				v, err := lx.Next()
				if err != nil {
					break
				}
				lo, hi := toInt(a), toInt(b)
				if v.Kind == cos.TokString {
					c.MapUnicodeRange(lo, hi, string(v.Data))
					continue
				}
				if v.Kind != cos.TokArrayOpen {
					break
				}
				code := lo
				for {
					e, err := lx.Next()
					if err != nil || e.Kind == cos.TokArrayClose || e.Kind == cos.TokEOF {
						break
					}
					if e.Kind == cos.TokString && code <= hi {
						c.MapUnicode(code, string(e.Data))
					}
					code++
				}
			}
		default:
			stack = stack[:0]
		}
	}
	if use != "" && resolve != nil {
		if p, err := resolve(use); err == nil {
			c.SetParent(p)
		}
	}
	c.Finish()
	return c, nil
}

func readStr(lx *cos.Lexer) ([]byte, bool) {
	pos := lx.Pos()
	t, err := lx.Next()
	if err != nil || t.Kind != cos.TokString {
		if err != nil || t.Kind != cos.TokKeyword {
			lx.SetPos(pos)
		}
		return nil, false
	}
	if len(t.Data) == 0 {
		return []byte{0}, true
	}
	return t.Data, true
}

func toInt(b []byte) uint32 {
	var v uint32
	for i, c := range b {
		if i >= 4 {
			break
		}
		v = v<<8 | uint32(c)
	}
	return v
}

func nameToUTF16(n string) string {
	b := make([]byte, 0, len(n)*2)
	for _, r := range n {
		if r > 0xffff {
			r = 0xfffd
		}
		b = append(b, byte(r>>8), byte(r))
	}
	return string(b)
}
