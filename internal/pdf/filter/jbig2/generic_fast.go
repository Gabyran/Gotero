package jbig2

func (d *mqDecoder) decodeSlow(cx []byte, i int, s byte, qe, a uint32) int {
	if d.c>>16 >= qe {
		d.c -= qe << 16
		var bit int
		if a < qe {
			bit = int(s&1) ^ 1
			cx[i] = mqNLPS[s]
		} else {
			bit = int(s & 1)
			cx[i] = mqNMPS[s]
		}
		d.renorm(a)
		return bit
	}
	var bit int
	if a < qe {
		bit = int(s & 1)
		cx[i] = mqNMPS[s]
	} else {
		bit = int(s&1) ^ 1
		cx[i] = mqNLPS[s]
	}
	d.renorm(qe)
	return bit
}

func rowWindow(row []byte, bi, stride int) uint32 {
	if row == nil {
		return 0
	}
	var w uint32
	if bi > 0 {
		w = uint32(row[bi-1]) << 16
	}
	w |= uint32(row[bi]) << 8
	if bi+1 < stride {
		w |= uint32(row[bi+1])
	}
	return w
}

func decodeGenericT0Nominal(mq *mqDecoder, cx []byte, b *bitmap, tpgdon bool, check func()) {
	stride := b.stride
	w := b.w
	ltp := 0
	for y := 0; y < b.h; y++ {
		if check != nil && y&15 == 0 {
			check()
		}
		mq.spend(w + 1)
		drow := b.data[y*stride : (y+1)*stride]
		if tpgdon {
			ltp ^= mq.decode(cx, 0x9b25)
			if ltp == 1 {
				if y > 0 {
					copy(drow, b.data[(y-1)*stride:y*stride])
				}
				continue
			}
		}
		var r1, r2 []byte
		if y >= 1 {
			r1 = b.data[(y-1)*stride : y*stride]
		}
		if y >= 2 {
			r2 = b.data[(y-2)*stride : (y-1)*stride]
		}
		var cur uint32
		mqA, mqC := mq.a, mq.c
		fullBytes := w >> 3
		for bi := 0; bi < fullBytes; bi++ {
			w2 := rowWindow(r2, bi, stride)
			w1 := rowWindow(r1, bi, stride)
			// Exact 8-pixel all-zero run fast path: when all surrounding context bits
			// are 0 and MPS of ctx 0 is 0, 8 consecutive MPS decodes without renorm
			// are mathematically identical to subtracting 8*qe from A and C.
			if w2 == 0 && w1 == 0 && cur&0x0f == 0 {
				s := cx[0]
				if s&1 == 0 {
					qe8 := mqQe[s] << 3
					if mqA-0x8000 >= qe8 && mqC>>16 >= qe8 {
						mqA -= qe8
						mqC -= qe8 << 16
						cur = 0
						drow[bi] = 0
						continue
					}
				}
			}
			for k := uint(0); k < 8; k++ {
				ctx := int(((w2>>(13-k))&0x1f)<<11 | ((w1>>(12-k))&0x7f)<<4 | (cur & 0x0f))
				s := cx[ctx]
				qe := mqQe[s]
				a := mqA - qe
				var bit uint32
				if mqC>>16 >= qe && a&0x8000 != 0 {
					mqC -= qe << 16
					mqA = a
					bit = uint32(s & 1)
				} else {
					mq.a, mq.c = mqA, mqC
					bit = uint32(mq.decodeSlow(cx, ctx, s, qe, a))
					mqA, mqC = mq.a, mq.c
				}
				cur = cur<<1 | bit
			}
			drow[bi] = byte(cur)
		}
		if rem := w & 7; rem != 0 {
			bi := fullBytes
			w2 := rowWindow(r2, bi, stride)
			w1 := rowWindow(r1, bi, stride)
			var outByte byte
			for k := uint(0); k < uint(rem); k++ {
				ctx := int(((w2>>(13-k))&0x1f)<<11 | ((w1>>(12-k))&0x7f)<<4 | (cur & 0x0f))
				s := cx[ctx]
				qe := mqQe[s]
				a := mqA - qe
				var bit uint32
				if mqC>>16 >= qe && a&0x8000 != 0 {
					mqC -= qe << 16
					mqA = a
					bit = uint32(s & 1)
				} else {
					mq.a, mq.c = mqA, mqC
					bit = uint32(mq.decodeSlow(cx, ctx, s, qe, a))
					mqA, mqC = mq.a, mq.c
				}
				cur = cur<<1 | bit
				outByte |= byte(bit) << (7 - k)
			}
			drow[bi] = outByte
		}
		mq.a, mq.c = mqA, mqC
	}
}

