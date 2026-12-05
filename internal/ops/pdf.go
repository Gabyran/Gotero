package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"strings"

	"gotero/internal/importer"
	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
	"gotero/internal/ocrpdf"
	"gotero/internal/pdf"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

// OCRRecognize lets tests replace the system OCR engine. Nil means "use the
// platform engine"; productions callers leave it untouched.
var OCRRecognize func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error)

func init() {
	RegisterDefaults(registerPDFActions)
}

func registerPDFActions(r *Registry) {
	r.Register(Action{
		Name:        "pdf.ocr",
		MCPName:     "ocr_pdf",
		Description: "OCR a PDF (library attachment or file path) and write a text layer.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":     StringProp("item or attachment key (library mode)"),
			"path":    StringProp("PDF file path (file mode)"),
			"out":     StringProp("output path in file mode"),
			"inPlace": BoolProp("overwrite the source file in file mode"),
			"pages":   intArrayProp("1-based page numbers to OCR (default: all)"),
		}),
		Run: runPDFOCR,
	})

	r.Register(Action{
		Name:        "pdf.outline.show",
		MCPName:     "get_pdf_outline",
		Description: "Read the existing PDF outline (1-based pages).",
		Access:      AccessRead,
		InputSchema: pdfTargetSchema(),
		Run:         runPDFOutlineShow,
	})

	r.Register(Action{
		Name:        "pdf.outline.detect",
		MCPName:     "detect_pdf_outline",
		Description: "Detect a candidate outline from PDF headings (1-based pages).",
		Access:      AccessRead,
		InputSchema: pdfTargetSchema(),
		Run:         runPDFOutlineDetect,
	})

	r.Register(Action{
		Name:        "pdf.outline.toc",
		MCPName:     "parse_pdf_toc",
		Description: "Parse pasted table-of-contents lines into outline items (1-based pages).",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key":    StringProp("item or attachment key (library mode)"),
			"path":   StringProp("PDF file path (file mode)"),
			"lines":  StringArrayProp("table-of-contents lines"),
			"offset": IntProp("page offset (page = printed page + offset)"),
		}, "lines"),
		Run: runPDFOutlineTOC,
	})

	r.Register(Action{
		Name:        "pdf.outline.apply",
		MCPName:     "apply_pdf_outline",
		Description: "Write an outline into a PDF (1-based pages), rewriting the attachment in library mode.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":     StringProp("item or attachment key (library mode)"),
			"path":    StringProp("PDF file path (file mode)"),
			"out":     StringProp("output path in file mode"),
			"inPlace": BoolProp("overwrite the source file in file mode"),
			"items": ArrayOfObjectsProp("outline items", map[string]any{
				"title": StringProp("outline title"),
				"page":  IntProp("1-based page number"),
				"depth": IntProp("nesting depth (0 = top level)"),
			}, "title", "page"),
		}, "items"),
		Run: runPDFOutlineApply,
	})
}

func pdfTargetSchema() map[string]any {
	return ObjectSchema(map[string]any{
		"key":  StringProp("item or attachment key (library mode)"),
		"path": StringProp("PDF file path (file mode)"),
	})
}

func intArrayProp(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": description,
		"items":       map[string]any{"type": "integer"},
	}
}

type pdfTarget struct {
	key     string
	attKey  string
	path    string
	library bool
	lib     int
	st      *store.Store
}

// changes reports the hot-reload set for a rewritten library PDF (contract:
// PDFRewrittenKeys = the attachment that changed, ItemKeys = the requested key).
func (t *pdfTarget) changes() ChangeSet {
	return ChangeSet{PDFRewrittenKeys: []string{t.attKey}, ItemKeys: []string{t.key}}
}

