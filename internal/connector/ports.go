package connector

import (
	"context"
	"errors"
)

var (
	ErrNotFound  = errors.New("connector: not found")
	ErrReadOnly  = errors.New("connector: read-only")
	ErrBadTarget = errors.New("connector: unsupported target")
)

type File struct {
	Data        []byte
	ContentType string
	Filename    string
}

type Store interface {
	Libraries(ctx context.Context) ([]Library, error)
	Collections(ctx context.Context, libraryID int) ([]Collection, error)
	ResolveTarget(ctx context.Context, treeViewID string) (Target, error)

	Tags(ctx context.Context, libraryID int) ([]Tag, error)

	SaveItems(ctx context.Context, libraryID int, items []ItemData) ([]Item, error)
	MoveItem(ctx context.Context, item Item, libraryID int) (Item, error)
	Items(ctx context.Context, libraryID int) ([]Item, error)
	Item(ctx context.Context, libraryID int, key string) (Item, error)
	Children(ctx context.Context, libraryID int, parentKey string) ([]Item, error)
	DeleteItem(ctx context.Context, libraryID int, key string) error

	SaveFile(ctx context.Context, attachmentKey string, f File) error
	File(ctx context.Context, attachmentKey string) (File, error)
}

type Selection interface {
	SelectedTarget(ctx context.Context) (Target, error)
	SelectTarget(ctx context.Context, treeViewID string) error
}

const (
	PrefAutomaticSnapshots      = "automaticSnapshots"
	PrefDownloadAssociatedFiles = "downloadAssociatedFiles"
	PrefAutomaticTags           = "automaticTags"
)

type Prefs interface {
	PrefBool(key string, fallback bool) bool
}

type Recognizer interface {
	CanRecognize(ctx context.Context, attachment Item) bool
	Recognize(ctx context.Context, attachment Item) (Item, error)
}

type FileResolver struct {
	Title string
	URL   string
}

type Resolvers interface {
	Resolvers(ctx context.Context, item Item) ([]FileResolver, error)
	SaveFromResolver(ctx context.Context, item Item, resolvers []FileResolver) (Item, error)
}

type Translator struct {
	TranslatorID   string `json:"translatorID"`
	TranslatorType int    `json:"translatorType"`
	Label          string `json:"label"`
	Creator        string `json:"creator"`
	Target         string `json:"target"`
	TargetAll      bool   `json:"targetAll,omitempty"`
	MinVersion     string `json:"minVersion"`
	MaxVersion     string `json:"maxVersion"`
	Priority       int    `json:"priority"`
	BrowserSupport string `json:"browserSupport"`
	InRepository   bool   `json:"inRepository"`
	LastUpdated    string `json:"lastUpdated"`
}

type TranslatorRegistry interface {
	All(ctx context.Context) ([]Translator, error)
	WebTranslators(ctx context.Context, url string) ([]Translator, error)
	Get(ctx context.Context, id string) (Translator, error)
	Code(ctx context.Context, id string) (string, error)
	Hashes(ctx context.Context) (all string, sorted string, err error)
}

type Importer interface {
	Import(ctx context.Context, data string) ([]ItemData, error)
}

type StyleInstaller interface {
	InstallStyle(ctx context.Context, style, origin string) (name string, err error)
}

type ProxyProvider interface {
	Proxies(ctx context.Context) ([]map[string]any, error)
	Hostnames(ctx context.Context) ([]string, error)
}

type Detector interface {
	Detect(ctx context.Context, uri, html, cookie string) ([]Translator, error)
}

type Hooks struct {
	DelaySync  func(ctx context.Context, ms int) error
	SendToBack func(ctx context.Context) error
}
