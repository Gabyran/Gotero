package epub

import (
	"archive/zip"
	"bytes"
	"container/list"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"

	"golang.org/x/net/html"
)

var ErrEncrypted = errors.New("epub: encrypted content")

var ErrNotFound = errors.New("epub: resource not found")

type Metadata struct {
	Title      string
	Authors    []string
	Language   string
	Identifier string
	Publisher  string
	Date       string
	Direction  string
	Version    string
}

type ManifestItem struct {
	ID         string
	Href       string
	MediaType  string
	Properties []string
}

type SpineItem struct {
	Index     int
	ID        string
	Href      string
	MediaType string
	Linear    bool
}

type TOCItem struct {
	Title    string
	Href     string
	Children []TOCItem
}

type Book struct {
	zip        *zip.Reader
	closer     io.Closer
	files      map[string]*zip.File
	lower      map[string]string
	opfPath    string
	opfDir     string
	metadata   Metadata
	manifest   []ManifestItem
	itemsByID  map[string]*ManifestItem
	spine      []SpineItem
	spineStep  int
	ncxID      string
	coverHref  string
	toc        []TOCItem
	pageList   []TOCItem
	cachedDocs map[int]*html.Node
	cacheElems map[int]*list.Element
	cacheList  *list.List
	cacheMax   int
	cacheMu    sync.Mutex
	textLens   map[int]int
	encrypted  bool
}

type containerXML struct {
	Rootfiles []struct {
		FullPath  string `xml:"full-path,attr"`
		MediaType string `xml:"media-type,attr"`
	} `xml:"rootfiles>rootfile"`
}

type encryptionXML struct {
	Data []struct {
		Method struct {
			Algorithm string `xml:"Algorithm,attr"`
		} `xml:"EncryptionMethod"`
	} `xml:"EncryptedData"`
}

type opfDocument struct {
	Version          string      `xml:"version,attr"`
	UniqueIdentifier string      `xml:"unique-identifier,attr"`
	Metadata         opfMeta     `xml:"metadata"`
	Manifest         opfManifest `xml:"manifest"`
	Spine            opfSpine    `xml:"spine"`
}

type opfMeta struct {
	Titles      []xmlText  `xml:"title"`
	Creators    []opfValue `xml:"creator"`
	Languages   []xmlText  `xml:"language"`
	Identifiers []opfID    `xml:"identifier"`
	Publishers  []xmlText  `xml:"publisher"`
	Dates       []xmlText  `xml:"date"`
	Metas       []opfTag   `xml:"meta"`
}

type xmlText struct {
	Text string
}

func (t *xmlText) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var sb strings.Builder
	depth := 0
	for {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch v := tok.(type) {
		case xml.CharData:
			sb.Write(v)
		case xml.StartElement:
			depth++
		case xml.EndElement:
			if depth == 0 && v.Name == start.Name {
				t.Text = sb.String()
				return nil
			}
			if depth > 0 {
				depth--
			}
		}
	}
}

type opfValue struct {
	Text string
}

func (v *opfValue) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var text xmlText
	if err := text.UnmarshalXML(d, start); err != nil {
		return err
	}
	v.Text = text.Text
	return nil
}

type opfID struct {
	Text string
	ID   string
}

func (v *opfID) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	for _, a := range start.Attr {
		if a.Name.Local == "id" {
			v.ID = a.Value
		}
	}
	var text xmlText
	if err := text.UnmarshalXML(d, start); err != nil {
		return err
	}
	v.Text = text.Text
	return nil
}

type opfTag struct {
	Name     string `xml:"name,attr"`
	Content  string `xml:"content,attr"`
	Property string `xml:"property,attr"`
	Refines  string `xml:"refines,attr"`
	Value    string `xml:",chardata"`
}

type opfManifest struct {
	Items []opfItem `xml:"item"`
}

type opfItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

type opfSpine struct {
	Toc       string       `xml:"toc,attr"`
	Direction string       `xml:"page-progression-direction,attr"`
	Refs      []opfItemRef `xml:"itemref"`
}

type opfItemRef struct {
	ID         string `xml:"id,attr"`
	IDRef      string `xml:"idref,attr"`
	Linear     string `xml:"linear,attr"`
	Properties string `xml:"properties,attr"`
}

