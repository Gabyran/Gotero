package caj

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
)

// Format identifies the underlying container format of a CNKI .caj/.nh/.kdh file.
type Format int

const (
	FormatUnknown Format = iota
	FormatPDF            // Standard PDF file with a .caj extension
	FormatCAJ            // Modern CNKI CAJ container wrapping a disordered PDF + TOC
	FormatHN             // CNKI HN scanned/mixed container (JBIG / JBIG2 / JPEG + text)
	FormatC8             // Legacy HN variant starting with 0xC8 (no TOC)
	FormatKDH            // CNKI KDH container (XOR-obfuscated PDF)
	FormatTEB            // Legacy TEB format (unsupported)
)

func (f Format) String() string {
	switch f {
	case FormatPDF:
		return "PDF"
	case FormatCAJ:
		return "CAJ"
	case FormatHN:
		return "HN"
	case FormatC8:
		return "C8"
	case FormatKDH:
		return "KDH"
	case FormatTEB:
		return "TEB"
	default:
		return "unknown"
	}
}

var (
	// ErrUnsupported indicates a file format or variant that cannot be converted.
	ErrUnsupported = errors.New("caj: 不支持的 CAJ 子格式")
	// ErrEncrypted indicates a DRM-protected or password-encrypted document.
	ErrEncrypted = errors.New("caj: 文件受加密或 DRM 保护，无法直接解析，请使用外部软件打开或下载知网 PDF 版")
	// ErrInvalid indicates a truncated or structurally malformed CAJ file.
	ErrInvalid = errors.New("caj: 文件结构损坏或不完整")
	// ErrNoPages indicates no convertible pages were found in the document.
	ErrNoPages = errors.New("caj: 未找到可转换的页面")
	// ErrPureTextHN indicates an HN file containing only text records without page images.
	ErrPureTextHN = errors.New("caj: 纯文本 HN 格式暂不支持渲染为图像 PDF")
)

// Detect inspects the leading bytes of data and returns its CAJ container format.
func Detect(data []byte) Format {
	if len(data) < 4 {
		return FormatUnknown
	}
	trimmed := data
	if bytes.HasPrefix(trimmed, []byte{0xEF, 0xBB, 0xBF}) {
		trimmed = trimmed[3:]
	}
	if bytes.HasPrefix(trimmed, []byte("%PDF-")) {
		return FormatPDF
	}
	if data[0] == 0xC8 {
		return FormatC8
	}
	if data[0] == 'H' && data[1] == 'N' {
		return FormatHN
	}
	if string(data[:4]) == "KDH " {
		return FormatKDH
	}
	tag := bytes.TrimRight(data[:4], "\x00")
	switch string(tag) {
	case "CAJ":
		return FormatCAJ
	case "TEB":
		return FormatTEB
	}
	return FormatUnknown
}

// IsCAJData reports whether data starts with a non-PDF CAJ container header.
func IsCAJData(data []byte) bool {
	switch Detect(data) {
	case FormatCAJ, FormatHN, FormatC8, FormatKDH, FormatTEB:
		return true
	default:
		return false
	}
}

// IsCAJContentType reports whether ct is a known CAJ MIME type.
func IsCAJContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	switch ct {
	case "application/caj", "application/x-caj", "application/vnd.cnki.caj":
		return true
	default:
		return false
	}
}

// IsCAJExt reports whether filename has a CNKI CAJ-family extension.
func IsCAJExt(filename string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(filename))) {
	case ".caj", ".nh", ".kdh":
		return true
	default:
		return false
	}
}

// IsCAJAttachment reports whether an attachment's MIME type or filename indicates a CAJ document.
func IsCAJAttachment(contentType, filename string) bool {
	return IsCAJContentType(contentType) || IsCAJExt(filename)
}

func isHNNoTOC(data []byte) bool {
	return len(data) >= 6 && data[0] == 'H' && data[1] == 'N' && data[4] == 0xC8 && data[5] == 0x00
}
