package main

import (
	"flag"
	"fmt"
	"path/filepath"

	"gotero/internal/importer"
)

func migrateOptions(args []string) (importer.Options, bool, error) {
	return migrateOptionsWithDefault(args, dataDir())
}

func migrateOptionsWithDefault(args []string, defaultDst string) (importer.Options, bool, error) {
	if defaultDst == "" {
		defaultDst = dataDir()
	}
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	src := fs.String("src", filepath.Join(home(), "Zotero"), "zotero data directory")
	dst := fs.String("dst", defaultDst, "gotero data directory")
	skip := fs.Bool("nofiles", false, "skip attachment files")
	text := fs.Bool("fulltext", true, "import PDF text from Zotero's full text cache")
	if err := fs.Parse(args); err != nil {
		return importer.Options{}, false, err
	}
	return importer.Options{ZoteroDir: *src, DataDir: *dst, Fresh: true, SkipFiles: *skip}, *text, nil
}

func runMigrate(args []string) error {
	return runMigrateWithDefault(args, dataDir())
}

func runMigrateWithDefault(args []string, defaultDst string) error {
	opts, text, err := migrateOptionsWithDefault(args, defaultDst)
	if err != nil {
		return err
	}
	res, err := importer.Run(opts)
	if err != nil {
		return err
	}
	if text {
		ft, err := importer.ImportFullTextFrom(filepath.Join(opts.DataDir, "gotero.db"), opts.ZoteroDir)
		if err != nil {
			return fmt.Errorf("fulltext: %w", err)
		}
		fmt.Printf("fulltext zotero_indexed=%d imported=%d skipped=%d missing=%d chars=%d took=%s\n",
			ft.ZoteroIndexed, ft.Imported, ft.Skipped, ft.Missing, ft.Chars, ft.Duration)
	}
	fmt.Printf("items=%d notes=%d annotations=%d attachments=%d collections=%d creators=%d fields=%d tags=%d relations=%d saved=%d deleted=%d cloned=%d clone_failed=%d took=%s\n",
		res.Items, res.Notes, res.Annotations, res.Attachments, res.Collections, res.Creators,
		res.Fields, res.Tags, res.Relations, res.SavedSearch, res.Deleted, res.Cloned, res.CloneFailed, res.Duration)
	return nil
}
