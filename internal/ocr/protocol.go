package ocr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
)

const (
	ipcMagic uint32 = 0x474F4352 // "GOCR"

	ipcFmtRGBA    uint8 = 0
	ipcFmtEncoded uint8 = 1

	ipcStatusOK  uint8 = 0
	ipcStatusErr uint8 = 1

	ipcReqHeaderSize = 32
)

type ipcReqHeader struct {
	Format    uint8
	Level     Level
	Width     int
	Height    int
	Stride    int
	DataLen   int
	ShmSize   int64
	Languages []string
}

func writeIPCReq(w io.Writer, h ipcReqHeader) error {
	if len(h.Languages) > 0xFFFF {
		return errors.New("ocr: too many languages")
	}
	var hdr [ipcReqHeaderSize]byte
	binary.LittleEndian.PutUint32(hdr[0:4], ipcMagic)
	hdr[4] = h.Format
	hdr[5] = uint8(h.Level)
	binary.LittleEndian.PutUint16(hdr[6:8], uint16(len(h.Languages)))
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(h.Width))
	binary.LittleEndian.PutUint32(hdr[12:16], uint32(h.Height))
	binary.LittleEndian.PutUint32(hdr[16:20], uint32(h.Stride))
	binary.LittleEndian.PutUint32(hdr[20:24], uint32(h.DataLen))
	binary.LittleEndian.PutUint64(hdr[24:32], uint64(h.ShmSize))

	extra := 0
	for _, l := range h.Languages {
		extra += 2 + len(l)
	}
	if extra == 0 {
		_, err := w.Write(hdr[:])
		return err
	}
	buf := make([]byte, ipcReqHeaderSize+extra)
	copy(buf, hdr[:])
	off := ipcReqHeaderSize
	for _, l := range h.Languages {
		if len(l) > 0xFFFF {
			return errors.New("ocr: language tag too long")
		}
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(len(l)))
		off += 2
		copy(buf[off:], l)
		off += len(l)
	}
	_, err := w.Write(buf)
	return err
}

func readIPCReq(r io.Reader) (ipcReqHeader, error) {
	var hdr [ipcReqHeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return ipcReqHeader{}, err
	}
	if binary.LittleEndian.Uint32(hdr[0:4]) != ipcMagic {
		return ipcReqHeader{}, errors.New("ocr: invalid ipc magic")
	}
	langCount := int(binary.LittleEndian.Uint16(hdr[6:8]))
	h := ipcReqHeader{
		Format:  hdr[4],
		Level:   Level(hdr[5]),
		Width:   int(binary.LittleEndian.Uint32(hdr[8:12])),
		Height:  int(binary.LittleEndian.Uint32(hdr[12:16])),
		Stride:  int(binary.LittleEndian.Uint32(hdr[16:20])),
		DataLen: int(binary.LittleEndian.Uint32(hdr[20:24])),
		ShmSize: int64(binary.LittleEndian.Uint64(hdr[24:32])),
	}
	if langCount > 0 {
		h.Languages = make([]string, langCount)
		var lb [2]byte
		for i := 0; i < langCount; i++ {
			if _, err := io.ReadFull(r, lb[:]); err != nil {
				return ipcReqHeader{}, err
			}
			n := int(binary.LittleEndian.Uint16(lb[:]))
			s := make([]byte, n)
			if _, err := io.ReadFull(r, s); err != nil {
				return ipcReqHeader{}, err
			}
			h.Languages[i] = string(s)
		}
	}
	return h, nil
}

