package caj

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"gotero/internal/pdf/zotero"
)

const (
	tocEntrySize  = 0x134
	maxTOCEntries = 100_000
)

type TOCEntry struct {
	Title string
	Page  int
	Level int
}

func ParseTOC(data []byte) ([]TOCEntry, error) {
	fmtKind := Detect(data)
	var numOff int
	switch fmtKind {
	case FormatCAJ:
		numOff = 0x110
	case FormatHN:
		if isHNNoTOC(data) {
			return nil, nil
		}
		numOff = 0x158
	default:
		return nil, nil
	}

	if len(data) < numOff+4 {
		return nil, ErrInvalid
	}
	count := int(int32(binary.LittleEndian.Uint32(data[numOff : numOff+4])))
	if count <= 0 {
		return nil, nil
	}
	if count > maxTOCEntries {
		return nil, ErrInvalid
	}
	start := numOff + 4
	end := int64(start) + int64(count)*tocEntrySize
	if end > int64(len(data)) {
		return nil, ErrInvalid
	}

	entries := make([]TOCEntry, 0, count)
	for i := 0; i < count; i++ {
		off := start + i*tocEntrySize
		rec := data[off : off+tocEntrySize]
		title := strings.TrimSpace(decodeCNKIString(rec[0:256]))
		pageStr := strings.TrimSpace(cStringASCII(rec[280:292]))
		page, err := strconv.Atoi(pageStr)
		if err != nil || page < 1 {
			page = 1
		}
		level := int(int32(binary.LittleEndian.Uint32(rec[304:308])))
		if level < 1 {
			level = 1
		}
		if title == "" {
			continue
		}
		entries = append(entries, TOCEntry{
			Title: title,
			Page:  page,
			Level: level,
		})
	}
	return entries, nil
}

func BuildOutlines(entries []TOCEntry, pageCount int) []zotero.OutlineItem {
	if len(entries) == 0 {
		return nil
	}

	type node struct {
		level int
		title string
		page  int
		kids  []*node
	}
	var rootNodes []*node
	var stack []*node

	for _, e := range entries {
		pg := e.Page - 1
		if pg < 0 {
			pg = 0
		}
		if pageCount > 0 && pg >= pageCount {
			pg = pageCount - 1
		}
		lvl := e.Level
		if lvl < 1 {
			lvl = 1
		}
		n := &node{level: lvl, title: e.Title, page: pg}
		for len(stack) > 0 && stack[len(stack)-1].level >= lvl {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			rootNodes = append(rootNodes, n)
		} else {
			parent := stack[len(stack)-1]
			parent.kids = append(parent.kids, n)
		}
		stack = append(stack, n)
	}

	var convert func([]*node) []zotero.OutlineItem
	convert = func(list []*node) []zotero.OutlineItem {
		if len(list) == 0 {
			return nil
		}
		out := make([]zotero.OutlineItem, len(list))
		for i, n := range list {
			out[i] = zotero.OutlineItem{
				Title: n.title,
				Location: &zotero.Location{
					Position: zotero.DestPosition{
						PageIndex: n.page,
					},
				},
				Items: convert(n.kids),
			}
		}
		return out
	}

	return convert(rootNodes)
}

func cStringASCII(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func decodeCNKIString(raw []byte) string {
	if i := bytes.IndexByte(raw, 0); i >= 0 {
		raw = raw[:i]
	}
	if len(raw) == 0 {
		return ""
	}

	if dec, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); err == nil && utf8.Valid(dec) {
		return string(dec)
	}
	if utf8.Valid(raw) {
		return string(raw)
	}
	return string(bytes.ToValidUTF8(raw, []byte("\uFFFD")))
}
