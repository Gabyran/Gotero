package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gotero/internal/importer"
	"gotero/internal/mcpserver"
	"gotero/internal/ops"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/store"
)

var (
	actionsCmd  *command
	schemaCmd   *command
	execCmd     *command
	mcpCmd      *command
	statsCmd    *command
	versionCmd  *command
	migrateCmd  *command
	backfillCmd *command
	fulltextCmd *command
)

func init() {
	actionsCmd = &command{
		Name:  "actions",
		Usage: "gotero actions [--access read|write|destructive] [--json]",
		Run:   runActions,
	}
	schemaCmd = &command{
		Name:  "schema",
		Usage: "gotero schema [action] [--json]",
		Run:   runSchema,
	}
	execCmd = &command{
		Name:  "exec",
		Usage: "gotero exec <action> [--input '<json>' | --input-file <path>] [--json]",
		Run:   runExec,
	}
	mcpCmd = &command{
		Name:  "mcp",
		Usage: "gotero mcp [--mode read|readwrite]",
		Run:   runMCP,
	}
	statsCmd = &command{
		Name:  "stats",
		Usage: "gotero stats [--json]",
		Run:   runStats,
	}
	versionCmd = &command{
		Name:  "version",
		Usage: "gotero version [--json]",
		Run:   runVersion,
	}
	migrateCmd = &command{
		Name:  "migrate",
		Usage: "gotero migrate [--src Zotero目录] [--dst 数据目录] [--nofiles] [--fulltext=true|false]",
		Run:   runMigrateCmd,
	}
	backfillCmd = &command{
		Name:  "backfill",
		Usage: "gotero backfill [--db 数据库] [--limit N] [--apply]",
		Run:   runBackfillCmd,
	}
	fulltextCmd = &command{
		Name:  "fulltext",
		Usage: "gotero fulltext [--src Zotero目录] [--db 数据库] [--q 查询] [--n 次数]",
		Run:   runFulltextCmd,
	}

	register(actionsCmd)
	register(schemaCmd)
	register(execCmd)
	register(mcpCmd)
	register(statsCmd)
	register(versionCmd)
	register(migrateCmd)
	register(backfillCmd)
	register(fulltextCmd)
}

func runActions(e *env, args []string) int {
	fs := flag.NewFlagSet("actions", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	accessFilter := fs.String("access", "", "filter by access level: read, write, destructive")
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(actionsCmd)
	}
	if fs.NArg() > 0 {
		return e.usage(actionsCmd)
	}
	filter := strings.TrimSpace(*accessFilter)
	switch filter {
	case "", string(ops.AccessRead), string(ops.AccessWrite), string(ops.AccessDestructive):
	default:
		return e.usage(actionsCmd)
	}

	specs := e.opsRegistry().Specs()
	out := make([]ops.ActionSpec, 0, len(specs))
	for _, s := range specs {
		if filter != "" && string(s.Access) != filter {
			continue
		}
		out = append(out, s)
	}
	if *asJSON {
		return e.printJSON(out)
	}
	for _, s := range out {
		fmt.Fprintf(e.Stdout, "%s\t%s\t%s\t%s\n", s.Name, s.MCPName, s.Access, s.Description)
	}
	return 0
}

func runSchema(e *env, args []string) int {
	fs := flag.NewFlagSet("schema", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(schemaCmd)
	}
	if fs.NArg() > 1 {
		return e.usage(schemaCmd)
	}
	reg := e.opsRegistry()
	if fs.NArg() == 0 {
		return e.printJSON(reg.Specs())
	}
	name := strings.TrimSpace(fs.Arg(0))
	act, ok := reg.Get(name)
	if !ok {
		return e.failJSON(*asJSON, fmt.Errorf("%w: unknown action %q", ops.ErrNotFound, name))
	}
	return e.printJSON(act.Spec())
}

func runExec(e *env, args []string) int {
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	inputStr := fs.String("input", "", "JSON arguments or '-' for stdin")
	inputFile := fs.String("input-file", "", "path to JSON arguments file or '-' for stdin")
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(execCmd)
	}
	if fs.NArg() != 1 {
		return e.usage(execCmd)
	}
	if *inputStr != "" && *inputFile != "" {
		return e.usage(execCmd)
	}
	actionName := strings.TrimSpace(fs.Arg(0))
	act, ok := e.opsRegistry().Get(actionName)
	if !ok {
		return e.failJSON(*asJSON, fmt.Errorf("%w: unknown action %q", ops.ErrNotFound, actionName))
	}
	rawInput, err := readJSONInput(e, *inputStr, *inputFile)
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	raw, _, err := execAction(e, act.Name, rawInput)
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	return e.printRawJSON(raw)
}

func runMCP(e *env, args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	mode := fs.String("mode", "readwrite", "permission mode: read or readwrite")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(mcpCmd)
	}
	if fs.NArg() > 0 {
		return e.usage(mcpCmd)
	}
	var policy mcpserver.AccessPolicy
	switch strings.TrimSpace(*mode) {
	case "read":
		policy = mcpserver.ReadOnlyPolicy()
	case "readwrite":
		policy = mcpserver.ReadWritePolicy()
	default:
		return e.usage(mcpCmd)
	}

	reg := e.opsRegistry()
	exec := func(ctx context.Context, action string, rawArgs json.RawMessage) (any, error) {
		callEnv := *e
		callEnv.Ctx = ctx
		raw, _, err := execAction(&callEnv, action, rawArgs)
		if err != nil {
			return nil, err
		}
		return raw, nil
	}
	if err := mcpserver.ServeStdio(e.Ctx, e.Stdin, e.Stdout, reg, exec, policy); err != nil {
		return e.fail(err)
	}
	return 0
}