func writeIPCResp(w io.Writer, lines []Line, respErr error) error {
	if respErr != nil {
		msg := respErr.Error()
		buf := make([]byte, 1+4+len(msg))
		buf[0] = ipcStatusErr
		binary.LittleEndian.PutUint32(buf[1:5], uint32(len(msg)))
		copy(buf[5:], msg)
		_, err := w.Write(buf)
		return err
	}
	size := 1 + 4
	for _, l := range lines {
		size += 4 + len(l.Text) + 4 + 16 + 4
		for _, wd := range l.Words {
			size += 4 + len(wd.Text) + 16
		}
	}
	buf := make([]byte, size)
	buf[0] = ipcStatusOK
	binary.LittleEndian.PutUint32(buf[1:5], uint32(len(lines)))
	off := 5
	for _, l := range lines {
		binary.LittleEndian.PutUint32(buf[off:off+4], uint32(len(l.Text)))
		off += 4
		copy(buf[off:], l.Text)
		off += len(l.Text)
		binary.LittleEndian.PutUint32(buf[off:off+4], math.Float32bits(l.Confidence))
		off += 4
		putRect(buf[off:off+16], l.Bounds)
		off += 16
		binary.LittleEndian.PutUint32(buf[off:off+4], uint32(len(l.Words)))
		off += 4
		for _, wd := range l.Words {
			binary.LittleEndian.PutUint32(buf[off:off+4], uint32(len(wd.Text)))
			off += 4
			copy(buf[off:], wd.Text)
			off += len(wd.Text)
			putRect(buf[off:off+16], wd.Bounds)
			off += 16
		}
	}
	_, err := w.Write(buf)
	return err
}

type ipcAppError struct {
	msg string
}

func (e *ipcAppError) Error() string { return e.msg }

func readIPCResp(r io.Reader) ([]Line, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	status := hdr[0]
	count := binary.LittleEndian.Uint32(hdr[1:5])
	if status == ipcStatusErr {
		if count > 1<<20 {
			return nil, errors.New("ocr: worker error message too large")
		}
		msg := make([]byte, count)
		if _, err := io.ReadFull(r, msg); err != nil {
			return nil, err
		}
		return nil, &ipcAppError{msg: string(msg)}
	}
	if status != ipcStatusOK {
		return nil, fmt.Errorf("ocr: invalid ipc status %d", status)
	}
	if count > 1<<20 {
		return nil, errors.New("ocr: too many lines in worker response")
	}
	lines := make([]Line, count)
	var scratch [24]byte
	for i := uint32(0); i < count; i++ {
		if _, err := io.ReadFull(r, scratch[:4]); err != nil {
			return nil, err
		}
		tlen := binary.LittleEndian.Uint32(scratch[:4])
		if tlen > 1<<20 {
			return nil, errors.New("ocr: line text too large")
		}
		tb := make([]byte, tlen)
		if _, err := io.ReadFull(r, tb); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(r, scratch[:24]); err != nil {
			return nil, err
		}
		conf := math.Float32frombits(binary.LittleEndian.Uint32(scratch[0:4]))
		bounds := getRect(scratch[4:20])
		wcount := binary.LittleEndian.Uint32(scratch[20:24])
		if wcount > 1<<20 {
			return nil, errors.New("ocr: too many words in worker response")
		}
		var words []Word
		if wcount > 0 {
			words = make([]Word, wcount)
			for j := uint32(0); j < wcount; j++ {
				if _, err := io.ReadFull(r, scratch[:4]); err != nil {
					return nil, err
				}
				wlen := binary.LittleEndian.Uint32(scratch[:4])
				if wlen > 1<<20 {
					return nil, errors.New("ocr: word text too large")
				}
				wb := make([]byte, wlen)
				if _, err := io.ReadFull(r, wb); err != nil {
					return nil, err
				}
				if _, err := io.ReadFull(r, scratch[:16]); err != nil {
					return nil, err
				}
				words[j] = Word{
					Text:   string(wb),
					Bounds: getRect(scratch[:16]),
				}
			}
		}
		lines[i] = Line{
			Text:       string(tb),
			Confidence: conf,
			Bounds:     bounds,
			Words:      words,
		}
	}
	return lines, nil
}

func putRect(b []byte, r image.Rectangle) {
	binary.LittleEndian.PutUint32(b[0:4], uint32(int32(r.Min.X)))
	binary.LittleEndian.PutUint32(b[4:8], uint32(int32(r.Min.Y)))
	binary.LittleEndian.PutUint32(b[8:12], uint32(int32(r.Max.X)))
	binary.LittleEndian.PutUint32(b[12:16], uint32(int32(r.Max.Y)))
}

func getRect(b []byte) image.Rectangle {
	return image.Rect(
		int(int32(binary.LittleEndian.Uint32(b[0:4]))),
		int(int32(binary.LittleEndian.Uint32(b[4:8]))),
		int(int32(binary.LittleEndian.Uint32(b[8:12]))),
		int(int32(binary.LittleEndian.Uint32(b[12:16]))),
	)
}
