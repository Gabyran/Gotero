package pdf2zh

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// EngineKind selects which layout-preserving PDF translation engine to use.
type EngineKind string

const (
	// EngineAuto uses BabelDOC when installed/available, otherwise falls back
	// immediately to the zero-dependency built-in pure-Go engine.
	EngineAuto EngineKind = "auto"
	// EngineGo forces the built-in pure-Go layout-preserving PDF engine.
	EngineGo EngineKind = "go"
	// EngineBabelDOC forces the managed or system BabelDOC engine.
	EngineBabelDOC EngineKind = "babeldoc"
)

// OutputMode controls which PDF artifacts are generated.
type OutputMode string

const (
	OutputDual OutputMode = "dual"
	OutputMono OutputMode = "mono"
	OutputBoth OutputMode = "both"
)

// DualLayout controls how original and translated pages are combined in dual PDFs.
type DualLayout string

const (
	DualSideBySide  DualLayout = "side-by-side"
	DualAlternating DualLayout = "alternating"
)

// Translator translates a text block from source language to target language.
type Translator func(ctx context.Context, text, from, to string) (string, error)

// OpenAIConfig configures direct OpenAI-compatible chat access for BabelDOC.
// When Direct is false or BaseURL/Model are empty, Gotero spins up an ephemeral
// loopback OpenAI bridge backed by Translator.
type OpenAIConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	Direct  bool
}

// TermEntry represents one terminology override (from Gotero's termbase).
type TermEntry struct {
	Src string
	Dst string
}

// Progress reports incremental translation progress to CLI or UI callers.
type Progress struct {
	Stage   string // e.g. "detect", "parse", "translate", "write", "babeldoc"
	Done    int
	Total   int
	Message string
}

// Options configures a single layout-preserving PDF translation run.
type Options struct {
	InputPath  string
	OutputDir  string
	Engine     EngineKind
	Mode       OutputMode
	DualLayout DualLayout
	// DualTranslateFirst places the translated page before/left of the original page.
	DualTranslateFirst bool
	// Pages is an optional 1-based page specification like "1,3-5,8-". Empty means all pages.
	Pages string
	// From is the source language code ("auto", "en", "zh-CN", ...).
	From string
	// To is the target language code ("zh-CN", "en", "ja", ...).
	To string
	// Concurrency controls max parallel translation requests / QPS.
	Concurrency int
	// SkipReferences skips translating reference/bibliography sections (Go engine).
	SkipReferences bool
	// TranslateTables translates table text.
	TranslateTables bool
	// IgnoreCache bypasses persistent disk translation & layout caches.
	IgnoreCache bool
	// OCRMode passes --ocr-mode (auto|on|off) to BabelDOC when set.
	OCRMode string
	// DataDir is Gotero's data directory (used to locate managed <datadir>/pdf2zh).
	DataDir string
	// Terms provides optional glossary entries from Gotero's termbase.
	Terms []TermEntry
	// Translator is used by the pure-Go engine and by the ephemeral BabelDOC bridge.
	Translator Translator
	// ExternalCacheGet / ExternalCachePut optionally bridge translations with
	// Gotero's immersive bilingual store so paragraphs translated in either mode
	// are reused without duplicate API calls.
	ExternalCacheGet func(text, to string) (string, bool)
	ExternalCachePut func(text, to, translated string)
	// LayoutDetector optionally injects a DocLayout-YOLO detector (mainly for testing);
	// when nil, the pure-Go engine automatically loads the verified ONNX model if ready.
	LayoutDetector LayoutDetector
	// OpenAI allows BabelDOC to talk directly to an OpenAI-compatible chat endpoint.
	OpenAI OpenAIConfig
	// Progress receives optional incremental status updates.
	Progress func(Progress)
}

// Result describes the output files produced by a PDF translation run.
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

// NormalizeEngine normalizes user/pref engine strings to a valid EngineKind.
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

// NormalizeOutputMode normalizes user/pref output mode strings.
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

// NormalizeDualLayout normalizes user/pref dual layout strings.
func NormalizeDualLayout(s string) DualLayout {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "alternating", "interleaved", "alternate":
		return DualAlternating
	default:
		return DualSideBySide
	}
}

// ParsePageSpec parses a 1-based page specification like "1,3-5,8-" into sorted
// unique 0-based page indices clamped to [0, totalPages-1]. Empty spec returns all pages.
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

// BabelDOCLang converts Gotero/BCP-47 language codes to BabelDOC CLI codes.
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
