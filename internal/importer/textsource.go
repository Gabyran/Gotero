package importer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
	"gotero/internal/caj"
	"gotero/internal/docx"
	"gotero/internal/epub"
	"gotero/internal/flowdoc"
	"gotero/internal/pdfapi"
)

var ErrNoText = errors.New("importer: 没有可抽取的文字")

const (
	maxExtractRunes = 500_000
	maxSourceBytes  = 64 << 20
)

type FileKind int

const (
	KindUnknown FileKind = iota
	KindPDF
	KindEPUB
	KindHTML
	KindText
	KindDocx
	KindCAJ
)

func (k FileKind) String() string {
	switch k {
	case KindPDF:
		return "pdf"
	case KindEPUB:
		return "epub"
	case KindHTML:
		return "html"
	case KindText:
		return "text"
	case KindDocx:
		return "docx"
	case KindCAJ:
		return "caj"
	}
	return "other"
}

func FileKindOf(contentType, name string) FileKind {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	switch ct {
	case "application/pdf":
		return KindPDF
	case "application/caj", "application/x-caj", "application/vnd.cnki.caj":
		return KindCAJ
	case "application/epub+zip":
		return KindEPUB
	case "text/html", "application/xhtml+xml":
		return KindHTML
	case "text/plain", "text/markdown":
		return KindText
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/msword":
		return KindDocx
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return KindPDF
	case ".caj", ".nh", ".kdh":
		return KindCAJ
	case ".epub":
		return KindEPUB
	case ".html", ".htm", ".xhtml":
		return KindHTML
	case ".txt", ".md":
		return KindText
	case ".docx", ".doc":
		return KindDocx
	}
	return KindUnknown
}

type TextRequest struct {
	Key         string
	ContentType string
	Filename    string
	Data        []byte
}

type FileTextSource func(ctx context.Context, req TextRequest) (string, int, error)

func EngineFileTextSource(engine pdfapi.Engine) FileTextSource {
	pdf := EngineTextSource(engine)
	return func(ctx context.Context, req TextRequest) (string, int, error) {
		switch FileKindOf(req.ContentType, req.Filename) {
		case KindPDF:
			if pdf == nil {
				return "", 0, ErrNoText
			}
			return pdf(ctx, req.Key, req.Data)
		case KindCAJ:
			if text, pages, err := caj.ExtractText(ctx, req.Data); err == nil {
				if strings.TrimSpace(text) == "" {
					return "", pages, ErrNoText
				}
				return text, pages, nil
			}
			if pdf == nil {
				return "", 0, ErrNoText
			}
			pdfBytes, err := caj.ConvertToPDF(ctx, req.Data)
			if err != nil {
				return "", 0, ErrNoText
			}
			return pdf(ctx, req.Key, pdfBytes)
		case KindEPUB:
			return ExtractEPUBText(ctx, req.Data)
		case KindHTML:
			return ExtractHTMLText(req.Data)
		case KindText:
			return ExtractPlainText(req.Data)
		case KindDocx:
			return ExtractDOCXText(req.Data, req.Filename)
		}
		return "", 0, ErrNoText
	}
}

func ExtractEPUBText(ctx context.Context, data []byte) (string, int, error) {
	b, err := epub.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil && !errors.Is(err, epub.ErrEncrypted) {
		if b != nil {
			b.Close()
		}
		return "", 0, err
	}
	if b == nil {
		return "", 0, errors.New("epub: 无法读取")
	}
	if errors.Is(err, epub.ErrEncrypted) {
		b.Close()
		return "", 0, ErrNoText
	}
	defer b.Close()
	spine := b.Spine()
	var sb strings.Builder
	runes := 0
	chapters := 0
	for i := range spine {
		if err := ctx.Err(); err != nil {
			return "", chapters, err
		}
		text, err := b.Text(i)
		b.ReleaseDocument(i)
		if err != nil {
			if errors.Is(err, epub.ErrEncrypted) || errors.Is(err, epub.ErrNotFound) {
				continue
			}
			return "", chapters, err
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		chapters++
		if runes >= maxExtractRunes {
			continue
		}
		text = cutRunes(text, maxExtractRunes-runes)
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(text)
		runes += len([]rune(text))
	}
	if runes == 0 {
		return "", 0, ErrNoText
	}
	return sb.String(), chapters, nil
}

func ExtractDOCXText(data []byte, name string) (string, int, error) {
	text, err := docx.TextReader(bytes.NewReader(data), int64(len(data)), name)
	if err != nil {
		if errors.Is(err, docx.ErrEncrypted) || errors.Is(err, docx.ErrCorrupt) || errors.Is(err, docx.ErrLegacy) {
			return "", 0, ErrNoText
		}
		return "", 0, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", 0, ErrNoText
	}
	return cutRunes(text, maxExtractRunes), 0, nil
}

func ExtractHTMLText(data []byte) (string, int, error) {
	if len(data) > maxSourceBytes {
		data = data[:maxSourceBytes]
	}
	doc, _, err := flowdoc.ParseHTMLRoot(bytes.NewReader(data), flowdoc.Options{Readable: true})
	if err == nil && doc != nil {
		if text := flowdocText(doc); text != "" {
			return cutRunes(text, maxExtractRunes), 0, nil
		}
	}
	doc, _, err = flowdoc.ParseHTMLRoot(bytes.NewReader(data), flowdoc.Options{})
	if err != nil {
		return "", 0, err
	}
	text := flowdocText(doc)
	if text == "" {
		return "", 0, ErrNoText
	}
	return cutRunes(text, maxExtractRunes), 0, nil
}

func flowdocText(doc *flowdoc.Doc) string {
	if doc == nil {
		return ""
	}
	var sb strings.Builder
	for _, blk := range doc.Blocks {
		text := strings.TrimSpace(blk.Text())
		if text == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(text)
	}
	return strings.TrimSpace(sb.String())
}

func ExtractPlainText(data []byte) (string, int, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		if r, err := charset.NewReader(bytes.NewReader(data), ""); err == nil {
			if out, err := io.ReadAll(io.LimitReader(r, maxSourceBytes)); err == nil && utf8.Valid(out) {
				data = out
			}
		}
	}
	text := strings.TrimSpace(strings.ToValidUTF8(string(data), ""))
	if text == "" {
		return "", 0, ErrNoText
	}
	return cutRunes(text, maxExtractRunes), 0, nil
}

func cutRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n])
}
