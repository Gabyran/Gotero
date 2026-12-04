package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
)

type outlineJSONItem struct {
	Title string `json:"title"`
	Page  int    `json:"page"`
	Depth int    `json:"depth"`
}

type outlineTOCJSON struct {
	Offset int               `json:"offset"`
	Items  []outlineJSONItem `json:"items"`
}

type outlineWrittenJSON struct {
	Written string `json:"written"`
}

var outlineCommand *command

func init() {
	outlineCommand = &command{
		Name:  "outline",
		Usage: "gotero outline <show|detect|toc|apply> <pdf路径|条目key> [选项]",
		Run:   runOutline,
	}
	register(outlineCommand)
}

func runOutline(e *env, args []string) int {
	if len(args) < 2 {
		return e.usage(outlineCommand)
	}
	action, target := args[0], args[1]
	switch action {
	case "show", "detect", "toc", "apply":
	default:
		return e.usage(outlineCommand)
	}
	fs := flag.NewFlagSet("outline", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	jsonOut := fs.Bool("json", e.JSON, "输出 JSON")
	var linesPath string
	var offset int
	var fromPath, outPath string
	var inPlace bool
	switch action {
	case "toc":
		fs.StringVar(&linesPath, "lines", "", "目录文字文件")
		fs.IntVar(&offset, "offset", 0, "页码偏移")
	case "apply":
		fs.StringVar(&fromPath, "from", "", "目录 JSON 文件")
		fs.StringVar(&outPath, "out", "", "输出 PDF 路径")
		fs.BoolVar(&inPlace, "in-place", false, "原地写入 PDF")
	}
	if err := parseFlagsPermissive(fs, args[2:]); err != nil {
		return e.usage(outlineCommand)
	}
	if fs.NArg() > 0 {
		return e.usage(outlineCommand)
	}
	fileMode := isFileTarget(target)
	switch action {
	case "show":
		return outlineShow(e, target, fileMode, *jsonOut)
	case "detect":
		return outlineDetect(e, target, fileMode, *jsonOut)
	case "toc":
		if linesPath == "" {
			return e.usage(outlineCommand)
		}
		var offsetPtr *int
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "offset" {
				v := offset
				offsetPtr = &v
			}
		})
		return outlineTOC(e, target, fileMode, linesPath, offsetPtr, *jsonOut)
	default:
		if fromPath == "" {
			return e.usage(outlineCommand)
		}
		if fileMode {
			if (outPath == "") == !inPlace {
				return e.usage(outlineCommand)
			}
		} else if outPath != "" || inPlace {
			return e.usage(outlineCommand)
		}
		return outlineApply(e, target, fileMode, fromPath, outPath, inPlace, *jsonOut)
	}
}

func outlineOpen(e *env, path string) (pdfapi.Document, pdfapi.OutlineEditor, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	doc, err := pdfengine.Engine{}.Open(e.Ctx, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, err
	}
	ed, ok := doc.(pdfapi.OutlineEditor)
	if !ok {
		doc.Close()
		return nil, nil, errors.New("PDF 引擎不支持目录编辑")
	}
	return doc, ed, nil
}

func outlineShow(e *env, target string, fileMode, jsonOut bool) int {
	if !fileMode {
		raw, _, err := execAction(e, "pdf.outline.show", map[string]any{"key": target})
		if err != nil {
			return e.failJSON(jsonOut, err)
		}
		var res struct {
			Items []outlineJSONItem `json:"items"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return e.failJSON(jsonOut, err)
		}
		if res.Items == nil {
			res.Items = []outlineJSONItem{}
		}
		if jsonOut {
			return e.printJSON(res.Items)
		}
		outlineWriteItems(e, res.Items)
		return 0
	}

	doc, _, err := outlineOpen(e, target)
	if err != nil {
		return e.failJSON(jsonOut, err)
	}
	defer doc.Close()
	items, err := doc.Outline(e.Ctx)
	if err != nil {
		return e.failJSON(jsonOut, err)
	}
	js := outlineJSONItems(items)
	if jsonOut {
		return e.printJSON(js)
	}
	outlineWriteItems(e, js)
	return 0
}

func outlineDetect(e *env, target string, fileMode, jsonOut bool) int {
	if !fileMode {
		raw, _, err := execAction(e, "pdf.outline.detect", map[string]any{"key": target})
		if err != nil {
			return e.failJSON(jsonOut, err)
		}
		var res struct {
			Items []outlineJSONItem `json:"items"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return e.failJSON(jsonOut, err)
		}
		if res.Items == nil {
			res.Items = []outlineJSONItem{}
		}
		if jsonOut {
			return e.printJSON(res.Items)
		}
		outlineWriteItems(e, res.Items)
		return 0
	}

	doc, ed, err := outlineOpen(e, target)
	if err != nil {
		return e.failJSON(jsonOut, err)
	}
	defer doc.Close()
	items, err := ed.DetectOutline(e.Ctx)
	if err != nil {
		return e.failJSON(jsonOut, err)
	}
	js := outlineJSONItems(items)
	if jsonOut {
		return e.printJSON(js)
	}
	outlineWriteItems(e, js)
	return 0
}