// resolvePDFTarget resolves "{key}" or "{path}" into a concrete PDF file.
func resolvePDFTarget(ctx context.Context, env *Env, key, path string) (*pdfTarget, error) {
	key = strings.TrimSpace(key)
	path = strings.TrimSpace(path)
	switch {
	case key == "" && path == "":
		return nil, fmt.Errorf("%w: provide key or path", ErrInvalidInput)
	case key != "" && path != "":
		return nil, fmt.Errorf("%w: provide only one of key or path", ErrInvalidInput)
	case path != "":
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, path)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("%w: %s is a directory", ErrInvalidInput, path)
		}
		return &pdfTarget{path: path}, nil
	}
	st, lib, err := RequireStore(env)
	if err != nil {
		return nil, err
	}
	_, attKey, file, err := ResolveAttachment(ctx, st, lib, key, true)
	if err != nil {
		return nil, err
	}
	return &pdfTarget{key: key, attKey: attKey, path: file, library: true, lib: lib, st: st}, nil
}

type outlineItemJSON struct {
	Title string `json:"title"`
	Page  int    `json:"page"`
	Depth int    `json:"depth"`
}

func toOutlineJSON(items []pdfapi.OutlineItem) []outlineItemJSON {
	out := make([]outlineItemJSON, 0, len(items))
	for _, it := range items {
		out = append(out, outlineItemJSON{Title: it.Title, Page: it.Page + 1, Depth: it.Depth})
	}
	return out
}

// openOutlineEditor opens a PDF file and requires the engine to support outline editing.
func openOutlineEditor(ctx context.Context, path string) (pdfapi.Document, pdfapi.OutlineEditor, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	doc, err := pdfengine.Engine{}.Open(ctx, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, err
	}
	ed, ok := doc.(pdfapi.OutlineEditor)
	if !ok {
		doc.Close()
		return nil, nil, fmt.Errorf("%w: PDF engine does not support outline editing", ErrInvalidInput)
	}
	return doc, ed, nil
}

type pdfOCRInput struct {
	Key       string   `json:"key"`
	Path      string   `json:"path"`
	Out       string   `json:"out"`
	InPlace   bool     `json:"inPlace"`
	Pages     []int    `json:"pages"`
	Languages []string `json:"languages"`
	Engine    string   `json:"engine"`
	Fast      *bool    `json:"fast"`
	Workers   int      `json:"workers"`
}

type pdfOCROutput struct {
	OCRPages      int    `json:"ocrPages"`
	SkippedPages  int    `json:"skippedPages"`
	Written       string `json:"written"`
	AttachmentKey string `json:"attachmentKey,omitempty"`
}

func resolveOCROptions(env *Env, in pdfOCRInput) (ocrpdf.Options, error) {
	if in.Workers < 0 {
		return ocrpdf.Options{}, fmt.Errorf("%w: workers must be >= 0", ErrInvalidInput)
	}
	eng := strings.ToLower(strings.TrimSpace(in.Engine))
	if eng != "" && eng != ocr.EngineAuto && eng != ocr.EngineSystem && eng != ocr.EngineONNX {
		return ocrpdf.Options{}, fmt.Errorf("%w: unsupported OCR engine %q", ErrInvalidInput, in.Engine)
	}
	dataDir := ""
	if env != nil {
		dataDir = env.DataDir
	}
	modelDir := modelmgr.DefaultRoot(dataDir)
	if eng == "" {
		if cfg, err := modelmgr.New(modelDir).LoadConfig(); err == nil && cfg.Engine != "" {
			eng = cfg.Engine
		}
	}

	var langs []string
	if len(in.Languages) > 0 {
		langs = ocr.ParseLanguages(strings.Join(in.Languages, ","))
	} else if env != nil && env.Store != nil {
		langs = ocr.ParseLanguages(env.Store.Pref("ocr.languages", ""))
	}

	fast := false
	if in.Fast != nil {
		fast = *in.Fast
	} else if env != nil && env.Store != nil && env.Store.PrefBool("ocr.fast", true) {
		// Mirror GUI safety guard: saved fast-mode pref only activates for pure
		// Latin language selection so Chinese documents stay accurate.
		fast = len(langs) > 0 && modelmgr.RouteModelPack(langs) == modelmgr.PackPPOCRv5Latin
	}

	return ocrpdf.Options{
		Languages: langs,
		Fast:      fast,
		Workers:   in.Workers,
		Engine:    eng,
		ModelDir:  modelDir,
		Recognize: OCRRecognize,
	}, nil
}