func decodeGenericT1Nominal(mq *mqDecoder, cx []byte, b *bitmap, tpgdon bool, check func()) {
	stride := b.stride
	w := b.w
	ltp := 0
	for y := 0; y < b.h; y++ {
		if check != nil && y&15 == 0 {
			check()
		}
		mq.spend(w + 1)
		drow := b.data[y*stride : (y+1)*stride]
		if tpgdon {
			ltp ^= mq.decode(cx, 0x0795)
			if ltp == 1 {
				if y > 0 {
					copy(drow, b.data[(y-1)*stride:y*stride])
				}
				continue
			}
		}
		var r1, r2 []byte
		if y >= 1 {
			r1 = b.data[(y-1)*stride : y*stride]
		}
		if y >= 2 {
			r2 = b.data[(y-2)*stride : (y-1)*stride]
		}
		var cur uint32
		mqA, mqC := mq.a, mq.c
		fullBytes := w >> 3
		for bi := 0; bi < fullBytes; bi++ {
			w2 := rowWindow(r2, bi, stride)
			w1 := rowWindow(r1, bi, stride)
			// Exact 8-pixel all-zero run fast path: when all surrounding context bits
			// are 0 and MPS of ctx 0 is 0, 8 consecutive MPS decodes without renorm
			// are mathematically identical to subtracting 8*qe from A and C.
			if w2 == 0 && w1 == 0 && cur&0x0f == 0 {
				s := cx[0]
				if s&1 == 0 {
					qe8 := mqQe[s] << 3
					if mqA-0x8000 >= qe8 && mqC>>16 >= qe8 {
						mqA -= qe8
						mqC -= qe8 << 16
						cur = 0
						drow[bi] = 0
						continue
					}
				}
			}
			for k := uint(0); k < 8; k++ {
				ctx := int(((w2>>(13-k))&0x0f)<<9 | ((w1>>(12-k))&0x3f)<<3 | (cur & 0x07))
				s := cx[ctx]
				qe := mqQe[s]
				a := mqA - qe
				var bit uint32
				if mqC>>16 >= qe && a&0x8000 != 0 {
					mqC -= qe << 16
					mqA = a
					bit = uint32(s & 1)
				} else {
					mq.a, mq.c = mqA, mqC
					bit = uint32(mq.decodeSlow(cx, ctx, s, qe, a))
					mqA, mqC = mq.a, mq.c
				}
				cur = cur<<1 | bit
			}
			drow[bi] = byte(cur)
		}
		if rem := w & 7; rem != 0 {
			bi := fullBytes
			w2 := rowWindow(r2, bi, stride)
			w1 := rowWindow(r1, bi, stride)
			var outByte byte
			for k := uint(0); k < uint(rem); k++ {
				ctx := int(((w2>>(13-k))&0x0f)<<9 | ((w1>>(12-k))&0x3f)<<3 | (cur & 0x07))
				s := cx[ctx]
				qe := mqQe[s]
				a := mqA - qe
				var bit uint32
				if mqC>>16 >= qe && a&0x8000 != 0 {
					mqC -= qe << 16
					mqA = a
					bit = uint32(s & 1)
				} else {
					mq.a, mq.c = mqA, mqC
					bit = uint32(mq.decodeSlow(cx, ctx, s, qe, a))
					mqA, mqC = mq.a, mq.c
				}
				cur = cur<<1 | bit
				outByte |= byte(bit) << (7 - k)
			}
			drow[bi] = outByte
		}
		mq.a, mq.c = mqA, mqC
	}
}

