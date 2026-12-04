package icons

import (
	"embed"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed svg/*.svg
var files embed.FS

var (
	mu    sync.Mutex
	cache = map[string]*ui.SVG{}
)

func Get(name string) *ui.SVG {
	mu.Lock()
	defer mu.Unlock()
	if s, ok := cache[name]; ok {
		return s
	}
	b, err := files.ReadFile("svg/" + name + ".svg")
	if err != nil {
		b, _ = files.ReadFile("svg/file.svg")
	}
	s := ui.MustParseSVG(b)
	cache[name] = s
	return s
}

var itemTypes = map[string]string{
	"book":                "book",
	"bookSection":         "book-open",
	"journalArticle":      "newspaper",
	"magazineArticle":     "newspaper",
	"newspaperArticle":    "newspaper",
	"thesis":              "graduation-cap",
	"webpage":             "globe",
	"blogPost":            "globe",
	"forumPost":           "globe",
	"presentation":        "presentation",
	"manuscript":          "scroll",
	"letter":              "mail",
	"interview":           "user-round",
	"podcast":             "mic",
	"audioRecording":      "music",
	"radioBroadcast":      "mic",
	"film":                "film",
	"videoRecording":      "clapperboard",
	"tvBroadcast":         "clapperboard",
	"case":                "scale",
	"statute":             "scale",
	"bill":                "landmark",
	"hearing":             "landmark",
	"computerProgram":     "app-window",
	"map":                 "map",
	"artwork":             "image",
	"dataset":             "file-spreadsheet",
	"note":                "notebook-pen",
	"attachment":          "paperclip",
	"conferencePaper":     "presentation",
	"report":              "file-text",
	"document":            "file",
	"encyclopediaArticle": "book-open",
	"dictionaryEntry":     "book-open",
	"patent":              "landmark",
	"standard":            "file-text",
	"preprint":            "file-text",
}

func ItemType(t string) *ui.SVG {
	if n, ok := itemTypes[t]; ok {
		return Get(n)
	}
	return Get("file")
}

func Attachment(contentType string) *ui.SVG {
	switch {
	case contentType == "application/pdf", contentType == "application/caj":
		return Get("file-text")
	case contentType == "application/epub+zip":
		return Get("book-open")
	case strings.HasPrefix(contentType, "text/html"):
		return Get("globe")
	case strings.HasPrefix(contentType, "image/"):
		return Get("image")
	}
	return Get("paperclip")
}
