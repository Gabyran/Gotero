package rtfscan

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	maxODFEntrySize = 64 << 20
	odfMimeType     = "application/vnd.oasis.opendocument.text"
	odfOfficeNS     = "urn:oasis:names:tc:opendocument:xmlns:office:1.0"
	odfTextNS       = "urn:oasis:names:tc:opendocument:xmlns:text:1.0"
)

func IsODFPath(p string) bool {
	return strings.EqualFold(filepath.Ext(strings.TrimSpace(p)), ".odt")
}

type odfSegment struct {
	plainStart int
	plainEnd   int
	rawStart   int64
	rawEnd     int64
	decoded    string
	isTag      bool
}

type odfParagraph struct {
	rawStart int64
	rawEnd   int64
	buf      strings.Builder
	text     string
	segs     []odfSegment
}

type odfParsedContent struct {
	rawXML             []byte
	paragraphs         []*odfParagraph
	officeTextEndStart int64
	officeTextEndEnd   int64
}

type odfInlinePending struct {
	name  xml.Name
	start int64
	attr  []xml.Attr
}

type odfEdit struct {
	start   int
	end     int
	replXML string
}

type odfPatch struct {
	start int64
	end   int64
	repl  string
}

func ScanODF(srcPath string) ([]Citation, error) {
	rawXML, _, _, err := readODFContent(srcPath)
	if err != nil {
		return nil, err
	}
	parsed, err := parseODFContent(rawXML)
	if err != nil {
		return nil, err
	}
	var out []Citation
	for _, p := range parsed.paragraphs {
		out = append(out, parsePlainCitations(p.text)...)
	}
	return out, nil
}

func FormatODF(srcPath, dstPath string, r Renderer, opt FormatOptions) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return fmt.Errorf("odf: invalid zip archive: %w", err)
	}

	contentFile, mimeFile, err := inspectODFArchive(zr)
	if err != nil {
		return err
	}

	rawXML, err := readODFEntry(contentFile, maxODFEntrySize)
	if err != nil {
		return err
	}
	mimeBytes := []byte(odfMimeType)
	if mimeFile != nil {
		mimeBytes, err = readODFEntry(mimeFile, maxODFEntrySize)
		if err != nil {
			return err
		}
	}

	outXML := rawXML
	if r != nil {
		outXML, err = rewriteODFContent(rawXML, r, opt)
		if err != nil {
			return err
		}
	}

	return writeODFAtomic(dstPath, zr, mimeBytes, outXML)
}

func readODFContent(srcPath string) ([]byte, []byte, *zip.Reader, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return nil, nil, nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, nil, nil, err
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, nil, nil, fmt.Errorf("odf: invalid zip archive: %w", err)
	}
	contentFile, mimeFile, err := inspectODFArchive(zr)
	if err != nil {
		return nil, nil, nil, err
	}
	rawXML, err := readODFEntry(contentFile, maxODFEntrySize)
	if err != nil {
		return nil, nil, nil, err
	}
	var mimeBytes []byte
	if mimeFile != nil {
		mimeBytes, err = readODFEntry(mimeFile, maxODFEntrySize)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	return rawXML, mimeBytes, zr, nil
}

func inspectODFArchive(zr *zip.Reader) (contentFile, mimeFile *zip.File, err error) {
	for _, zf := range zr.File {
		if err := validateODFEntryName(zf.Name); err != nil {
			return nil, nil, err
		}
		if zf.UncompressedSize64 > maxODFEntrySize {
			return nil, nil, fmt.Errorf("odf: zip entry %q exceeds 64 MiB uncompressed limit", zf.Name)
		}
		switch zf.Name {
		case "content.xml":
			contentFile = zf
		case "mimetype":
			mimeFile = zf
		}
	}
	if contentFile == nil {
		return nil, nil, errors.New("odf: missing content.xml")
	}
	return contentFile, mimeFile, nil
}

func validateODFEntryName(name string) error {
	if name == "" || strings.ContainsRune(name, 0) {
		return fmt.Errorf("odf: invalid zip entry name %q", name)
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") || strings.Contains(name, "\\") {
		return fmt.Errorf("odf: unsafe zip entry path %q", name)
	}
	if len(name) >= 2 && name[1] == ':' {
		return fmt.Errorf("odf: unsafe zip entry path %q", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return fmt.Errorf("odf: unsafe zip entry path %q", name)
		}
	}
	cleaned := path.Clean(name)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return fmt.Errorf("odf: unsafe zip entry path %q", name)
	}
	return nil
}