func Open(name string) (*Book, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	b, err := NewReader(f, info.Size())
	if b != nil {
		b.closer = f
		return b, err
	}
	f.Close()
	return nil, err
}

func NewReader(r io.ReaderAt, size int64) (*Book, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("epub: read archive: %w", err)
	}
	b := &Book{
		zip:        zr,
		files:      make(map[string]*zip.File),
		lower:      make(map[string]string),
		itemsByID:  make(map[string]*ManifestItem),
		cachedDocs: make(map[int]*html.Node),
		cacheElems: make(map[int]*list.Element),
		cacheList:  list.New(),
		cacheMax:   8,
		textLens:   make(map[int]int),
		spineStep:  6,
	}
	for _, f := range zr.File {
		name := cleanPath(f.Name)
		if name == "" {
			continue
		}
		b.files[name] = f
		key := strings.ToLower(name)
		if _, ok := b.lower[key]; !ok {
			b.lower[key] = name
		}
	}
	if err := b.checkEncryption(); err != nil {
		if !errors.Is(err, ErrEncrypted) {
			return nil, err
		}
		b.encrypted = true
	}
	data, err := b.readEntry("META-INF/container.xml")
	if err != nil {
		return nil, fmt.Errorf("epub: container.xml: %w", err)
	}
	data = decodeMarkup(data)
	var root containerXML
	if err := xml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("epub: container.xml: %w", err)
	}
	opf := ""
	for _, rf := range root.Rootfiles {
		if rf.MediaType == "" || rf.MediaType == "application/oebps-package+xml" {
			opf = rf.FullPath
			break
		}
	}
	if opf == "" && len(root.Rootfiles) > 0 {
		opf = root.Rootfiles[0].FullPath
	}
	if opf == "" {
		return nil, errors.New("epub: container.xml has no rootfile")
	}
	b.opfPath = cleanPath(decodeHref(opf))
	if b.opfPath == "" {
		return nil, errors.New("epub: invalid package path")
	}
	b.opfDir = path.Dir(b.opfPath)
	if b.opfDir == "." {
		b.opfDir = ""
	}
	data, err = b.readEntry(b.opfPath)
	if err != nil {
		return nil, fmt.Errorf("epub: package: %w", err)
	}
	if err := b.parsePackage(data); err != nil {
		return nil, err
	}
	if b.encrypted {
		return b, ErrEncrypted
	}
	b.loadTOC()
	return b, nil
}

func (b *Book) Close() error {
	if b.closer == nil {
		return nil
	}
	err := b.closer.Close()
	b.closer = nil
	return err
}

func (b *Book) Metadata() Metadata {
	return b.metadata
}

func (b *Book) Manifest() []ManifestItem {
	out := make([]ManifestItem, len(b.manifest))
	for i, item := range b.manifest {
		out[i] = item
		out[i].Properties = append([]string(nil), item.Properties...)
	}
	return out
}

func (b *Book) Spine() []SpineItem {
	return append([]SpineItem(nil), b.spine...)
}

func (b *Book) CoverHref() string {
	return b.coverHref
}

func (b *Book) checkEncryption() error {
	data, err := b.readEntry("META-INF/encryption.xml")
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	data = decodeMarkup(data)
	var enc encryptionXML
	if err := xml.Unmarshal(data, &enc); err != nil {
		return nil
	}
	for _, ed := range enc.Data {
		switch ed.Method.Algorithm {
		case "http://www.idpf.org/2008/embedding", "http://ns.adobe.com/pdf/enc#RC":
		default:
			return ErrEncrypted
		}
	}
	return nil
}