func runStats(e *env, args []string) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(statsCmd)
	}
	if fs.NArg() > 0 {
		return e.usage(statsCmd)
	}
	raw, _, err := execAction(e, "library.stats", map[string]any{})
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	if *asJSON {
		return e.printRawJSON(raw)
	}
	var st struct {
		Items       int `json:"items"`
		Notes       int `json:"notes"`
		Annotations int `json:"annotations"`
		Attachments int `json:"attachments"`
		All         int `json:"all"`
		Trash       int `json:"trash"`
		Unfiled     int `json:"unfiled"`
		Collections int `json:"collections"`
		Tags        int `json:"tags"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return e.failJSON(*asJSON, err)
	}
	fmt.Fprintf(e.Stdout, "items=%d all=%d unfiled=%d trash=%d notes=%d annotations=%d attachments=%d collections=%d tags=%d\n",
		st.Items, st.All, st.Unfiled, st.Trash, st.Notes, st.Annotations, st.Attachments, st.Collections, st.Tags)
	return 0
}

func runVersion(e *env, args []string) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(versionCmd)
	}
	if fs.NArg() > 0 {
		return e.usage(versionCmd)
	}
	if *asJSON {
		return e.printJSON(map[string]string{
			"name":    "gotero",
			"version": Version,
		})
	}
	fmt.Fprintf(e.Stdout, "gotero %s\n", Version)
	return 0
}

func runMigrateCmd(e *env, args []string) int {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = "."
	}
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	src := fs.String("src", filepath.Join(homeDir, "Zotero"), "zotero data directory")
	dst := fs.String("dst", e.effectiveDataDir(), "gotero data directory")
	skip := fs.Bool("nofiles", false, "skip attachment files")
	text := fs.Bool("fulltext", true, "import PDF text from Zotero's full text cache")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	opts := importer.Options{ZoteroDir: *src, DataDir: *dst, Fresh: true, SkipFiles: *skip}
	res, err := importer.Run(opts)
	if err != nil {
		return e.fail(fmt.Errorf("migrate: %w", err))
	}
	if *text {
		ft, err := importer.ImportFullTextFrom(filepath.Join(opts.DataDir, "gotero.db"), opts.ZoteroDir)
		if err != nil {
			return e.fail(fmt.Errorf("migrate: fulltext: %w", err))
		}
		fmt.Fprintf(e.Stdout, "fulltext zotero_indexed=%d imported=%d skipped=%d missing=%d chars=%d took=%s\n",
			ft.ZoteroIndexed, ft.Imported, ft.Skipped, ft.Missing, ft.Chars, ft.Duration)
	}
	fmt.Fprintf(e.Stdout, "items=%d notes=%d annotations=%d attachments=%d collections=%d creators=%d fields=%d tags=%d relations=%d saved=%d deleted=%d cloned=%d clone_failed=%d took=%s\n",
		res.Items, res.Notes, res.Annotations, res.Attachments, res.Collections, res.Creators,
		res.Fields, res.Tags, res.Relations, res.SavedSearch, res.Deleted, res.Cloned, res.CloneFailed, res.Duration)
	return 0
}

func runBackfillCmd(e *env, args []string) int {
	fs := flag.NewFlagSet("backfill", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	db := fs.String("db", e.effectiveDB(), "gotero database")
	limit := fs.Int("limit", 0, "how many attachments to fill")
	apply := fs.Bool("apply", false, "write the text into the index")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	st, err := store.Open(*db)
	if err != nil {
		return e.fail(fmt.Errorf("backfill: %w", err))
	}
	defer st.Close()
	src := importer.EngineFileTextSource(pdfengine.Engine{})
	res, err := importer.BackfillText(e.Ctx, st, src, importer.BackfillOptions{Limit: *limit, Apply: *apply})
	if err != nil {
		return e.fail(fmt.Errorf("backfill: %w", err))
	}
	fmt.Fprintf(e.Stdout, "candidates=%d filled=%d no_text=%d failed=%d missing=%d chars=%d pages=%d took=%s\n",
		res.Candidates, res.Filled, res.NoText, res.Failed, res.Missing, res.Chars, res.Pages, res.Duration)
	for _, kind := range []string{"pdf", "epub", "html", "text", "docx"} {
		s, ok := res.ByType[kind]
		if !ok {
			continue
		}
		fmt.Fprintf(e.Stdout, "%s: filled=%d no_text=%d failed=%d missing=%d chars=%d pages=%d\n",
			kind, s.Filled, s.NoText, s.Failed, s.Missing, s.Chars, s.Pages)
	}
	return 0
}

func runFulltextCmd(e *env, args []string) int {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = "."
	}
	fs := flag.NewFlagSet("fulltext", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	src := fs.String("src", filepath.Join(homeDir, "Zotero"), "zotero data directory")
	db := fs.String("db", e.effectiveDB(), "gotero database")
	query := fs.String("q", "文学", "query to time")
	n := fs.Int("n", 100, "queries to time")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	res, p50, p99, hits, err := importer.FullTextReport(*db, *src, *query, *n)
	if err != nil {
		return e.fail(fmt.Errorf("fulltext: %w", err))
	}
	fmt.Fprintf(e.Stdout, "zotero_indexed=%d imported=%d skipped=%d missing=%d chars=%d took=%s\n",
		res.ZoteroIndexed, res.Imported, res.Skipped, res.Missing, res.Chars, res.Duration)
	fmt.Fprintf(e.Stdout, "search q=%q hits=%d p50=%s p99=%s n=%d\n", *query, hits, p50, p99, *n)
	return 0
}
