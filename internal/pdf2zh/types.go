package pdf2zh

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type EngineKind string

const (
	EngineAuto EngineKind = "auto"

	EngineGo EngineKind = "go"

	EngineBabelDOC EngineKind = "babeldoc"
)

type OutputMode string

const (
	OutputDual OutputMode = "dual"
	OutputMono OutputMode = "mono"
	OutputBoth OutputMode = "both"
)

type DualLayout string

const (
	DualSideBySide  DualLayout = "side-by-side"
	DualAlternating DualLayout = "alternating"
)

type Translator func(ctx context.Context, text, from, to string) (string, error)

type OpenAIConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	Direct  bool
}

type TermEntry struct {
	Src string
	Dst string
}

type Progress struct {
	Stage   string
	Done    int
	Total   int
	Message string
}

type Options struct {
	InputPath  string
	OutputDir  string
	Engine     EngineKind
	Mode       OutputMode
	DualLayout DualLayout

	DualTranslateFirst bool

	Pages string

	From string

	To string

	Concurrency int

	SkipReferences bool

	TranslateTables bool

	IgnoreCache bool

	OCRMode string

	DataDir string

	Terms []TermEntry

	Translator Translator

	ExternalCacheGet func(text, to string) (string, bool)
	ExternalCachePut func(text, to, translated string)

	LayoutDetector LayoutDetector

	OpenAI OpenAIConfig

	Progress func(Progress)
}

type Result struct {
	Engine        EngineKind `json:"engine"`
	UsedDocLayout bool       `json:"usedDocLayout,omitempty"`
	MonoPath      string     `json:"monoPath,omitempty"`
	DualPath      string     `json:"dualPath,omitempty"`
	PagesTotal    int        `json:"pagesTotal"`
	PagesDone     int        `json:"pagesDone"`
	BlocksDone    int        `json:"blocksDone,omitempty"`
	BlocksFailed  int        `json:"blocksFailed,omitempty"`
}

func NormalizeEngine(s string) EngineKind {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "go", "builtin", "native":
		return EngineGo
	case "babeldoc", "pdf2zh":
		return EngineBabelDOC
	default:
		return EngineAuto
	}
}

func NormalizeOutputMode(s string) OutputMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "mono":
		return OutputMono
	case "both":
		return OutputBoth
	default:
		return OutputDual
	}
}

func NormalizeDualLayout(s string) DualLayout {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "alternating", "interleaved", "alternate":
		return DualAlternating
	default:
		return DualSideBySide
	}
}

func ParsePageSpec(spec string, totalPages int) ([]int, error) {
	if totalPages <= 0 {
		return nil, nil
	}
	spec = strings.TrimSpace(spec)
	if spec == "" {
		out := make([]int, totalPages)
		for i := range out {
			out[i] = i
		}
		return out, nil
	}
	seen := make(map[int]bool, totalPages)
	parts := strings.Split(spec, ",")
	for _, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			loStr, hiStr, _ := strings.Cut(part, "-")
			loStr = strings.TrimSpace(loStr)
			hiStr = strings.TrimSpace(hiStr)
			lo := 1
			hi := totalPages
			if loStr != "" {
				v, err := strconv.Atoi(loStr)
				if err != nil || v < 1 {
					return nil, fmt.Errorf("pdf2zh: invalid page range %q", part)
				}
				lo = v
			}
			if hiStr != "" {
				v, err := strconv.Atoi(hiStr)
				if err != nil || v < 1 {
					return nil, fmt.Errorf("pdf2zh: invalid page range %q", part)
				}
				hi = v
			}
			if lo > hi {
				return nil, fmt.Errorf("pdf2zh: invalid page range %q", part)
			}
			if lo > totalPages {
				continue
			}
			if hi > totalPages {
				hi = totalPages
			}
			for p := lo; p <= hi; p++ {
				seen[p-1] = true
			}
			continue
		}
		v, err := strconv.Atoi(part)
		if err != nil || v < 1 {
			return nil, fmt.Errorf("pdf2zh: invalid page number %q", part)
		}
		if v <= totalPages {
			seen[v-1] = true
		}
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("pdf2zh: page spec %q matched no pages (document has %d)", spec, totalPages)
	}
	out := make([]int, 0, len(seen))
	for idx := range seen {
		out = append(out, idx)
	}
	sort.Ints(out)
	return out, nil
}

func BabelDOCLang(code string) string {
	s := strings.ToLower(strings.TrimSpace(code))
	switch s {
	case "", "auto":
		return "en"
	case "zh", "zh-cn", "zh-hans", "zh_cn":
		return "zh"
	case "zh-tw", "zh-hk", "zh-hant", "zh_tw":
		return "zh-TW"
	case "en", "en-us", "en-gb":
		return "en"
	case "ja", "ja-jp":
		return "ja"
	case "ko", "ko-kr":
		return "ko"
	case "fr", "fr-fr":
		return "fr"
	case "de", "de-de":
		return "de"
	case "es", "es-es":
		return "es"
	case "ru", "ru-ru":
		return "ru"
	case "pt", "pt-pt", "pt-br":
		return "pt"
	case "it", "it-it":
		return "it"
	default:
		if i := strings.IndexAny(s, "-_"); i > 0 {
			return s[:i]
		}
		return s
	}
}
