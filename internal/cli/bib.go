package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"

	"gotero/internal/autobib"
	"gotero/internal/ops"
)

const exportBibUsage = "gotero export-bib --out 文件 [--collection 分类名] [--format bibtex|biblatex] [--json]"

const citeKeyUsage = "gotero citekey <条目key> [--json]"

func init() {
	c := &command{Name: "export-bib", Usage: exportBibUsage}
	c.Run = func(e *env, args []string) int { return runExportBib(e, c, args) }
	register(c)
	d := &command{Name: "citekey", Usage: citeKeyUsage}
	d.Run = func(e *env, args []string) int { return runCiteKey(e, d, args) }
	register(d)
}

type exportBibResult struct {
	Path    string `json:"path"`
	Count   int    `json:"count"`
	Changed bool   `json:"changed"`
}

type citeKeyResult struct {
	Key         string `json:"key"`
	CitationKey string `json:"citationKey"`
}

func runExportBib(e *env, c *command, args []string) int {
	fs := flag.NewFlagSet("export-bib", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	out := fs.String("out", "", "输出 .bib 文件路径")
	collName := fs.String("collection", "", "只导出该分类")
	format := fs.String("format", autobib.FormatBibTeX, "bibtex 或 biblatex")
	asJSON := fs.Bool("json", e.JSON, "以 JSON 输出")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return 2
	}
	if *out == "" || fs.NArg() > 0 {
		return e.usage(c)
	}
	if *format != autobib.FormatBibTeX && *format != autobib.FormatBibLaTeX {
		return e.usage(c)
	}

	raw, _, err := execAction(e, "bib.export", map[string]any{
		"out":        *out,
		"collection": *collName,
		"format":     *format,
	})
	if err != nil {
		if *collName != "" {
			if errors.Is(err, ops.ErrNotFound) {
				err = fmt.Errorf("找不到分类 %s: %w", *collName, err)
			} else if strings.Contains(err.Error(), "ambiguous collection name") {
				err = fmt.Errorf("分类名 %s 有多个，请改名区分：%w", *collName, err)
			}
		}
		return e.failJSON(*asJSON, err)
	}
	var res exportBibResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return e.failJSON(*asJSON, err)
	}
	if res.Path == "" {
		res.Path = *out
	}
	if *asJSON {
		return e.printJSON(res)
	}
	if res.Changed {
		fmt.Fprintf(e.Stdout, "已导出 %d 条到 %s\n", res.Count, res.Path)
	} else {
		fmt.Fprintf(e.Stdout, "没有变化，%d 条\n", res.Count)
	}
	return 0
}

func runCiteKey(e *env, c *command, args []string) int {
	fs := flag.NewFlagSet("citekey", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", e.JSON, "以 JSON 输出")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		return e.usage(c)
	}
	key := fs.Arg(0)
	if key == "" {
		return e.usage(c)
	}

	ck, err := bibcliCiteKey(e, key)
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	if *asJSON {
		return e.printJSON(citeKeyResult{Key: key, CitationKey: ck})
	}
	fmt.Fprintln(e.Stdout, ck)
	return 0
}

func bibcliCiteKey(e *env, key string) (string, error) {
	raw, _, err := execAction(e, "citekey.get", map[string]any{
		"key":             key,
		"assignIfMissing": false,
	})
	if err != nil {
		if errors.Is(err, ops.ErrNotFound) {
			return "", fmt.Errorf("找不到条目 %s: %w", key, err)
		}
		return "", err
	}
	var res citeKeyResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	if res.CitationKey != "" {
		return res.CitationKey, nil
	}

	if _, _, err := execAction(e, "citekey.assign", map[string]any{}); err != nil {
		return "", err
	}
	raw, _, err = execAction(e, "citekey.get", map[string]any{
		"key":             key,
		"assignIfMissing": false,
	})
	if err != nil {
		if errors.Is(err, ops.ErrNotFound) {
			return "", fmt.Errorf("找不到条目 %s: %w", key, err)
		}
		return "", err
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	return res.CitationKey, nil
}
