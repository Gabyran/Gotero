package cli

import (
	"encoding/json"
	"flag"
	"fmt"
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
	fs := flag.NewFlagSet("export-md", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	dir := fs.String("dir", "", "输出目录")
	asJSON := fs.Bool("json", e.JSON, "以 JSON 输出")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return 2
	}
	if fs.NArg() != 1 || *dir == "" {
		return e.usage(c)
	}
	key := fs.Arg(0)
	if key == "" {
		return e.usage(c)
	}

	raw, _, err := execAction(e, "md.export", map[string]any{
		"key": key,
		"dir": *dir,
	})
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	var res exportMDResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return e.failJSON(*asJSON, err)
	}

	if res.Annotations == 0 {
		if *asJSON {
			return e.printJSON(exportMDResult{Path: "", Annotations: 0})
		}
		fmt.Fprintln(e.Stderr, "没有批注")
		return 0
	}

	if *asJSON {
		return e.printJSON(res)
	}
	fmt.Fprintln(e.Stdout, res.Path)
	return 0
}
