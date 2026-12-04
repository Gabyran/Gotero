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

	"gotero/internal/ocr"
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
	asJSON := fs.Bool("json", e.JSON, "以 JSON 输出结果")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(c)
	}
	if fs.NArg() != 1 {
		return e.usage(c)
	}
	target := fs.Arg(0)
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
		return e.failJSON(*asJSON, err)
	}
	res, code := ocrRun(e, data, list, *asJSON)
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

func ocrItem(e *env, c *command, target string, zeroBasedPages []int, out string, inPlace bool, asJSON bool) int {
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
	raw, _, err := execAction(e, "pdf.ocr", payload)
	if err != nil {
		if errors.Is(err, ops.ErrForbidden) && strings.Contains(err.Error(), "OCR is not available") {
			err = errors.New("OCR 目前只支持 macOS")
		}
		return e.failJSON(asJSON, err)
	}
	var res ocrOutput
	if err := json.Unmarshal(raw, &res); err != nil {
		return e.failJSON(asJSON, err)
	}
	return ocrReport(e, res, asJSON)
}

func ocrRun(e *env, data []byte, pages []int, asJSON bool) (ocrpdf.Result, int) {
	var res ocrpdf.Result
	doc, err := pdf.OpenBytes(data, pdf.Options{})
	if err != nil {
		return res, e.failJSON(asJSON, err)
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
		return res, e.failJSON(asJSON, errors.New("OCR 目前只支持 macOS"))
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