func runPDFOCR(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	var in pdfOCRInput
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	ocrOpt, err := resolveOCROptions(env, in)
	if err != nil {
		return Result{}, err
	}
	target, err := resolvePDFTarget(ctx, env, in.Key, in.Path)
	if err != nil {
		return Result{}, err
	}
	if target.library {
		if in.Out != "" {
			return Result{}, fmt.Errorf("%w: out is not supported for library items", ErrInvalidInput)
		}
		return runPDFOCRItem(ctx, env, target, in.Pages, ocrOpt)
	}
	dest := strings.TrimSpace(in.Out)
	if in.InPlace {
		dest = target.path
	}
	if dest == "" {
		return Result{}, fmt.Errorf("%w: out or inPlace is required for file targets", ErrInvalidInput)
	}
	return runPDFOCRFile(ctx, env, target.path, dest, in.Pages, ocrOpt)
}

func runPDFOCRFile(ctx context.Context, env *Env, src, dest string, pages []int, opt ocrpdf.Options) (Result, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return Result{}, err
	}
	res, err := ocrRunPages(ctx, data, pages, opt)
	if err != nil {
		return Result{}, err
	}
	written := ""
	if res.Data != nil {
		if err := env.writeFileAtomic(dest, res.Data); err != nil {
			return Result{}, err
		}
		written = dest
	}
	return Result{
		Data: pdfOCROutput{
			OCRPages:     res.OCRPages,
			SkippedPages: res.SkippedPages,
			Written:      written,
		},
		Summary: fmt.Sprintf("ocr=%d skipped=%d written=%s", res.OCRPages, res.SkippedPages, written),
	}, nil
}

func runPDFOCRItem(ctx context.Context, env *Env, target *pdfTarget, pages []int, opt ocrpdf.Options) (Result, error) {
	data, err := os.ReadFile(target.path)
	if err != nil {
		return Result{}, err
	}
	res, err := ocrRunPages(ctx, data, pages, opt)
	if err != nil {
		return Result{}, err
	}
	out := pdfOCROutput{
		OCRPages:      res.OCRPages,
		SkippedPages:  res.SkippedPages,
		AttachmentKey: target.attKey,
	}
	var changes ChangeSet
	if res.Data != nil {
		if err := env.writeFileAtomic(target.path, res.Data); err != nil {
			return Result{}, err
		}
		out.Written = target.path
		attID, err := ResolveItemID(target.st, target.lib, target.attKey)
		if err != nil {
			return Result{}, err
		}
		text, _, err := importer.EngineTextSource(pdfengine.Engine{})(ctx, target.attKey, res.Data)
		if err != nil {
			return Result{}, err
		}
		if text != "" {
			if err := target.st.SetItemFullText(attID, text); err != nil {
				return Result{}, err
			}
		}
		changes = target.changes()
	}
	return Result{
		Data:    out,
		Changes: changes,
		Summary: fmt.Sprintf("ocr=%d skipped=%d written=%s", out.OCRPages, out.SkippedPages, out.Written),
	}, nil
}

// ocrRunPages runs the OCR pipeline, accepting optional 1-based page numbers.
func ocrRunPages(ctx context.Context, data []byte, pages []int, opt ocrpdf.Options) (ocrpdf.Result, error) {
	var res ocrpdf.Result
	doc, err := pdf.OpenBytes(data, pdf.Options{})
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	defer doc.Close()
	var zeroBased []int
	if pages != nil {
		zeroBased = make([]int, 0, len(pages))
		for _, p := range pages {
			if p < 1 {
				return res, fmt.Errorf("%w: page numbers are 1-based, got %d", ErrInvalidInput, p)
			}
			zeroBased = append(zeroBased, p-1)
		}
	}
	opt.Pages = zeroBased
	res, err = ocrpdf.Run(ctx, doc, opt)
	if errors.Is(err, ocr.ErrUnavailable) {
		return res, fmt.Errorf("%w: OCR is not available on this platform", ErrForbidden)
	}
	return res, err
}

