package icons

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/kubai"
)

type HeroOptions struct {
	Size     float32
	Color    s.Color
	Hovered  func() bool
	Still    bool
	NoShadow bool
	Label    string
}

var heroLookup = map[string]func() *kubai.Icon{
	"book-open":   kubai.BookOpen,
	"check":       kubai.CircleCheck,
	"file-text":   kubai.FileText,
	"folder":      kubai.Folder,
	"globe":       kubai.Globe,
	"image":       kubai.Image,
	"inbox":       kubai.Inbox,
	"library-big": kubai.Library,
	"lock":        kubai.Lock,
	"paperclip":   kubai.Paperclip,
	"search":      kubai.Search,
	"trash-2":     kubai.Trash,
}

func Hero(name string, opts HeroOptions) ui.Element {
	size := opts.Size
	if size <= 0 {
		size = 28
	}
	fn, ok := heroLookup[name]
	if !ok {
		return Animated(name, AnimOptions{
			Size:    size,
			Color:   opts.Color,
			Hovered: opts.Hovered,
			Still:   opts.Still,
			Label:   opts.Label,
		})
	}
	col := opts.Color
	if !col.IsSet() {
		col = s.LightDark(s.Palette.Accent, s.Hex("#5277a8"))
	}
	return fn().View(kubai.Options{
		Size:     size,
		Color:    col,
		Variant:  kubai.Soft,
		Hovered:  opts.Hovered,
		Still:    opts.Still,
		NoShadow: opts.NoShadow,
		Label:    opts.Label,
	})
}

func AttachmentHero(contentType string, opts HeroOptions) ui.Element {
	name := "paperclip"
	switch {
	case contentType == "application/pdf", contentType == "application/caj":
		name = "file-text"
	case contentType == "application/epub+zip":
		name = "book-open"
	case strings.HasPrefix(contentType, "text/html"):
		name = "globe"
	case strings.HasPrefix(contentType, "image/"):
		name = "image"
	}
	return Hero(name, opts)
}
