package filter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/klauspost/compress/flate"
	"github.com/klauspost/compress/zlib"
)

var ErrLimit = errors.New("filter: output exceeds limit")

type Params struct {
	Predictor   int
	Colors      int
	BPC         int
	Columns     int
	EarlyChange int
	Hint        int
}

func DefaultParams() Params {
	return Params{Predictor: 1, Colors: 1, BPC: 8, Columns: 1, EarlyChange: 1}
}

const DefaultLimit = 1 << 29

func Decode(name string, data []byte, p Params, limit int) ([]byte, error) {
	return DecodeCtx(nil, name, data, p, limit)
}

func DecodeCtx(ctx context.Context, name string, data []byte, p Params, limit int) ([]byte, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	switch name {
	case "FlateDecode", "Fl":
		out, err := flateHintCtx(ctx, data, limit, p.Hint)
		if err != nil && ctx != nil && ctx.Err() != nil {
			return out, err
		}
		if p.Predictor > 1 {
			out2, err2 := Predict(out, p)
			if err == nil {
				err = err2
			}
			return out2, err
		}
		return out, err
	case "LZWDecode", "LZW":
		out, err := LZW(data, p.EarlyChange != 0, limit)
		if p.Predictor > 1 {
			out2, err2 := Predict(out, p)
			if err == nil {
				err = err2
			}
			return out2, err
		}
		return out, err
	case "ASCIIHexDecode", "AHx":
		return ASCIIHex(data), nil
	case "ASCII85Decode", "A85":
		return ASCII85(data), nil
	case "RunLengthDecode", "RL":
		return RunLength(data, limit)
	}
	return nil, fmt.Errorf("filter: unsupported %s", name)
}

func IsImageFilter(name string) bool {
	switch name {
	case "DCTDecode", "DCT", "JPXDecode", "JBIG2Decode", "CCITTFaxDecode", "CCF":
		return true
	}
	return false
}

func readLimited(r io.Reader, limit int, hint int) ([]byte, error) {
	return readLimitedCtx(nil, r, limit, hint)
}

func readLimitedCtx(ctx context.Context, r io.Reader, limit int, hint int) ([]byte, error) {
	if hint < 512 {
		hint = 512
	}
	if hint > limit {
		hint = limit
	}
	// Allocate +1 byte over exact hint so we can detect EOF vs ErrLimit without growing.
	initCap := hint
	if initCap < limit {
		initCap = min(limit+1, initCap+64)
	}
	out := make([]byte, 0, initCap)
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return out, err
			}
		}
		if len(out) == cap(out) {
			if len(out) > limit {
				return out[:limit], ErrLimit
			}
			nextCap := cap(out) * 2
			if nextCap < 4096 {
				nextCap = 4096
			}
			if nextCap > limit+1 {
				nextCap = limit + 1
			}
			grown := make([]byte, len(out), nextCap)
			copy(grown, out)
			out = grown
		}
		// Cap each Read to copyChunk (1 MiB) so context cancellation stays responsive.
		end := cap(out)
		if end-len(out) > copyChunk {
			end = len(out) + copyChunk
		}
		n, rerr := r.Read(out[len(out):end])
		out = out[:len(out)+n]
		if len(out) > limit {
			return out[:limit], ErrLimit
		}
		if rerr == io.EOF {
			return out, nil
		}
		if rerr != nil {
			return out, rerr
		}
	}
}

const copyChunk = 1 << 20

func Flate(data []byte, limit int) ([]byte, error) {
	return FlateCtx(nil, data, limit)
}

func FlateCtx(ctx context.Context, data []byte, limit int) ([]byte, error) {
	return flateHintCtx(ctx, data, limit, 0)
}

func flateHintCtx(ctx context.Context, data []byte, limit, hint int) ([]byte, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	for len(data) > 0 && (data[0] == ' ' || data[0] == '\r' || data[0] == '\n' || data[0] == '\t') {
		data = data[1:]
	}
	if hint <= 0 {
		hint = len(data) * 4
	}
	if len(data) >= 2 && (uint(data[0])<<8|uint(data[1]))%31 == 0 && data[0]&0x0f == 8 {
		zr, err := zlib.NewReader(bytes.NewReader(data))
		if err == nil {
			out, err := readLimitedCtx(ctx, zr, limit, hint)
			_ = zr.Close()
			if ctx != nil && ctx.Err() != nil {
				return out, err
			}
			if err == nil || errors.Is(err, ErrLimit) {
				return out, err
			}
			if len(out) > 0 {
				return out, nil
			}
		}
		fr := flate.NewReader(bytes.NewReader(data[2:]))
		raw, err := readLimitedCtx(ctx, fr, limit, hint)
		_ = fr.Close()
		if ctx != nil && ctx.Err() != nil {
			return raw, err
		}
		if len(raw) > 0 || err == nil {
			if errors.Is(err, ErrLimit) {
				return raw, err
			}
			return raw, nil
		}
		return nil, err
	}
	fr := flate.NewReader(bytes.NewReader(data))
	out, err := readLimitedCtx(ctx, fr, limit, hint)
	_ = fr.Close()
	if ctx != nil && ctx.Err() != nil {
		return out, err
	}
	if len(out) > 0 && !errors.Is(err, ErrLimit) {
		return out, nil
	}
	return out, err
}