func readODFEntry(zf *zip.File, limit int64) ([]byte, error) {
	if zf.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("odf: zip entry %q exceeds %d bytes limit", zf.Name, limit)
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	closeErr := rc.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("odf: zip entry %q exceeds %d bytes limit", zf.Name, limit)
	}
	return data, nil
}

func parseODFContent(rawXML []byte) (*odfParsedContent, error) {
	dec := xml.NewDecoder(bytes.NewReader(rawXML))
	var out odfParsedContent
	out.rawXML = rawXML

	officeTextDepth := 0
	var paraStack []*odfParagraph
	var inlinePending *odfInlinePending

	for {
		tokStart := dec.InputOffset()
		tok, err := dec.Token()
		tokEnd := dec.InputOffset()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("odf: invalid content.xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			inlinePending = nil
			if isODFOfficeText(t.Name) {
				officeTextDepth++
			} else if officeTextDepth > 0 && isODFTextBlock(t.Name) {
				paraStack = append(paraStack, &odfParagraph{rawStart: tokStart})
			} else if len(paraStack) > 0 && isODFInlineEmpty(t.Name) {
				inlinePending = &odfInlinePending{name: t.Name, start: tokStart, attr: t.Attr}
			}
		case xml.EndElement:
			if inlinePending != nil && t.Name == inlinePending.name && len(paraStack) > 0 {
				p := paraStack[len(paraStack)-1]
				text := odfInlineText(inlinePending.name.Local, inlinePending.attr)
				start := p.buf.Len()
				p.buf.WriteString(text)
				p.segs = append(p.segs, odfSegment{
					plainStart: start,
					plainEnd:   p.buf.Len(),
					rawStart:   inlinePending.start,
					rawEnd:     tokEnd,
					isTag:      true,
				})
				inlinePending = nil
				continue
			}
			inlinePending = nil
			if officeTextDepth > 0 && isODFTextBlock(t.Name) && len(paraStack) > 0 {
				p := paraStack[len(paraStack)-1]
				paraStack = paraStack[:len(paraStack)-1]
				p.rawEnd = tokEnd
				p.text = p.buf.String()
				out.paragraphs = append(out.paragraphs, p)
			} else if isODFOfficeText(t.Name) && officeTextDepth > 0 {
				officeTextDepth--
				if officeTextDepth == 0 {
					out.officeTextEndStart = tokStart
					out.officeTextEndEnd = tokEnd
				}
			}
		case xml.CharData:
			inlinePending = nil
			if len(paraStack) > 0 {
				p := paraStack[len(paraStack)-1]
				s := string(t)
				start := p.buf.Len()
				p.buf.WriteString(s)
				p.segs = append(p.segs, odfSegment{
					plainStart: start,
					plainEnd:   p.buf.Len(),
					rawStart:   tokStart,
					rawEnd:     tokEnd,
					decoded:    s,
				})
			}
		default:
			inlinePending = nil
		}
	}
	return &out, nil
}

func isODFOfficeText(name xml.Name) bool {
	return name.Local == "text" && (name.Space == odfOfficeNS || name.Space == "")
}

func isODFTextBlock(name xml.Name) bool {
	return (name.Local == "p" || name.Local == "h") && (name.Space == odfTextNS || name.Space == "")
}

func isODFInlineEmpty(name xml.Name) bool {
	if name.Space != odfTextNS && name.Space != "" {
		return false
	}
	return name.Local == "s" || name.Local == "tab" || name.Local == "line-break"
}

func odfInlineText(local string, attrs []xml.Attr) string {
	switch local {
	case "s":
		count := 1
		for _, a := range attrs {
			if a.Name.Local == "c" {
				if n, err := strconv.Atoi(a.Value); err == nil && n > 0 && n <= 1024 {
					count = n
				}
			}
		}
		return strings.Repeat(" ", count)
	case "tab":
		return "\t"
	case "line-break":
		return "\n"
	default:
		return ""
	}
}