func runPDFOutlineShow(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	var in struct {
		Key  string `json:"key"`
		Path string `json:"path"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	target, err := resolvePDFTarget(ctx, env, in.Key, in.Path)
	if err != nil {
		return Result{}, err
	}
	doc, _, err := openOutlineEditor(ctx, target.path)
	if err != nil {
		return Result{}, err
	}
	defer doc.Close()
	items, err := doc.Outline(ctx)
	if err != nil {
		return Result{}, err
	}
	return Result{Data: map[string]any{"items": toOutlineJSON(items)}}, nil
}

func runPDFOutlineDetect(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	var in struct {
		Key  string `json:"key"`
		Path string `json:"path"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	target, err := resolvePDFTarget(ctx, env, in.Key, in.Path)
	if err != nil {
		return Result{}, err
	}
	doc, ed, err := openOutlineEditor(ctx, target.path)
	if err != nil {
		return Result{}, err
	}
	defer doc.Close()
	items, err := ed.DetectOutline(ctx)
	if err != nil {
		return Result{}, err
	}
	return Result{Data: map[string]any{"items": toOutlineJSON(items)}}, nil
}

func runPDFOutlineTOC(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	var in struct {
		Key    string   `json:"key"`
		Path   string   `json:"path"`
		Lines  []string `json:"lines"`
		Offset *int     `json:"offset"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	if len(in.Lines) == 0 {
		return Result{}, fmt.Errorf("%w: lines is required", ErrInvalidInput)
	}
	target, err := resolvePDFTarget(ctx, env, in.Key, in.Path)
	if err != nil {
		return Result{}, err
	}
	doc, ed, err := openOutlineEditor(ctx, target.path)
	if err != nil {
		return Result{}, err
	}
	defer doc.Close()
	items, offset, err := ed.OutlineFromTOC(ctx, in.Lines, in.Offset)
	if err != nil {
		return Result{}, err
	}
	return Result{Data: map[string]any{"offset": offset, "items": toOutlineJSON(items)}}, nil
}

func runPDFOutlineApply(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	var in struct {
		Key     string            `json:"key"`
		Path    string            `json:"path"`
		Out     string            `json:"out"`
		InPlace bool              `json:"inPlace"`
		Items   []outlineItemJSON `json:"items"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	if len(in.Items) == 0 {
		return Result{}, fmt.Errorf("%w: items is required", ErrInvalidInput)
	}
	items := make([]pdfapi.OutlineItem, 0, len(in.Items))
	for i, it := range in.Items {
		if it.Page < 1 {
			return Result{}, fmt.Errorf("%w: item %d page must be >= 1", ErrInvalidInput, i+1)
		}
		if strings.TrimSpace(it.Title) == "" {
			return Result{}, fmt.Errorf("%w: item %d title is required", ErrInvalidInput, i+1)
		}
		if it.Depth < 0 {
			return Result{}, fmt.Errorf("%w: item %d depth must be >= 0", ErrInvalidInput, i+1)
		}
		items = append(items, pdfapi.OutlineItem{Title: it.Title, Page: it.Page - 1, Depth: it.Depth})
	}
	target, err := resolvePDFTarget(ctx, env, in.Key, in.Path)
	if err != nil {
		return Result{}, err
	}
	dest := target.path
	if target.library {
		if in.Out != "" || in.InPlace {
			return Result{}, fmt.Errorf("%w: out/inPlace are not supported for library items", ErrInvalidInput)
		}
	} else {
		dest = strings.TrimSpace(in.Out)
		if in.InPlace {
			dest = target.path
		}
		if dest == "" {
			return Result{}, fmt.Errorf("%w: out or inPlace is required for file targets", ErrInvalidInput)
		}
	}
	doc, ed, err := openOutlineEditor(ctx, target.path)
	if err != nil {
		return Result{}, err
	}
	out, werr := ed.WriteOutline(ctx, items)
	cerr := doc.Close()
	if werr != nil {
		return Result{}, werr
	}
	if cerr != nil {
		return Result{}, cerr
	}
	if err := env.writeFileAtomic(dest, out); err != nil {
		return Result{}, err
	}
	res := Result{
		Data:    map[string]any{"written": dest, "attachmentKey": target.attKey, "items": len(items)},
		Summary: "wrote " + dest,
	}
	if target.library {
		res.Changes = target.changes()
	}
	return res, nil
}