func (b *Book) parsePackage(data []byte) error {
	data = decodeMarkup(data)
	var doc opfDocument
	if err := xml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("epub: package: %w", err)
	}
	b.metadata.Version = doc.Version
	b.metadata.Direction = doc.Spine.Direction
	b.ncxID = doc.Spine.Toc
	if len(doc.Metadata.Titles) > 0 {
		b.metadata.Title = strings.TrimSpace(doc.Metadata.Titles[0].Text)
	}
	for _, c := range doc.Metadata.Creators {
		if v := strings.TrimSpace(c.Text); v != "" {
			b.metadata.Authors = append(b.metadata.Authors, v)
		}
	}
	if len(doc.Metadata.Languages) > 0 {
		b.metadata.Language = strings.TrimSpace(doc.Metadata.Languages[0].Text)
	}
	for _, id := range doc.Metadata.Identifiers {
		if doc.UniqueIdentifier != "" && id.ID == doc.UniqueIdentifier {
			b.metadata.Identifier = strings.TrimSpace(id.Text)
			break
		}
		if b.metadata.Identifier == "" {
			b.metadata.Identifier = strings.TrimSpace(id.Text)
		}
	}
	if len(doc.Metadata.Publishers) > 0 {
		b.metadata.Publisher = strings.TrimSpace(doc.Metadata.Publishers[0].Text)
	}
	if len(doc.Metadata.Dates) > 0 {
		b.metadata.Date = strings.TrimSpace(doc.Metadata.Dates[0].Text)
	}
	b.spineStep = spineElementStep(data)
	for _, item := range doc.Manifest.Items {
		mi := ManifestItem{
			ID:         item.ID,
			Href:       b.resolveIn(b.opfDir, item.Href),
			MediaType:  item.MediaType,
			Properties: strings.Fields(item.Properties),
		}
		b.manifest = append(b.manifest, mi)
		cp := mi
		b.itemsByID[mi.ID] = &cp
	}
	for _, ref := range doc.Spine.Refs {
		item, ok := b.itemsByID[ref.IDRef]
		if !ok {
			return fmt.Errorf("epub: spine references unknown item %q", ref.IDRef)
		}
		sp := SpineItem{
			Index:     len(b.spine),
			ID:        item.ID,
			Href:      item.Href,
			MediaType: item.MediaType,
			Linear:    !strings.EqualFold(ref.Linear, "no"),
		}
		b.spine = append(b.spine, sp)
	}
	for i := range b.manifest {
		if hasProperty(b.manifest[i].Properties, "cover-image") {
			b.coverHref = b.manifest[i].Href
			break
		}
	}
	if b.coverHref == "" {
		for _, m := range doc.Metadata.Metas {
			if m.Name != "cover" || m.Content == "" {
				continue
			}
			if item, ok := b.itemsByID[m.Content]; ok {
				b.coverHref = item.Href
			}
			break
		}
	}
	return nil
}

func spineElementStep(data []byte) int {
	dec := xml.NewDecoder(bytes.NewReader(data))
	step := 6
	depth := 0
	index := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 2 {
				if t.Name.Local == "spine" {
					step = (index + 1) * 2
					return step
				}
				index++
			}
		case xml.EndElement:
			depth--
		}
	}
	return step
}

func hasProperty(props []string, want string) bool {
	for _, p := range props {
		if p == want {
			return true
		}
	}
	return false
}

func (b *Book) readEntry(name string) ([]byte, error) {
	return b.readEntryName(cleanPath(name))
}

func (b *Book) readEntryName(name string) ([]byte, error) {
	if name == "" {
		return nil, ErrNotFound
	}
	f, ok := b.files[name]
	if !ok {
		if alt, found := b.lower[strings.ToLower(name)]; found {
			f, ok = b.files[alt]
		}
	}
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func cleanPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "/")
	p = path.Clean(p)
	if p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return ""
	}
	return p
}

func decodeHref(h string) string {
	if d, err := url.PathUnescape(h); err == nil {
		return d
	}
	return h
}

func splitFragment(ref string) (string, string) {
	i := strings.IndexAny(ref, "?#")
	if i < 0 {
		return ref, ""
	}
	if ref[i] == '#' {
		return ref[:i], ref[i+1:]
	}
	rest := ref[i+1:]
	if j := strings.IndexByte(rest, '#'); j >= 0 {
		return ref[:i], rest[j+1:]
	}
	return ref[:i], ""
}

func (b *Book) resolveIn(baseDir, ref string) string {
	if ref == "" {
		return ""
	}
	if u, err := url.Parse(ref); err == nil && (u.IsAbs() || strings.HasPrefix(ref, "//")) {
		return ref
	}
	p, frag := splitFragment(ref)
	p = decodeHref(p)
	var out string
	if p == "" {
		out = baseDir
	} else if strings.HasPrefix(p, "/") {
		out = cleanPath(p)
	} else {
		out = cleanPath(path.Join(baseDir, p))
	}
	if frag != "" {
		out += "#" + decodeHref(frag)
	}
	return out
}
