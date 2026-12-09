package jpeg

import (
	"encoding/binary"
	"io"
)

const maxCodeLength = 16

const maxNCodes = 256

const lutSize = 10
const lutMask = (1 << lutSize) - 1

type huffman struct {
	nCodes int32

	lut [1 << lutSize]uint16

	vals [maxNCodes]uint8

	minCodes [maxCodeLength]int32

	maxCodes [maxCodeLength]int32

	valsIndices [maxCodeLength]int32
}

var errShortHuffmanData = FormatError("short Huffman data")

func (d *decoder) ensureNBits(n int32) error {
	for d.bits.n < n {
		if d.bits.n <= 32 && d.bytes.i+4 <= d.bytes.j {
			v := binary.BigEndian.Uint32(d.bytes.buf[d.bytes.i : d.bytes.i+4])
			w := ^v
			if (w-0x01010101)&^w&0x80808080 == 0 {
				d.bytes.i += 4
				d.bytes.nUnreadable += 4
				d.bits.a = d.bits.a<<32 | uint64(v)
				d.bits.n += 32
				return nil
			}
		}
		c, err := d.readByteStuffedByte()
		if err != nil {
			if err == io.ErrUnexpectedEOF {
				return errShortHuffmanData
			}
			return err
		}
		d.bits.a = d.bits.a<<8 | uint64(c)
		d.bits.n += 8
	}
	return nil
}

func (d *decoder) refill32() {
	if d.bits.n <= 32 && d.bytes.i+4 <= d.bytes.j {
		v := binary.BigEndian.Uint32(d.bytes.buf[d.bytes.i : d.bytes.i+4])
		w := ^v
		if (w-0x01010101)&^w&0x80808080 == 0 {
			d.bytes.i += 4
			d.bytes.nUnreadable += 4
			d.bits.a = d.bits.a<<32 | uint64(v)
			d.bits.n += 32
		}
	}
}

func (d *decoder) skipBits(t int32) error {
	if d.bits.n < t {
		if err := d.ensureNBits(t); err != nil {
			return err
		}
	}
	d.bits.n -= t
	return nil
}

func (d *decoder) receiveExtend(t uint8) (int32, error) {
	if d.bits.n < int32(t) {
		if err := d.ensureNBits(int32(t)); err != nil {
			return 0, err
		}
	}
	d.bits.n -= int32(t)
	s := int32(1) << t
	x := int32(d.bits.a>>uint8(d.bits.n)) & (s - 1)
	sign := (x >> (t - 1)) - 1
	x += sign & (((-1) << t) + 1)
	return x, nil
}

func (d *decoder) processDHT(n int) error {
	for n > 0 {
		if n < 17 {
			return FormatError("DHT has wrong length")
		}
		if err := d.readFull(d.tmp[:17]); err != nil {
			return err
		}
		tc := d.tmp[0] >> 4
		if tc > maxTc {
			return FormatError("bad Tc value")
		}
		th := d.tmp[0] & 0x0f

		if th > maxTh || (d.baseline && th > 1) {
			return FormatError("bad Th value")
		}
		h := &d.huff[tc][th]

		h.nCodes = 0
		var nCodes [maxCodeLength]int32
		for i := range nCodes {
			nCodes[i] = int32(d.tmp[i+1])
			h.nCodes += nCodes[i]
		}
		if h.nCodes == 0 {
			return FormatError("Huffman table has zero length")
		}
		if h.nCodes > maxNCodes {
			return FormatError("Huffman table has excessive length")
		}
		n -= int(h.nCodes) + 17
		if n < 0 {
			return FormatError("DHT has wrong length")
		}
		if err := d.readFull(h.vals[:h.nCodes]); err != nil {
			return err
		}

		clear(h.lut[:])
		var x, code uint32
		for i := uint32(0); i < lutSize; i++ {
			code <<= 1
			shift := (lutSize - 1) - i
			for j := int32(0); j < nCodes[i]; j++ {
				base := code << shift
				lutValue := uint16(h.vals[x])<<8 | uint16(2+i)
				span := uint32(1) << shift
				for k := uint32(0); k < span; k++ {
					h.lut[base|k] = lutValue
				}
				code++
				x++
			}
		}

		var c, index int32
		for i, n := range nCodes {
			if n == 0 {
				h.minCodes[i] = -1
				h.maxCodes[i] = -1
				h.valsIndices[i] = -1
			} else {
				h.minCodes[i] = c
				h.maxCodes[i] = c + n - 1
				h.valsIndices[i] = index
				c += n
				index += n
			}
			c <<= 1
		}
	}
	return nil
}

func (d *decoder) decodeHuffman(h *huffman) (uint8, error) {
	if h.nCodes == 0 {
		return 0, FormatError("uninitialized Huffman table")
	}

	if d.bits.n < lutSize {
		if err := d.ensureNBits(lutSize); err != nil {
			if err != errMissingFF00 && err != errShortHuffmanData {
				return 0, err
			}
			goto slowPath
		}
	}
	if v := h.lut[(d.bits.a>>uint32(d.bits.n-lutSize))&lutMask]; v != 0 {
		d.bits.n -= int32(v&0xff) - 1
		return uint8(v >> 8), nil
	}

slowPath:
	for i, code := 0, int32(0); i < maxCodeLength; i++ {
		if d.bits.n == 0 {
			if err := d.ensureNBits(1); err != nil {
				return 0, err
			}
		}
		d.bits.n--
		if (d.bits.a>>uint32(d.bits.n))&1 != 0 {
			code |= 1
		}
		if code <= h.maxCodes[i] {
			return h.vals[h.valsIndices[i]+code-h.minCodes[i]], nil
		}
		code <<= 1
	}
	return 0, FormatError("bad Huffman code")
}

func (d *decoder) decodeBit() (bool, error) {
	if d.bits.n == 0 {
		if err := d.ensureNBits(1); err != nil {
			return false, err
		}
	}
	d.bits.n--
	return (d.bits.a>>uint32(d.bits.n))&1 != 0, nil
}

func (d *decoder) decodeBits(n int32) (uint32, error) {
	if d.bits.n < n {
		if err := d.ensureNBits(n); err != nil {
			return 0, err
		}
	}
	d.bits.n -= n
	ret := uint32(d.bits.a >> uint32(d.bits.n))
	ret &= (1 << uint32(n)) - 1
	return ret, nil
}
