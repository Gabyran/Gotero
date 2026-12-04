package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"

	"gotero/internal/i18n"
	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
	"gotero/internal/ocrpdf"
	"gotero/internal/ops"
	"gotero/internal/pdf"
)

var ocrRecognize func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error)

type ocrOutput struct {
	OCRPages     int    `json:"ocrPages"`
	SkippedPages int    `json:"skippedPages"`
	Written      string `json:"written"`
}

type ocrFlags struct {
	fastSet   bool
	fast      bool
	workers   int
	engine    string
	languages []string
}

func init() {
	c := &command{
		Name:  "ocr",
		Usage: "gotero ocr <pdf路径|条目key|model ...> [--out 路径] [--in-place] [--pages 1,3-5] [--lang auto|zh-Hans,en-US] [--engine auto|system|onnx] [--fast] [--workers N] [--json]",
	}
	c.Run = func(e *env, args []string) int { return runOCR(e, c, args) }
	register(c)
}

func runOCR(e *env, c *command, args []string) int {
	if len(args) > 0 && args[0] == "model" {
		return runOCRModel(e, c, args[1:])
	}
	fs := flag.NewFlagSet("ocr", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	out := fs.String("out", "", "输出 PDF 路径")
	inPlace := fs.Bool("in-place", false, "替换原文件")
	pages := fs.String("pages", "", "只处理指定页，例如 1,3-5")
	lang := fs.String("lang", "", "识别语言，例如 zh-Hans,en-US 或 es-ES（默认 auto 自动判断）")
	engine := fs.String("engine", "", "识别引擎：auto | system | onnx（默认跟随本地配置）")
	fast := fs.Bool("fast", false, "快速识别模式（适合纯拉丁文/英文 PDF）")
	workers := fs.Int("workers", 0, "并发识别进程/线程数（0 表示自动）")
	asJSON := fs.Bool("json", e.JSON, "以 JSON 输出结果")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(c)
	}
	if fs.NArg() != 1 || *workers < 0 {
		return e.usage(c)
	}
	eng := strings.ToLower(strings.TrimSpace(*engine))
	if eng != "" && eng != ocr.EngineAuto && eng != ocr.EngineSystem && eng != ocr.EngineONNX {
		return e.usage(c)
	}
	fastSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "fast" {
			fastSet = true
		}
	})
	target := fs.Arg(0)
	list, err := ocrParsePages(*pages)
	if err != nil {
		return e.usage(c)
	}
	opts := ocrFlags{
		fastSet:   fastSet,
		fast:      *fast,
		workers:   *workers,
		engine:    eng,
		languages: ocr.ParseLanguages(*lang),
	}
	if !isFileTarget(target) {
		return ocrItem(e, c, target, list, *out, *inPlace, *asJSON, opts)
	}
	if (*out != "") == *inPlace {
		return e.usage(c)
	}
	dest := target
	if *out != "" {
		dest = *out
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	res, code := ocrRun(e, data, list, opts, *asJSON)
	if code != 0 {
		return code
	}
	written := ""
	if res.Data != nil {
		if err := writeFileAtomic(dest, res.Data); err != nil {
			return e.failJSON(*asJSON, err)
		}
		written = dest
	}
	return ocrReport(e, ocrOutput{
		OCRPages:     res.OCRPages,
		SkippedPages: res.SkippedPages,
		Written:      written,
	}, *asJSON)
}

func ocrItem(e *env, c *command, target string, zeroBasedPages []int, out string, inPlace bool, asJSON bool, opts ocrFlags) int {
	if out != "" || inPlace {
		return e.usage(c)
	}
	payload := map[string]any{"key": target}
	if len(zeroBasedPages) > 0 {
		oneBased := make([]int, len(zeroBasedPages))
		for i, p := range zeroBasedPages {
			oneBased[i] = p + 1
		}
		payload["pages"] = oneBased
	}
	if len(opts.languages) > 0 {
		payload["languages"] = opts.languages
	}
	if opts.engine != "" {
		payload["engine"] = opts.engine
	}
	if opts.fastSet {
		payload["fast"] = opts.fast
	}
	if opts.workers > 0 {
		payload["workers"] = opts.workers
	}
	raw, _, err := execAction(e, "pdf.ocr", payload)
	if err != nil {
		if errors.Is(err, ops.ErrForbidden) && strings.Contains(err.Error(), "OCR is not available") {
			err = errors.New(i18n.T("当前环境不支持系统文字识别"))
		}
		return e.failJSON(asJSON, err)
	}
	var res ocrOutput
	if err := json.Unmarshal(raw, &res); err != nil {
		return e.failJSON(asJSON, err)
	}
	return ocrReport(e, res, asJSON)
}

func ocrRun(e *env, data []byte, pages []int, opts ocrFlags, asJSON bool) (ocrpdf.Result, int) {
	var res ocrpdf.Result
	doc, err := pdf.OpenBytes(data, pdf.Options{})
	if err != nil {
		return res, e.failJSON(asJSON, err)
	}
	defer doc.Close()

	modelDir := ocrModelDir(e)
	eng := opts.engine
	if eng == "" {
		if cfg, err := modelmgr.New(modelDir).LoadConfig(); err == nil && cfg.Engine != "" {
			eng = cfg.Engine
		}
	}

	res, err = ocrpdf.Run(e.Ctx, doc, ocrpdf.Options{
		Pages:     pages,
		Languages: opts.languages,
		Fast:      opts.fast,
		Workers:   opts.workers,
		Engine:    eng,
		ModelDir:  modelDir,
		Recognize: ocrRecognize,
		Progress: func(done, total int) {
			fmt.Fprintf(e.Stderr, "ocr %d/%d\n", done, total)
		},
	})
	if errors.Is(err, ocr.ErrUnavailable) {
		return res, e.failJSON(asJSON, errors.New(i18n.T("当前环境不支持系统文字识别")))
	}
	if err != nil {
		return res, e.failJSON(asJSON, err)
	}
	return res, 0
}

func ocrReport(e *env, out ocrOutput, asJSON bool) int {
	if asJSON {
		return e.printJSON(out)
	}
	fmt.Fprintf(e.Stdout, "ocr=%d skipped=%d written=%s\n", out.OCRPages, out.SkippedPages, out.Written)
	return 0
}

func ocrParsePages(s string) ([]int, error) {
	if s == "" {
		return nil, nil
	}
	var out []int
	for _, part := range strings.Split(s, ",") {
		if a, b, ok := strings.Cut(part, "-"); ok {
			start, err := strconv.Atoi(a)
			if err != nil {
				return nil, err
			}
			end, err := strconv.Atoi(b)
			if err != nil {
				return nil, err
			}
			if start < 1 || end < 1 || start > end {
				return nil, fmt.Errorf("invalid page range %q", part)
			}
			for i := start; i <= end; i++ {
				out = append(out, i-1)
			}
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, err
		}
		if n < 1 {
			return nil, fmt.Errorf("invalid page number %q", part)
		}
		out = append(out, n-1)
	}
	return out, nil
}
