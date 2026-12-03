package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"

	"gotero/internal/importer"
	"gotero/internal/ocr"
	"gotero/internal/ocrpdf"
	"gotero/internal/pdf"
	"gotero/internal/pdf/pdfengine"
)

var ocrRecognize func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error)

type ocrOutput struct {
	OCRPages     int    `json:"ocrPages"`
	SkippedPages int    `json:"skippedPages"`
	Written      string `json:"written"`
}

func init() {
	c := &command{
		Name:  "ocr",
		Usage: "gotero ocr <pdf路径|条目key> [--out 路径] [--in-place] [--pages 1,3-5] [--json]",
	}
	c.Run = func(e *env, args []string) int { return runOCR(e, c, args) }
	register(c)
}

func runOCR(e *env, c *command, args []string) int {
	fs := flag.NewFlagSet("ocr", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	out := fs.String("out", "", "输出 PDF 路径")
	inPlace := fs.Bool("in-place", false, "替换原文件")
	pages := fs.String("pages", "", "只处理指定页，例如 1,3-5")
	asJSON := fs.Bool("json", false, "以 JSON 输出结果")
	if len(args) == 0 {
		return e.usage(c)
	}
	if err := fs.Parse(args[1:]); err != nil {
		return e.usage(c)
	}
	if fs.NArg() > 0 {
		return e.usage(c)
	}
	target := args[0]
	list, err := ocrParsePages(*pages)
	if err != nil {
		return e.usage(c)
	}
	if !isFileTarget(target) {
		return ocrItem(e, c, target, list, *out, *inPlace, *asJSON)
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
		return e.fail(err)
	}
	res, code := ocrRun(e, data, list)
	if code != 0 {
		return code
	}
	written := ""
	if res.Data != nil {
		if err := writeFileAtomic(dest, res.Data); err != nil {
			return e.fail(err)
		}
		written = dest
	}
	return ocrReport(e, res, written, *asJSON)
}

func ocrItem(e *env, c *command, target string, list []int, out string, inPlace bool, asJSON bool) int {
	if out != "" || inPlace {
		return e.usage(c)
	}
	st, lib, err := e.openRW()
	if err != nil {
		return e.fail(err)
	}
	defer st.Close()
	id, attKey, path, err := e.resolveAttachment(st, lib, target)
	if err != nil {
		return e.fail(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return e.fail(err)
	}
	res, code := ocrRun(e, data, list)
	if code != 0 {
		return code
	}
	written := ""
	if res.Data != nil {
		if err := writeFileAtomic(path, res.Data); err != nil {
			return e.fail(err)
		}
		written = path
		text, _, err := importer.EngineTextSource(pdfengine.Engine{})(e.Ctx, attKey, res.Data)
		if err != nil {
			return e.fail(err)
		}
		if text != "" {
			if err := st.SetItemFullText(id, text); err != nil {
				return e.fail(err)
			}
		}
	}
	return ocrReport(e, res, written, asJSON)
}

func ocrRun(e *env, data []byte, pages []int) (ocrpdf.Result, int) {
	var res ocrpdf.Result
	doc, err := pdf.OpenBytes(data, pdf.Options{})
	if err != nil {
		return res, e.fail(err)
	}
	defer doc.Close()
	res, err = ocrpdf.Run(e.Ctx, doc, ocrpdf.Options{
		Pages:     pages,
		Recognize: ocrRecognize,
		Progress: func(done, total int) {
			fmt.Fprintf(e.Stderr, "ocr %d/%d\n", done, total)
		},
	})
	if errors.Is(err, ocr.ErrUnavailable) {
		return res, e.fail(errors.New("OCR 目前只支持 macOS"))
	}
	if err != nil {
		return res, e.fail(err)
	}
	return res, 0
}

func ocrReport(e *env, res ocrpdf.Result, written string, asJSON bool) int {
	if asJSON {
		return e.printJSON(ocrOutput{
			OCRPages:     res.OCRPages,
			SkippedPages: res.SkippedPages,
			Written:      written,
		})
	}
	fmt.Fprintf(e.Stdout, "ocr=%d skipped=%d written=%s\n", res.OCRPages, res.SkippedPages, written)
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