func Predict(data []byte, p Params) ([]byte, error) {
	colors := p.Colors
	if colors < 1 {
		colors = 1
	}
	bpc := p.BPC
	if bpc < 1 {
		bpc = 8
	}
	cols := p.Columns
	if cols < 1 {
		cols = 1
	}
	if colors > 32 || bpc > 16 || cols > 1<<24 {
		return data, errors.New("filter: bad predictor params")
	}
	bpp := (colors*bpc + 7) / 8
	rowLen := (colors*bpc*cols + 7) / 8
	if p.Predictor == 2 {
		out := make([]byte, len(data))
		copy(out, data)
		for row := 0; row+rowLen <= len(out); row += rowLen {
			line := out[row : row+rowLen]
			switch bpc {
			case 8:
				for i := bpp; i < rowLen; i++ {
					line[i] += line[i-bpp]
				}
			case 16:
				for i := 2 * colors; i+1 < rowLen; i += 2 {
					v := uint16(line[i])<<8 | uint16(line[i+1])
					q := uint16(line[i-2*colors])<<8 | uint16(line[i-2*colors+1])
					v += q
					line[i], line[i+1] = byte(v>>8), byte(v)
				}
			default:
				tiffPredictBits(line, colors, bpc, cols)
			}
		}
		return out, nil
	}
	if p.Predictor < 10 {
		return data, nil
	}
	nrows := len(data) / (rowLen + 1)
	if len(data)%(rowLen+1) != 0 {
		nrows++
	}
	out := make([]byte, nrows*rowLen)
	var prev []byte
	outRow := 0
	for pos := 0; pos < len(data); {
		ft := data[pos]
		pos++
		cur := out[outRow : outRow+rowLen]
		n := copy(cur, data[pos:])
		pos += n
		if n < rowLen {
			clear(cur[n:])
		}
		switch ft {
		case 0:
		case 1:
			for i := bpp; i < rowLen; i++ {
				cur[i] += cur[i-bpp]
			}
		case 2:
			if prev != nil {
				for i := 0; i < rowLen; i++ {
					cur[i] += prev[i]
				}
			}
		case 3:
			if prev == nil {
				for i := bpp; i < rowLen; i++ {
					cur[i] += cur[i-bpp] >> 1
				}
			} else {
				for i := 0; i < bpp && i < rowLen; i++ {
					cur[i] += prev[i] >> 1
				}
				for i := bpp; i < rowLen; i++ {
					cur[i] += byte((int(cur[i-bpp]) + int(prev[i])) >> 1)
				}
			}
		case 4:
			if prev == nil {
				for i := bpp; i < rowLen; i++ {
					cur[i] += cur[i-bpp]
				}
			} else {
				for i := 0; i < bpp && i < rowLen; i++ {
					cur[i] += prev[i]
				}
				for i := bpp; i < rowLen; i++ {
					a := int(cur[i-bpp])
					b := int(prev[i])
					c := int(prev[i-bpp])
					pp := a + b - c
					pa, pb, pc := abs(pp-a), abs(pp-b), abs(pp-c)
					switch {
					case pa <= pb && pa <= pc:
						cur[i] += byte(a)
					case pb <= pc:
						cur[i] += byte(b)
					default:
						cur[i] += byte(c)
					}
				}
			}
		}
		prev = cur
		outRow += rowLen
		if n < rowLen {
			break
		}
	}
	return out[:outRow], nil
}

