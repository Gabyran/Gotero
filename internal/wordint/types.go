package wordint

import (
	"context"
	"errors"
)

const (
	FieldTypeField    = "Field"
	FieldTypeBookmark = "Bookmark"

	NoteNone     = 0
	NoteFootnote = 1
	NoteEndnote  = 2

	FormatRTF = "rtf"
)

var ErrNotImplemented = errors.New("wordint: not implemented")

type Field interface {
	Delete() error
	RemoveCode() error
	Select() error
	SetText(text string, isRich bool) error
	Text() (string, error)
	SetCode(code string) error
	Code() (string, error)
	NoteIndex() (int, error)
	IsAdjacentToNext() (bool, error)
	Equals(other Field) (bool, error)
	Close()
}

type BibStyle struct {
	FirstLineIndent int
	BodyIndent      int
	LineSpacing     int
	EntrySpacing    int
	TabStops        []int
}

type Document interface {
	Activate() error
	DisplayAlert(text string, icon, buttons int) (int, error)
	CanInsertField(fieldType string) (bool, error)
	CursorInField(fieldType string) (Field, error)
	DocumentData() (string, error)
	SetDocumentData(data string) error
	InsertField(fieldType string, noteType int) (Field, error)
	Fields(fieldType string) ([]Field, error)
	Convert(fields []Field, toFieldType string, noteTypes []int) error
	SetBibliographyStyle(style BibStyle) error
	InsertText(html string) error
	ConvertPlaceholdersToFields(placeholders []string, noteType int, fieldType string) ([]Field, error)
	ExportDocument(fieldType, importInstructions string) error
	ImportDocument(fieldType string) (bool, error)
	Cleanup() error
	Complete() error
	Close()
}

type Opener interface {
	Open(agent, documentName string) (Document, error)
}

type Item struct {
	ID   int64
	Key  string
	URIs []string
	CSL  map[string]any
}

type Library interface {
	ItemByID(ctx context.Context, id int64) (*Item, error)
	ItemByURIs(ctx context.Context, uris []string) (*Item, error)
}

type RenderItem struct {
	ID             string
	Locator        string
	Label          string
	Prefix         string
	Suffix         string
	SuppressAuthor bool
	AuthorOnly     bool
}

type RenderCluster struct {
	ID        string
	NoteIndex int
	Items     []RenderItem
}

type RenderRequest struct {
	StyleID        string
	Locale         string
	Format         string
	Items          []map[string]any
	Clusters       []RenderCluster
	Uncited        []string
	Bibliography   bool
	AutoAbbreviate bool
	LinkCitations  bool
}

type RenderedEntry struct {
	ID   string
	Text string
}

type RenderedBibliography struct {
	Entries []RenderedEntry
	Params  map[string]any
}

type RenderResult struct {
	Clusters     map[string]string
	Bibliography *RenderedBibliography
}

type StyleInfo struct {
	Class           string
	HasBibliography bool
}

type Renderer interface {
	Render(ctx context.Context, req RenderRequest) (*RenderResult, error)
	StyleInfo(ctx context.Context, styleID, locale string) (StyleInfo, error)
}

type CitationDialogItem struct {
	Ref            string
	ItemID         int64
	Title          string
	Creators       string
	Year           string
	Container      string
	Locator        string
	Label          string
	Prefix         string
	Suffix         string
	SuppressAuthor bool
}

type CitationDialogRequest struct {
	Items   []CitationDialogItem
	Editing bool
}

type DocPrefs struct {
	StyleID            string
	Locale             string
	NoteType           int
	FieldType          string
	DelayUpdates       bool
	AutoAbbreviate     bool
	BidirectionalLinks bool
}

type BibEditEntry struct {
	ID      string
	Text    string
	Custom  string
	Omitted bool
}

type NoteDialogResult struct {
	NoteID       int64
	HTML         string
	SwitchToCite bool
	CiteItems    []CitationDialogItem
}

type NoteCiteDialoger interface {
	SelectNoteOrCite(ctx context.Context) (NoteDialogResult, bool, error)
}

type Dialogs interface {
	Citation(ctx context.Context, req CitationDialogRequest) ([]CitationDialogItem, bool, error)
	DocPrefs(ctx context.Context, cur DocPrefs, first bool) (DocPrefs, bool, error)
	EditBibliography(ctx context.Context, entries []BibEditEntry) ([]BibEditEntry, bool, error)
}

type Deps struct {
	Opener           Opener
	Library          Library
	Renderer         Renderer
	Dialogs          Dialogs
	DefaultStyle     func() (styleID, locale string)
	LocalUserKey     func() string
	OnError          func(command string, err error)
	SelectNoteDialog func(ctx context.Context) (int64, bool, error)
	SelectNoteOrCite func(ctx context.Context) (NoteDialogResult, bool, error)
	NoteContent      func(ctx context.Context, noteID int64) (string, error)
}

type CitationItemData struct {
	ID             any            `json:"id,omitempty"`
	URIs           []string       `json:"uris,omitempty"`
	ItemData       map[string]any `json:"itemData,omitempty"`
	Locator        string         `json:"locator,omitempty"`
	Label          string         `json:"label,omitempty"`
	Prefix         string         `json:"prefix,omitempty"`
	Suffix         string         `json:"suffix,omitempty"`
	SuppressAuthor bool           `json:"suppress-author,omitempty"`
	AuthorOnly     bool           `json:"author-only,omitempty"`
	Extra          map[string]any `json:"-"`
}

type CitationProperties struct {
	FormattedCitation string         `json:"formattedCitation,omitempty"`
	PlainCitation     string         `json:"plainCitation,omitempty"`
	NoteIndex         int            `json:"noteIndex"`
	Custom            string         `json:"custom,omitempty"`
	DontUpdate        bool           `json:"dontUpdate,omitempty"`
	Extra             map[string]any `json:"-"`
}

type CitationData struct {
	CitationID    string             `json:"citationID"`
	Properties    CitationProperties `json:"properties"`
	CitationItems []CitationItemData `json:"citationItems"`
	Schema        string             `json:"schema,omitempty"`
	Extra         map[string]any     `json:"-"`
}

type BibliographyData struct {
	Uncited [][]string     `json:"uncited,omitempty"`
	Omitted [][]string     `json:"omitted,omitempty"`
	Custom  [][]any        `json:"custom,omitempty"`
	Extra   map[string]any `json:"-"`
}

type FieldKind int

const (
	FieldUnknown FieldKind = iota
	FieldCitation
	FieldBibliography
	FieldTemp
)

type FieldCode struct {
	Kind         FieldKind
	Citation     *CitationData
	Bibliography *BibliographyData
}

type DocumentData struct {
	SessionID     string
	Prefs         DocPrefs
	HasBib        bool
	BibSet        bool
	Version       int
	ZoteroVersion string
	Extra         map[string]any
}