func decodeGenericT2Nominal(mq *mqDecoder, cx []byte, b *bitmap, tpgdon bool, check func()) {
	stride := b.stride
	w := b.w
	ltp := 0
	for y := 0; y < b.h; y++ {
		if check != nil && y&15 == 0 {
			check()
		}
		mq.spend(w + 1)
		drow := b.data[y*stride : (y+1)*stride]
		if tpgdon {
			ltp ^= mq.decode(cx, 0x00e5)
			if ltp == 1 {
				if y > 0 {
					copy(drow, b.data[(y-1)*stride:y*stride])
				}
				continue
			}
		}
		var r1, r2 []byte
		if y >= 1 {
			r1 = b.data[(y-1)*stride : y*stride]
		}
		if y >= 2 {
			r2 = b.data[(y-2)*stride : (y-1)*stride]
		}
		var cur uint32
		mqA, mqC := mq.a, mq.c
		fullBytes := w >> 3
		for bi := 0; bi < fullBytes; bi++ {
			w2 := rowWindow(r2, bi, stride)
			w1 := rowWindow(r1, bi, stride)
			// Exact 8-pixel all-zero run fast path: when all surrounding context bits
			// are 0 and MPS of ctx 0 is 0, 8 consecutive MPS decodes without renorm
			// are mathematically identical to subtracting 8*qe from A and C.
			if w2 == 0 && w1 == 0 && cur&0x0f == 0 {
				s := cx[0]
				if s&1 == 0 {
					qe8 := mqQe[s] << 3
					if mqA-0x8000 >= qe8 && mqC>>16 >= qe8 {
						mqA -= qe8
						mqC -= qe8 << 16
						cur = 0
						drow[bi] = 0
						continue
					}
				}
			}
			for k := uint(0); k < 8; k++ {
				ctx := int(((w2>>(14-k))&0x07)<<7 | ((w1>>(13-k))&0x1f)<<2 | (cur & 0x03))
				s := cx[ctx]
				qe := mqQe[s]
				a := mqA - qe
				var bit uint32
				if mqC>>16 >= qe && a&0x8000 != 0 {
					mqC -= qe << 16
					mqA = a
					bit = uint32(s & 1)
				} else {
					mq.a, mq.c = mqA, mqC
					bit = uint32(mq.decodeSlow(cx, ctx, s, qe, a))
					mqA, mqC = mq.a, mq.c
				}
				cur = cur<<1 | bit
			}
			drow[bi] = byte(cur)
		}
		if rem := w & 7; rem != 0 {
			bi := fullBytes
			w2 := rowWindow(r2, bi, stride)
			w1 := rowWindow(r1, bi, stride)
			var outByte byte
			for k := uint(0); k < uint(rem); k++ {
				ctx := int(((w2>>(14-k))&0x07)<<7 | ((w1>>(13-k))&0x1f)<<2 | (cur & 0x03))
				s := cx[ctx]
				qe := mqQe[s]
				a := mqA - qe
				var bit uint32
				if mqC>>16 >= qe && a&0x8000 != 0 {
					mqC -= qe << 16
					mqA = a
					bit = uint32(s & 1)
				} else {
					mq.a, mq.c = mqA, mqC
					bit = uint32(mq.decodeSlow(cx, ctx, s, qe, a))
					mqA, mqC = mq.a, mq.c
				}
				cur = cur<<1 | bit
				outByte |= byte(bit) << (7 - k)
			}
			drow[bi] = outByte
		}
		mq.a, mq.c = mqA, mqC
	}
}

func decodeGenericT3Nominal(mq *mqDecoder, cx []byte, b *bitmap, tpgdon bool, check func()) {
	stride := b.stride
	w := b.w
	ltp := 0
	for y := 0; y < b.h; y++ {
		if check != nil && y&15 == 0 {
			check()
		}
		mq.spend(w + 1)
		drow := b.data[y*stride : (y+1)*stride]
		if tpgdon {
			ltp ^= mq.decode(cx, 0x0195)
			if ltp == 1 {
				if y > 0 {
					copy(drow, b.data[(y-1)*stride:y*stride])
				}
				continue
			}
		}
		var r1 []byte
		if y >= 1 {
			r1 = b.data[(y-1)*stride : y*stride]
		}
		var cur uint32
		mqA, mqC := mq.a, mq.c
		fullBytes := w >> 3
		for bi := 0; bi < fullBytes; bi++ {
			w1 := rowWindow(r1, bi, stride)
			if w1 == 0 && cur&0x0f == 0 {
				s := cx[0]
				if s&1 == 0 {
					qe8 := mqQe[s] << 3
					if mqA-0x8000 >= qe8 && mqC>>16 >= qe8 {
						mqA -= qe8
						mqC -= qe8 << 16
						cur = 0
						drow[bi] = 0
						continue
					}
				}
			}
			for k := uint(0); k < 8; k++ {
				ctx := int(((w1>>(13-k))&0x3f)<<4 | (cur & 0x0f))
				s := cx[ctx]
				qe := mqQe[s]
				a := mqA - qe
				var bit uint32
				if mqC>>16 >= qe && a&0x8000 != 0 {
					mqC -= qe << 16
					mqA = a
					bit = uint32(s & 1)
				} else {
					mq.a, mq.c = mqA, mqC
					bit = uint32(mq.decodeSlow(cx, ctx, s, qe, a))
					mqA, mqC = mq.a, mq.c
				}
				cur = cur<<1 | bit
			}
			drow[bi] = byte(cur)
		}
		if rem := w & 7; rem != 0 {
			bi := fullBytes
			w1 := rowWindow(r1, bi, stride)
			var outByte byte
			for k := uint(0); k < uint(rem); k++ {
				ctx := int(((w1>>(13-k))&0x3f)<<4 | (cur & 0x0f))
				s := cx[ctx]
				qe := mqQe[s]
				a := mqA - qe
				var bit uint32
				if mqC>>16 >= qe && a&0x8000 != 0 {
					mqC -= qe << 16
					mqA = a
					bit = uint32(s & 1)
				} else {
					mq.a, mq.c = mqA, mqC
					bit = uint32(mq.decodeSlow(cx, ctx, s, qe, a))
					mqA, mqC = mq.a, mq.c
				}
				cur = cur<<1 | bit
				outByte |= byte(bit) << (7 - k)
			}
			drow[bi] = outByte
		}
		mq.a, mq.c = mqA, mqC
	}
}