func tiffPredictBits(line []byte, colors, bpc, cols int) {
	mask := uint32(1)<<uint(bpc) - 1
	prev := make([]uint32, colors)
	bitPos := 0
	get := func(pos int) uint32 {
		var v uint32
		for b := 0; b < bpc; b++ {
			bit := (line[(pos+b)/8] >> (7 - uint((pos+b)%8))) & 1
			v = v<<1 | uint32(bit)
		}
		return v
	}
	set := func(pos int, v uint32) {
		for b := bpc - 1; b >= 0; b-- {
			idx := (pos + b) / 8
			sh := 7 - uint((pos+b)%8)
			line[idx] = line[idx]&^(1<<sh) | byte(v&1)<<sh
			v >>= 1
		}
	}
	for x := 0; x < cols; x++ {
		for c := 0; c < colors; c++ {
			if (bitPos+bpc+7)/8 > len(line) {
				return
			}
			v := (get(bitPos) + prev[c]) & mask
			set(bitPos, v)
			prev[c] = v
			bitPos += bpc
		}
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func LZW(data []byte, early bool, limit int) ([]byte, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	type entry struct {
		prefix int32
		length int32
		last   byte
		first  byte
	}
	table := make([]entry, 4096)
	for i := 0; i < 256; i++ {
		table[i] = entry{prefix: -1, length: 1, last: byte(i), first: byte(i)}
	}
	next := 258
	width := 9
	off := 0
	if early {
		off = 1
	}
	out := make([]byte, 0, len(data)*3)
	var bitBuf uint32
	bits := 0
	pos := 0
	prev := -1
	emit := func(code int) {
		n := int(table[code].length)
		start := len(out)
		for i := 0; i < n; i++ {
			out = append(out, 0)
		}
		c := code
		for i := n - 1; i >= 0 && c >= 0; i-- {
			out[start+i] = table[c].last
			c = int(table[c].prefix)
		}
	}
	for {
		for bits < width && pos < len(data) {
			bitBuf = bitBuf<<8 | uint32(data[pos])
			pos++
			bits += 8
		}
		if bits < width {
			break
		}
		code := int(bitBuf>>uint(bits-width)) & (1<<uint(width) - 1)
		bits -= width
		if code == 256 {
			next = 258
			width = 9
			prev = -1
			continue
		}
		if code == 257 {
			break
		}
		if prev < 0 {
			if code > 255 {
				return out, errors.New("filter: bad lzw code")
			}
			emit(code)
			prev = code
			continue
		}
		if code < next {
			emit(code)
			if next < 4096 {
				table[next] = entry{prefix: int32(prev), length: table[prev].length + 1, last: table[code].first, first: table[prev].first}
				next++
			}
		} else if code == next && next < 4096 {
			table[next] = entry{prefix: int32(prev), length: table[prev].length + 1, last: table[prev].first, first: table[prev].first}
			next++
			emit(code)
		} else {
			return out, errors.New("filter: bad lzw code")
		}
		prev = code
		if next+off >= 1<<uint(width) && width < 12 {
			width++
		}
		if len(out) > limit {
			return out[:limit], ErrLimit
		}
	}
	return out, nil
}

func ASCIIHex(data []byte) []byte {
	out := make([]byte, 0, len(data)/2+1)
	var hi int = -1
	for _, c := range data {
		var v int
		switch {
		case c >= '0' && c <= '9':
			v = int(c - '0')
		case c >= 'a' && c <= 'f':
			v = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v = int(c-'A') + 10
		case c == '>':
			if hi >= 0 {
				out = append(out, byte(hi<<4))
			}
			return out
		default:
			continue
		}
		if hi < 0 {
			hi = v
		} else {
			out = append(out, byte(hi<<4|v))
			hi = -1
		}
	}
	if hi >= 0 {
		out = append(out, byte(hi<<4))
	}
	return out
}

func ASCII85(data []byte) []byte {
	if len(data) >= 2 && data[0] == '<' && data[1] == '~' {
		data = data[2:]
	}
	out := make([]byte, 0, len(data)*4/5+4)
	var tuple uint64
	n := 0
	for i := 0; i < len(data); i++ {
		c := data[i]
		switch {
		case c == '~':
			i = len(data)
			continue
		case c == 'z' && n == 0:
			out = append(out, 0, 0, 0, 0)
			continue
		case c < '!' || c > 'u':
			continue
		}
		tuple = tuple*85 + uint64(c-'!')
		n++
		if n == 5 {
			out = append(out, byte(tuple>>24), byte(tuple>>16), byte(tuple>>8), byte(tuple))
			tuple = 0
			n = 0
		}
	}
	if n > 1 {
		for i := n; i < 5; i++ {
			tuple = tuple*85 + 84
		}
		b := []byte{byte(tuple >> 24), byte(tuple >> 16), byte(tuple >> 8), byte(tuple)}
		out = append(out, b[:n-1]...)
	}
	return out
}

func RunLength(data []byte, limit int) ([]byte, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	out := make([]byte, 0, len(data)*2)
	for i := 0; i < len(data); {
		n := int(data[i])
		i++
		switch {
		case n == 128:
			return out, nil
		case n < 128:
			end := i + n + 1
			if end > len(data) {
				end = len(data)
			}
			out = append(out, data[i:end]...)
			i = end
		default:
			if i >= len(data) {
				return out, nil
			}
			c := data[i]
			i++
			for k := 0; k < 257-n; k++ {
				out = append(out, c)
			}
		}
		if len(out) > limit {
			return out[:limit], ErrLimit
		}
	}
	return out, nil
}