func parsePlainCitations(content string) []Citation {
	var out []Citation
	lastEnd := 0
	for pos := 0; pos < len(content); {
		rel := strings.IndexByte(content[pos:], '{')
		if rel < 0 {
			break
		}
		start := pos + rel
		closeRel := strings.IndexByte(content[start+1:], '}')
		if closeRel < 0 {
			break
		}
		end := start + 1 + closeRel + 1
		if nested := strings.LastIndexByte(content[start+1:end-1], '{'); nested >= 0 {
			pos = start + 1 + nested
			continue
		}
		inner := content[start+1 : end-1]
		if suppressedPartRe.MatchString(`\{` + inner + `\}`) {
			from := start - 100
			if from < lastEnd {
				from = lastEnd
			}
			if from < 0 {
				from = 0
			}
			probe := content[from:start] + `\{` + inner + `\}`
			if sm := suppressedCiteRe.FindStringSubmatch(probe); sm != nil {
				out = append(out, Citation{
					Strings:        []string{unescapeBraces(sm[1])},
					Pages:          []string{""},
					Data:           []CitationData{{Creators: sm[2], Date: sm[4]}},
					SuppressAuthor: true,
					Start:          start,
					End:            end,
				})
				lastEnd = end
				pos = end
				continue
			}
		}
		citation := Citation{Start: start, End: end}
		creatorsIdx := citationPartRe.SubexpIndex("creators")
		titleIdx := citationPartRe.SubexpIndex("title")
		dateIdx := citationPartRe.SubexpIndex("date")
		pagesIdx := citationPartRe.SubexpIndex("pages")
		for _, m := range citationPartRe.FindAllStringSubmatch(inner, -1) {
			title := ""
			for _, g := range m[titleIdx+1 : titleIdx+1+titleGroups] {
				if g != "" {
					title = g
					break
				}
			}
			citation.Strings = append(citation.Strings, unescapeBraces(m[1]))
			citation.Pages = append(citation.Pages, m[pagesIdx])
			citation.Data = append(citation.Data, CitationData{
				Creators: m[creatorsIdx],
				Title:    title,
				Date:     m[dateIdx],
			})
		}
		if len(citation.Strings) > 0 {
			out = append(out, citation)
			lastEnd = end
		}
		pos = end
	}
	return out
}

func rewriteODFContent(rawXML []byte, r Renderer, opt FormatOptions) ([]byte, error) {
	parsed, err := parseODFContent(rawXML)
	if err != nil {
		return nil, err
	}
	if parsed.officeTextEndEnd == 0 {
		return nil, errors.New("odf: missing </office:text> in content.xml")
	}

	isNote := r.NoteStyle()
	noteClass := "footnote"
	if opt.DisplayAs == "endnotes" {
		noteClass = "endnote"
	}
	noteCounter := 0
	var bibPlaceholderPara *odfParagraph
	var patches []odfPatch

	for _, p := range parsed.paragraphs {
		if strings.TrimSpace(p.text) == "{Bibliography}" && bibPlaceholderPara == nil {
			bibPlaceholderPara = p
		}
		cites := parsePlainCitations(p.text)
		if len(cites) == 0 {
			continue
		}
		edits := make([]odfEdit, 0, len(cites))
		for _, c := range cites {
			rendered, err := r.Citation(c)
			if err != nil {
				return nil, err
			}
			edStart := c.Start
			edEnd := c.End
			replXML := escapeODFText(rendered)
			if isNote {
				noteCounter++
				if edStart > 0 && p.text[edStart-1] == ' ' {
					edStart--
				}
				punct := ""
				if edEnd < len(p.text) && strings.IndexByte(".,!?", p.text[edEnd]) >= 0 {
					punct = string(p.text[edEnd])
					edEnd++
				}
				replXML = punct + fmt.Sprintf(
					`<text:note text:id="ftn%d" text:note-class="%s"><text:note-citation>%d</text:note-citation><text:note-body><text:p>%s</text:p></text:note-body></text:note>`,
					noteCounter, noteClass, noteCounter, escapeODFText(rendered),
				)
			}
			edits = append(edits, odfEdit{start: edStart, end: edEnd, replXML: replXML})
		}
		patches = append(patches, buildParagraphPatches(p, edits)...)
	}

	bib, err := r.Bibliography()
	if err != nil {
		return nil, err
	}
	if bibXML := formatODFBibliographyXML(bib); bibXML != "" {
		if bibPlaceholderPara != nil {
			patches = append(patches, odfPatch{
				start: bibPlaceholderPara.rawStart,
				end:   bibPlaceholderPara.rawEnd,
				repl:  bibXML,
			})
		} else if parsed.officeTextEndStart == parsed.officeTextEndEnd &&
			parsed.officeTextEndStart >= 2 &&
			string(rawXML[parsed.officeTextEndStart-2:parsed.officeTextEndStart]) == "/>" {
			patches = append(patches, odfPatch{
				start: parsed.officeTextEndStart - 2,
				end:   parsed.officeTextEndStart,
				repl:  ">" + bibXML + "</office:text>",
			})
		} else {
			patches = append(patches, odfPatch{
				start: parsed.officeTextEndStart,
				end:   parsed.officeTextEndStart,
				repl:  bibXML,
			})
		}
	}

	out := applyODFPatches(rawXML, patches)
	dec := xml.NewDecoder(bytes.NewReader(out))
	for {
		if _, err := dec.Token(); err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("odf: formatted content.xml is invalid: %w", err)
		}
	}
	return out, nil
}

