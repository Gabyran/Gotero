package appicon

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
)

var IcoSizes = []int{16, 24, 32, 48, 64, 128, 256}

func ICO() ([]byte, error) {
	return encodeICO(Render)
}

func encodeICO(render func(int) *image.NRGBA) ([]byte, error) {
	images := make([][]byte, len(IcoSizes))
	for i, size := range IcoSizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, render(size)); err != nil {
			return nil, err
		}
		images[i] = buf.Bytes()
	}
	var out bytes.Buffer
	le := binary.LittleEndian
	if err := binary.Write(&out, le, []uint16{0, 1, uint16(len(images))}); err != nil {
		return nil, err
	}
	offset := 6 + 16*len(images)
	for i, size := range IcoSizes {
		dim := byte(size)
		if size >= 256 {
			dim = 0
		}
		out.Write([]byte{dim, dim, 0, 0})
		if err := binary.Write(&out, le, []uint16{1, 32}); err != nil {
			return nil, err
		}
		if err := binary.Write(&out, le, uint32(len(images[i]))); err != nil {
			return nil, err
		}
		if err := binary.Write(&out, le, uint32(offset)); err != nil {
			return nil, err
		}
		offset += len(images[i])
	}
	for _, img := range images {
		out.Write(img)
	}
	return out.Bytes(), nil
}

type ICOEntry struct {
	Width, Height int
	Size          int
	Offset        int
}

func ParseICO(raw []byte) ([]ICOEntry, error) {
	if len(raw) < 6 {
		return nil, errors.New("appicon: ICO header is short")
	}
	le := binary.LittleEndian
	if le.Uint16(raw[0:]) != 0 || le.Uint16(raw[2:]) != 1 {
		return nil, errors.New("appicon: not an ICO file")
	}
	count := int(le.Uint16(raw[4:]))
	if len(raw) < 6+16*count {
		return nil, errors.New("appicon: ICO directory is short")
	}
	out := make([]ICOEntry, count)
	for i := 0; i < count; i++ {
		at := 6 + 16*i
		w, h := int(raw[at]), int(raw[at+1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		size := int(le.Uint32(raw[at+8:]))
		offset := int(le.Uint32(raw[at+12:]))
		if offset+size > len(raw) {
			return nil, errors.New("appicon: ICO entry is outside the file")
		}
		out[i] = ICOEntry{Width: w, Height: h, Size: size, Offset: offset}
	}
	return out, nil
}
