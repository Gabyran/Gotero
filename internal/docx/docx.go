package docx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/net/html"
)

var (
	ErrCorrupt   = errors.New("docx: 文件打不开或已损坏")
	ErrEncrypted = errors.New("docx: 文档加了密码")
	ErrLegacy    = errors.New("docx: 老版本 .doc 格式")
)

var oleMagic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

type Document struct {
	Title  string
	Author string

	zr    *zip.Reader
	rc    io.Closer
	files map[string]*zip.File
	root  *html.Node
}

func Open(name string) (*Document, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	doc, err := NewReaderAt(f, info.Size(), name)
	if err != nil {
		f.Close()
		return nil, err
	}
	doc.rc = f
	return doc, nil
}

func Parse(data []byte, name string) (*Document, error) {
	return NewReaderAt(bytes.NewReader(data), int64(len(data)), name)
}

func NewReaderAt(r io.ReaderAt, size int64, name string) (*Document, error) {
	head := make([]byte, len(oleMagic))
	if size >= int64(len(head)) {
		if _, err := r.ReadAt(head, 0); err == nil && bytes.Equal(head, oleMagic) {
			if strings.EqualFold(filepath.Ext(name), ".doc") {
				return nil, ErrLegacy
			}
			return nil, ErrEncrypted
		}
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, ErrCorrupt
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[f.Name] = f
	}
	if _, ok := files["word/document.xml"]; !ok {
		return nil, ErrCorrupt
	}
	doc := &Document{zr: zr, files: files}
	if err := doc.build(); err != nil {
		return nil, err
	}
	return doc, nil
}

func (d *Document) Close() error {
	if d.rc != nil {
		err := d.rc.Close()
		d.rc = nil
		return err
	}
	return nil
}

func (d *Document) Node() *html.Node {
	return d.root
}

func (d *Document) File(name string) []byte {
	data, _ := d.ReadFile(name)
	return data
}

func (d *Document) ReadFile(name string) ([]byte, error) {
	names := []string{name, path.Clean("/" + name)[1:]}
	for _, n := range names {
		f, ok := d.files[n]
		if !ok {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		return data, err
	}
	return nil, os.ErrNotExist
}

func (d *Document) readXML(name string) (*xnode, error) {
	data, err := d.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return parseXML(data)
}

func Text(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	return TextReader(f, info.Size(), name)
}

func TextReader(r io.ReaderAt, size int64, name string) (string, error) {
	head := make([]byte, len(oleMagic))
	if size >= int64(len(head)) {
		if _, err := r.ReadAt(head, 0); err == nil && bytes.Equal(head, oleMagic) {
			if strings.EqualFold(filepath.Ext(name), ".doc") {
				return "", ErrLegacy
			}
			return "", ErrEncrypted
		}
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return "", ErrCorrupt
	}
	var entry *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			entry = f
			break
		}
	}
	if entry == nil {
		return "", ErrCorrupt
	}
	rc, err := entry.Open()
	if err != nil {
		return "", ErrCorrupt
	}
	defer rc.Close()
	return documentText(rc)
}

func documentText(r io.Reader) (string, error) {
	dec := xml.NewDecoder(r)
	var b strings.Builder
	del, instr := 0, 0
	inText := false
	wrote := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if b.Len() > 0 {
				break
			}
			return "", ErrCorrupt
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "del", "moveFrom":
				del++
			case "instrText", "delInstrText":
				instr++
			case "p":
				if wrote {
					b.WriteByte('\n')
				}
				wrote = true
			case "t":
				if del == 0 && instr == 0 {
					inText = true
				}
			case "tab":
				if del == 0 && instr == 0 {
					b.WriteByte('\t')
				}
			case "br", "cr":
				if del == 0 && instr == 0 {
					b.WriteByte('\n')
				}
			case "sym":
				if del == 0 && instr == 0 {
					if ch := symChar(t.Attr); ch != "" {
						b.WriteString(ch)
					}
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "del", "moveFrom":
				if del > 0 {
					del--
				}
			case "instrText", "delInstrText":
				if instr > 0 {
					instr--
				}
			case "t":
				inText = false
			}
		case xml.CharData:
			if inText && del == 0 && instr == 0 {
				b.Write(t)
			}
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func symChar(attrs []xml.Attr) string {
	code := ""
	for _, a := range attrs {
		if a.Name.Local == "char" {
			code = strings.TrimSpace(a.Value)
		}
	}
	if code == "" {
		return ""
	}
	var v int
	for _, c := range code {
		n := 0
		switch {
		case c >= '0' && c <= '9':
			n = int(c - '0')
		case c >= 'a' && c <= 'f':
			n = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			n = int(c-'A') + 10
		default:
			return ""
		}
		v = v*16 + n
	}
	return symbolRune(v)
}

func symbolRune(v int) string {
	switch v {
	case 0xF0B7, 0xF0A7, 0xF0D8, 0xF0FC:
		switch v {
		case 0xF0B7:
			return "•"
		case 0xF0A7:
			return "▪"
		case 0xF0FC:
			return "✓"
		default:
			return "➢"
		}
	}
	if v >= 0xE000 && v <= 0xF8FF {
		return ""
	}
	if v <= 0 || v > 0x10FFFF {
		return ""
	}
	return string(rune(v))
}