func buildParagraphPatches(p *odfParagraph, edits []odfEdit) []odfPatch {
	var patches []odfPatch
	for _, seg := range p.segs {
		var overlapped []odfEdit
		for _, ed := range edits {
			if ed.end > seg.plainStart && ed.start < seg.plainEnd {
				overlapped = append(overlapped, ed)
			}
		}
		if len(overlapped) == 0 {
			continue
		}
		if seg.isTag {
			patches = append(patches, odfPatch{
				start: seg.rawStart,
				end:   seg.rawEnd,
				repl:  "",
			})
			continue
		}
		var b strings.Builder
		cursor := seg.plainStart
		for _, ed := range overlapped {
			if ed.start > cursor {
				b.WriteString(escapeODFText(seg.decoded[cursor-seg.plainStart : ed.start-seg.plainStart]))
			}
			if ed.start >= seg.plainStart && ed.start < seg.plainEnd {
				b.WriteString(ed.replXML)
			}
			if ed.end > cursor {
				if ed.end < seg.plainEnd {
					cursor = ed.end
				} else {
					cursor = seg.plainEnd
				}
			}
		}
		if cursor < seg.plainEnd {
			b.WriteString(escapeODFText(seg.decoded[cursor-seg.plainStart:]))
		}
		patches = append(patches, odfPatch{
			start: seg.rawStart,
			end:   seg.rawEnd,
			repl:  b.String(),
		})
	}
	return patches
}

func applyODFPatches(raw []byte, patches []odfPatch) []byte {
	if len(patches) == 0 {
		return raw
	}
	sort.SliceStable(patches, func(i, j int) bool {
		if patches[i].start == patches[j].start {
			return patches[i].end < patches[j].end
		}
		return patches[i].start < patches[j].start
	})
	var b bytes.Buffer
	b.Grow(len(raw))
	var cursor int64
	for _, p := range patches {
		if p.start < cursor {
			continue
		}
		b.Write(raw[cursor:p.start])
		b.WriteString(p.repl)
		cursor = p.end
	}
	b.Write(raw[cursor:])
	return b.Bytes()
}

func formatODFBibliographyXML(bib string) string {
	norm := strings.ReplaceAll(bib, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var b strings.Builder
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		b.WriteString("<text:p>")
		b.WriteString(escapeODFText(line))
		b.WriteString("</text:p>")
	}
	return b.String()
}

var odfXMLReplacer = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
)

func escapeODFText(s string) string {
	return odfXMLReplacer.Replace(s)
}

func writeODFAtomic(dstPath string, zr *zip.Reader, mimeBytes, outContentXML []byte) error {
	dir := filepath.Dir(dstPath)
	tmp, err := os.CreateTemp(dir, ".gotero-odf-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			tmp.Close()
			os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmp)
	mw, err := zw.CreateHeader(&zip.FileHeader{
		Name:   "mimetype",
		Method: zip.Store,
	})
	if err != nil {
		return err
	}
	if _, err := mw.Write(mimeBytes); err != nil {
		return err
	}

	for _, zf := range zr.File {
		if zf.Name == "mimetype" {
			continue
		}
		if zf.Name == "content.xml" {
			hdr := zf.FileHeader
			hdr.CompressedSize = 0
			hdr.CompressedSize64 = 0
			hdr.UncompressedSize = 0
			hdr.UncompressedSize64 = 0
			hdr.CRC32 = 0
			if hdr.Method == 0 {
				hdr.Method = zip.Deflate
			}
			cw, err := zw.CreateHeader(&hdr)
			if err != nil {
				return err
			}
			if _, err := cw.Write(outContentXML); err != nil {
				return err
			}
			continue
		}
		if err := zw.Copy(zf); err != nil {
			return err
		}
	}

	if err := zw.Close(); err != nil {
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	renamed = true
	return nil
}
