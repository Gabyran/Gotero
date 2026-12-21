package icons

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/line"
)

const DefaultStrokeWidth = 1.75

type Variant uint8

const (
	VariantOutline Variant = iota
	VariantLineDuo
	VariantFill
	VariantSolidTint
)

type AnimOptions struct {
	Size        float32
	Color       s.Color
	ColorFunc   func() s.Color
	Variant     Variant
	StrokeWidth float64
	Hovered     func() bool
	Still       bool
	Label       string
}

var lineLookup = map[string]func() *line.Icon{
	"align-left":           line.AlignLeft,
	"app-window":           line.AppWindow,
	"arrow-left-right":     line.ArrowLeftRight,
	"arrow-up":             line.ArrowUp,
	"arrow-up-right":       line.ArrowUpRight,
	"bold":                 line.Bold,
	"book":                 line.Book,
	"book-open":            line.BookOpen,
	"check":                line.Check,
	"chevron-down":         line.ChevronDown,
	"chevron-left":         line.ChevronLeft,
	"chevron-right":        line.ChevronRight,
	"chevron-up":           line.ChevronUp,
	"circle-alert":         line.CircleAlert,
	"circle-plus":          line.CirclePlus,
	"clapperboard":         line.Clapperboard,
	"columns-2":            line.Columns2,
	"copy":                 line.Copy,
	"corner-down-right":    line.CornerDownRight,
	"download":             line.Download,
	"ellipsis":             line.MoreHorizontal,
	"eraser":               line.Eraser,
	"file":                 line.File,
	"file-spreadsheet":     line.FileSpreadsheet,
	"file-text":            line.FileText,
	"film":                 line.Film,
	"flame":                line.Flame,
	"folder":               line.Folder,
	"folder-open":          line.FolderOpen,
	"folder-plus":          line.FolderPlus,
	"globe":                line.Globe,
	"graduation-cap":       line.GraduationCap,
	"grip-vertical":        line.GripVertical,
	"highlighter":          line.Highlighter,
	"history":              line.History,
	"image":                line.Image,
	"inbox":                line.Inbox,
	"indent-decrease":      line.Outdent,
	"indent-increase":      line.Indent,
	"info":                 line.Info,
	"italic":               line.Italic,
	"keyboard":             line.Keyboard,
	"landmark":             line.Landmark,
	"languages":            line.Languages,
	"layout-grid":          line.LayoutGrid,
	"library-big":          line.Library,
	"link":                 line.Link,
	"list":                 line.List,
	"list-filter":          line.Filter,
	"list-ordered":         line.ListOrdered,
	"list-tree":            line.ListTree,
	"lock":                 line.Lock,
	"mail":                 line.Mail,
	"map":                  line.Map,
	"map-pin":              line.MapPin,
	"message-square-plus":  line.MessageSquarePlus,
	"message-square-quote": line.MessageSquareQuote,
	"message-square-text":  line.MessageSquareText,
	"mic":                  line.Mic,
	"minus":                line.Minus,
	"music":                line.Music,
	"newspaper":            line.Newspaper,
	"notebook-pen":         line.NotebookPen,
	"package":              line.Package,
	"palette":              line.Palette,
	"panel-left":           line.Sidebar,
	"panel-right":          line.PanelRight,
	"paperclip":            line.Paperclip,
	"pen-line":             line.PencilLine,
	"pencil":               line.Pencil,
	"play":                 line.Play,
	"plug":                 line.Plug,
	"plus":                 line.Plus,
	"presentation":         line.Presentation,
	"printer":              line.Printer,
	"puzzle":               line.Puzzle,
	"quote":                line.Quote,
	"refresh-cw":           line.Sync,
	"remove-formatting":    line.RemoveFormatting,
	"rotate-ccw":           line.RotateCcw,
	"rotate-cw":            line.RotateCw,
	"scale":                line.Scale,
	"scan-barcode":         line.ScanBarcode,
	"scroll":               line.Scroll,
	"search":               line.Search,
	"search-x":             line.SearchX,
	"settings":             line.Settings,
	"square":               line.Square,
	"square-dashed":        line.SquareDashed,
	"square-pen":           line.SquarePen,
	"star":                 line.Star,
	"star-filled":          line.Star,
	"sticky-note":          line.StickyNote,
	"strikethrough":        line.Strikethrough,
	"subscript":            line.Subscript,
	"superscript":          line.Superscript,
	"tag":                  line.Tag,
	"text-select":          line.TextSelect,
	"trash-2":              line.Trash,
	"type":                 line.Type,
	"underline":            line.Underline,
	"user-round":           line.UserRound,
	"x":                    line.X,
	"zoom-in":              line.ZoomIn,
	"zoom-out":             line.ZoomOut,
}

func toLineVariant(v Variant) line.Variant {
	switch v {
	case VariantLineDuo:
		return line.LineDuo
	case VariantFill:
		return line.Fill
	case VariantSolidTint:
		return line.SolidTint
	default:
		return line.Outline
	}
}

func Animated(name string, opts AnimOptions) ui.Element {
	size := opts.Size
	if size <= 0 {
		size = 16
	}
	fn, ok := lineLookup[name]
	if !ok {
		ic := ui.Icon(Get(name)).Style(s.FontSize(size), s.NoShrink(true))
		if opts.ColorFunc != nil {
			ic = ic.Style(s.TextColor(opts.ColorFunc))
		} else if opts.Color.IsSet() {
			ic = ic.Style(s.TextColor(opts.Color))
		}
		if opts.Label != "" {
			ic = ic.Label(opts.Label)
		}
		return ic
	}
	stroke := opts.StrokeWidth
	if stroke <= 0 {
		stroke = DefaultStrokeWidth
	}
	variant := opts.Variant
	if name == "star-filled" && variant == VariantOutline {
		variant = VariantFill
	}
	col := opts.Color
	if !col.IsSet() && opts.ColorFunc == nil {
		col = s.Palette.TextMuted
	}
	lo := line.Options{
		Size:        size,
		Color:       col,
		ColorFunc:   opts.ColorFunc,
		Variant:     toLineVariant(variant),
		StrokeWidth: stroke,
		Hovered:     opts.Hovered,
		Still:       opts.Still,
		Label:       opts.Label,
	}
	if variant == VariantLineDuo {
		lo.Light = s.LightDark(s.Hex("#8893a6"), s.Hex("#5c6c84"))
	}
	if variant == VariantSolidTint {
		lo.FillColor = s.LightDark(s.Hex("#d5dde8"), s.Hex("#2e3746"))
	}
	return fn().View(lo)
}