func outlineTOC(e *env, target string, fileMode bool, linesPath string, offset *int, jsonOut bool) int {
	data, err := os.ReadFile(linesPath)
	if err != nil {
		return e.failJSON(jsonOut, err)
	}
	text := strings.TrimRight(string(data), "\r\n")
	var lines []string
	if text != "" {
		lines = strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	}

	if !fileMode {
		payload := map[string]any{
			"key":   target,
			"lines": lines,
		}
		if offset != nil {
			payload["offset"] = *offset
		}
		raw, _, err := execAction(e, "pdf.outline.toc", payload)
		if err != nil {
			return e.failJSON(jsonOut, err)
		}
		var res outlineTOCJSON
		if err := json.Unmarshal(raw, &res); err != nil {
			return e.failJSON(jsonOut, err)
		}
		if res.Items == nil {
			res.Items = []outlineJSONItem{}
		}
		if jsonOut {
			return e.printJSON(res)
		}
		fmt.Fprintf(e.Stdout, "offset=%d\n", res.Offset)
		outlineWriteItems(e, res.Items)
		return 0
	}

	doc, ed, err := outlineOpen(e, target)
	if err != nil {
		return e.failJSON(jsonOut, err)
	}
	defer doc.Close()
	items, off, err := ed.OutlineFromTOC(e.Ctx, lines, offset)
	if err != nil {
		return e.failJSON(jsonOut, err)
	}
	js := outlineJSONItems(items)
	if jsonOut {
		return e.printJSON(outlineTOCJSON{Offset: off, Items: js})
	}
	fmt.Fprintf(e.Stdout, "offset=%d\n", off)
	outlineWriteItems(e, js)
	return 0
}

func outlineApply(e *env, target string, fileMode bool, fromPath, outPath string, inPlace, jsonOut bool) int {
	data, err := os.ReadFile(fromPath)
	if err != nil {
		return e.failJSON(jsonOut, err)
	}
	var input []outlineJSONItem
	if err := json.Unmarshal(data, &input); err != nil {
		return e.failJSON(jsonOut, err)
	}
	for i, it := range input {
		if it.Page < 1 {
			return e.failJSON(jsonOut, fmt.Errorf("第 %d 条目录的 page 必须 >= 1", i+1))
		}
	}

	if !fileMode {
		raw, _, err := execAction(e, "pdf.outline.apply", map[string]any{
			"key":   target,
			"items": input,
		})
		if err != nil {
			return e.failJSON(jsonOut, err)
		}
		var res outlineWrittenJSON
		if err := json.Unmarshal(raw, &res); err != nil {
			return e.failJSON(jsonOut, err)
		}
		if jsonOut {
			return e.printJSON(res)
		}
		fmt.Fprintf(e.Stdout, "written=%s\n", res.Written)
		return 0
	}

	items := make([]pdfapi.OutlineItem, 0, len(input))
	for _, it := range input {
		items = append(items, pdfapi.OutlineItem{Title: it.Title, Page: it.Page - 1, Depth: it.Depth})
	}
	dest := outPath
	if inPlace {
		dest = target
	}
	doc, ed, err := outlineOpen(e, target)
	if err != nil {
		return e.failJSON(jsonOut, err)
	}
	out, werr := ed.WriteOutline(e.Ctx, items)
	cerr := doc.Close()
	if werr != nil {
		return e.failJSON(jsonOut, werr)
	}
	if cerr != nil {
		return e.failJSON(jsonOut, cerr)
	}
	if err := writeFileAtomic(dest, out); err != nil {
		return e.failJSON(jsonOut, err)
	}
	if jsonOut {
		return e.printJSON(outlineWrittenJSON{Written: dest})
	}
	fmt.Fprintf(e.Stdout, "written=%s\n", dest)
	return 0
}

func outlineJSONItems(items []pdfapi.OutlineItem) []outlineJSONItem {
	out := make([]outlineJSONItem, 0, len(items))
	for _, it := range items {
		out = append(out, outlineJSONItem{Title: it.Title, Page: it.Page + 1, Depth: it.Depth})
	}
	return out
}

func outlineWriteItems(e *env, items []outlineJSONItem) {
	for _, it := range items {
		fmt.Fprintf(e.Stdout, "%s%s\t%d\n", strings.Repeat("  ", it.Depth), it.Title, it.Page)
	}
}
