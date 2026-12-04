package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"gotero/internal/app"
	"gotero/internal/cli"
	"gotero/internal/datadir"
	"gotero/internal/importer"
	"gotero/internal/ocr"
	"gotero/internal/ocr/onnx"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

func nativePDFEngine() pdfapi.Engine { return pdfengine.Engine{} }

func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

func dataDir() string {
	return datadir.Resolve()
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == ocr.WorkerArg {
		if len(os.Args) > 2 && os.Args[2] == onnx.WorkerEngineFlag {
			onnx.RunWorkerMain()
			return
		}
		ocr.RunWorkerMain()
		return
	}
	onnx.Register()
	if exe, err := os.Executable(); err == nil {
		ocr.SetWorkerCommand(exe, ocr.WorkerArg)
		onnx.SetWorkerCommand(exe, ocr.WorkerArg)
	}
	if err := datadir.ApplyPending(); err != nil {
		fmt.Fprintln(os.Stderr, "data dir:", err)
	}
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := runMigrate(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "migrate:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "backfill" {
		fs := flag.NewFlagSet("backfill", flag.ExitOnError)
		db := fs.String("db", filepath.Join(dataDir(), "gotero.db"), "gotero database")
		limit := fs.Int("limit", 0, "how many attachments to fill")
		apply := fs.Bool("apply", false, "write the text into the index")
		fs.Parse(os.Args[2:])
		st, err := store.Open(*db)
		if err != nil {
			fmt.Fprintln(os.Stderr, "backfill:", err)
			os.Exit(1)
		}
		defer st.Close()
		src := importer.EngineFileTextSource(nativePDFEngine())
		res, err := importer.BackfillText(context.Background(), st, src, importer.BackfillOptions{Limit: *limit, Apply: *apply})
		if err != nil {
			fmt.Fprintln(os.Stderr, "backfill:", err)
			os.Exit(1)
		}
		fmt.Printf("candidates=%d filled=%d no_text=%d failed=%d missing=%d chars=%d pages=%d took=%s\n",
			res.Candidates, res.Filled, res.NoText, res.Failed, res.Missing, res.Chars, res.Pages, res.Duration)
		for _, kind := range []string{"pdf", "epub", "html", "text", "docx"} {
			s, ok := res.ByType[kind]
			if !ok {
				continue
			}
			fmt.Printf("%s: filled=%d no_text=%d failed=%d missing=%d chars=%d pages=%d\n",
				kind, s.Filled, s.NoText, s.Failed, s.Missing, s.Chars, s.Pages)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "fulltext" {
		fs := flag.NewFlagSet("fulltext", flag.ExitOnError)
		src := fs.String("src", filepath.Join(home(), "Zotero"), "zotero data directory")
		db := fs.String("db", filepath.Join(dataDir(), "gotero.db"), "gotero database")
		query := fs.String("q", "文学", "query to time")
		n := fs.Int("n", 100, "queries to time")
		fs.Parse(os.Args[2:])
		res, p50, p99, hits, err := importer.FullTextReport(*db, *src, *query, *n)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fulltext:", err)
			os.Exit(1)
		}
		fmt.Printf("zotero_indexed=%d imported=%d skipped=%d missing=%d chars=%d took=%s\n",
			res.ZoteroIndexed, res.Imported, res.Skipped, res.Missing, res.Chars, res.Duration)
		fmt.Printf("search q=%q hits=%d p50=%s p99=%s n=%d\n", *query, hits, p50, p99, *n)
		return
	}
	if handled, code := cli.Run(os.Args[1:], dataDir()); handled {
		os.Exit(code)
	}
	dir := dataDir()
	if _, err := prepareLibrary(dir); err != nil {
		fmt.Fprintln(os.Stderr, "library:", err)
		os.Exit(1)
	}
	app.Run(dir)
}
