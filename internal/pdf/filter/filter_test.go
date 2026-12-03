package filter

func lzwEncode(data []byte, early bool) []byte {
	dict := map[string]int{}
	for i := 0; i < 256; i++ {
		dict[string([]byte{byte(i)})] = i
	}
	next := 258
	width := 9
	off := 0
	if early {
		off = 1
	}
	var out []byte
	var acc uint32
	nb := 0
	put := func(code int) {
		acc = acc<<uint(width) | uint32(code)
		nb += width
		for nb >= 8 {
			out = append(out, byte(acc>>uint(nb-8)))
			nb -= 8
		}
	}
	put(256)
	w := ""
	for _, c := range data {
		wc := w + string([]byte{c})
		if _, ok := dict[wc]; ok {
			w = wc
			continue
		}
		put(dict[w])
		dict[wc] = next
		next++
		if next+off > 1<<uint(width) && width < 12 {
			width++
		}
		if next >= 4094 {
			put(256)
			dict = map[string]int{}
			for i := 0; i < 256; i++ {
				dict[string([]byte{byte(i)})] = i
			}
			next = 258
			width = 9
		}
		w = string([]byte{c})
	}
	if w != "" {
		put(dict[w])
	}
	put(257)
	if nb > 0 {
		out = append(out, byte(acc<<uint(8-nb)))
	}
	return out
}
