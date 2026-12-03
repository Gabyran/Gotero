package cli

import (
	"flag"
	"fmt"

	"gotero/internal/mcpserver"
	"gotero/internal/mdexport"
	"gotero/internal/reader"
)

const exportMDUsage = "gotero export-md <条目key> --dir 目录 [--json]"

func init() {
	register(&command{Name: "export-md", Usage: exportMDUsage, Run: runExportMD})
}

type exportMDResult struct {
	Path        string `json:"path"`
	Annotations int    `json:"annotations"`
}

func runExportMD(e *env, args []string) int {
	c := &command{Name: "export-md", Usage: exportMDUsage}
	if len(args) == 0 {
		return e.usage(c)
	}
	key := args[0]
	fs := flag.NewFlagSet("export-md", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	dir := fs.String("dir", "", "输出目录")
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if key == "" || *dir == "" {
		return e.usage(c)
	}

	st, lib, err := e.openRO()
	if err != nil {
		return e.fail(err)
	}
	defer st.Close()

	detail, err := mcpserver.NewStoreBackend(st, lib).GetItem(e.Ctx, key)
	if err != nil {
		return e.fail(err)
	}

	meta := mdexport.Meta{
		Title:    detail.Title,
		Creators: detail.Creators,
		Year:     yearFromDate(detail.Date),
		DOI:      detail.Fields["DOI"],
		URL:      detail.Fields["url"],
		ItemKey:  detail.Key,
		Tags:     detail.Tags,
	}

	var anns []reader.Annotation
	for _, att := range detail.Attachments {
		if att.ContentType != "application/pdf" {
			continue
		}
		list, err := st.Annotations(e.Ctx, att.Key)
		if err != nil {
			return e.fail(err)
		}
		anns = append(anns, list...)
	}
	if len(anns) == 0 {
		fmt.Fprintln(e.Stderr, "没有批注")
		return 0
	}

	path, err := mdexport.Export(*dir, meta, anns, nil)
	if err != nil {
		return e.fail(err)
	}

	if *asJSON {
		return e.printJSON(exportMDResult{Path: path, Annotations: len(anns)})
	}
	fmt.Fprintln(e.Stdout, path)
	return 0
}

func yearFromDate(date string) string {
	for i := 0; i+4 <= len(date); i++ {
		if isYearDigits(date[i : i+4]) {
			return date[i : i+4]
		}
	}
	return ""
}

func isYearDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
