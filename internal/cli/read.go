package cli

import (
	"flag"
	"fmt"
	"strings"

	"gotero/internal/mcpserver"
)

var (
	searchCmd      *command
	showCmd        *command
	textCmd        *command
	annotationsCmd *command
	collectionsCmd *command
)

func init() {
	searchCmd = &command{Name: "search", Usage: "gotero search <关键词> [--limit 20] [--json]", Run: runSearch}
	showCmd = &command{Name: "show", Usage: "gotero show <key> [--json]", Run: runShow}
	textCmd = &command{Name: "text", Usage: "gotero text <key> [--offset 0] [--length 20000] [--json]", Run: runText}
	annotationsCmd = &command{Name: "annotations", Usage: "gotero annotations <key> [--json]", Run: runAnnotations}
	collectionsCmd = &command{Name: "collections", Usage: "gotero collections [key] [--limit 50] [--json]", Run: runCollections}
	register(searchCmd)
	register(showCmd)
	register(textCmd)
	register(annotationsCmd)
	register(collectionsCmd)
}

func runSearch(e *env, args []string) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return e.usage(searchCmd)
	}
	query := args[0]
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	limit := fs.Int("limit", 20, "maximum number of results")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return e.usage(searchCmd)
	}
	st, lib, err := e.openRO()
	if err != nil {
		return e.fail(err)
	}
	defer st.Close()
	items, err := mcpserver.NewStoreBackend(st, lib).SearchItems(e.Ctx, query, *limit)
	if err != nil {
		return e.fail(err)
	}
	if *asJSON {
		return e.printJSON(nonNilItems(items))
	}
	for _, it := range items {
		fmt.Fprintf(e.Stdout, "%s\t%s\t%s\t%s\n", it.Key, it.Date, strings.Join(it.Creators, ";"), it.Title)
	}
	return 0
}

func runShow(e *env, args []string) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return e.usage(showCmd)
	}
	key := args[0]
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return e.usage(showCmd)
	}
	st, lib, err := e.openRO()
	if err != nil {
		return e.fail(err)
	}
	defer st.Close()
	item, err := mcpserver.NewStoreBackend(st, lib).GetItem(e.Ctx, key)
	if err != nil {
		return e.fail(err)
	}
	if *asJSON {
		return e.printJSON(item)
	}
	fmt.Fprintln(e.Stdout, item.Title)
	fmt.Fprintf(e.Stdout, "key: %s\n", item.Key)
	fmt.Fprintf(e.Stdout, "type: %s\n", item.ItemType)
	fmt.Fprintf(e.Stdout, "date: %s\n", item.Date)
	fmt.Fprintf(e.Stdout, "creators: %s\n", strings.Join(item.Creators, "; "))
	fmt.Fprintf(e.Stdout, "tags: %s\n", strings.Join(item.Tags, ", "))
	fmt.Fprintf(e.Stdout, "collections: %s\n", strings.Join(item.Collections, ", "))
	for _, att := range item.Attachments {
		fmt.Fprintf(e.Stdout, "%s\t%s\t%s\n", att.Key, att.ContentType, att.Title)
	}
	if item.Abstract != "" {
		fmt.Fprintln(e.Stdout)
		fmt.Fprintln(e.Stdout, item.Abstract)
	}
	return 0
}

func runText(e *env, args []string) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return e.usage(textCmd)
	}
	key := args[0]
	fs := flag.NewFlagSet("text", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	offset := fs.Int("offset", 0, "character offset")
	length := fs.Int("length", 20000, "number of characters")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return e.usage(textCmd)
	}
	st, lib, err := e.openRO()
	if err != nil {
		return e.fail(err)
	}
	defer st.Close()
	text, total, err := mcpserver.NewStoreBackend(st, lib).ItemFulltext(e.Ctx, key, *offset, *length)
	if err != nil {
		return e.fail(err)
	}
	if *asJSON {
		return e.printJSON(struct {
			Text  string `json:"text"`
			Total int    `json:"total"`
		}{Text: text, Total: total})
	}
	fmt.Fprint(e.Stdout, text)
	if !strings.HasSuffix(text, "\n") {
		fmt.Fprintln(e.Stdout)
	}
	return 0
}

func runAnnotations(e *env, args []string) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return e.usage(annotationsCmd)
	}
	key := args[0]
	fs := flag.NewFlagSet("annotations", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return e.usage(annotationsCmd)
	}
	st, lib, err := e.openRO()
	if err != nil {
		return e.fail(err)
	}
	defer st.Close()
	list, err := mcpserver.NewStoreBackend(st, lib).ItemAnnotations(e.Ctx, key)
	if err != nil {
		return e.fail(err)
	}
	if *asJSON {
		return e.printJSON(nonNilAnnotations(list))
	}
	for _, a := range list {
		fmt.Fprintf(e.Stdout, "%s\t%s\t%s\t%s\n", oneLine(a.PageLabel), oneLine(a.Type), oneLine(a.Text), oneLine(a.Comment))
	}
	return 0
}

func runCollections(e *env, args []string) int {
	key := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		key = args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet("collections", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	limit := fs.Int("limit", 50, "maximum number of items")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return e.usage(collectionsCmd)
	}
	st, lib, err := e.openRO()
	if err != nil {
		return e.fail(err)
	}
	defer st.Close()
	backend := mcpserver.NewStoreBackend(st, lib)
	if key == "" {
		list, err := backend.ListCollections(e.Ctx)
		if err != nil {
			return e.fail(err)
		}
		if *asJSON {
			return e.printJSON(nonNilCollections(list))
		}
		for _, c := range list {
			fmt.Fprintf(e.Stdout, "%s\t%d\t%s\n", c.Key, c.ItemCount, c.Name)
		}
		return 0
	}
	items, err := backend.CollectionItems(e.Ctx, key, *limit)
	if err != nil {
		return e.fail(err)
	}
	if *asJSON {
		return e.printJSON(nonNilItems(items))
	}
	for _, it := range items {
		fmt.Fprintf(e.Stdout, "%s\t%s\t%s\t%s\n", it.Key, it.Date, strings.Join(it.Creators, ";"), it.Title)
	}
	return 0
}

func oneLine(s string) string {
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

func nonNilItems(items []mcpserver.ItemSummary) []mcpserver.ItemSummary {
	if items == nil {
		return []mcpserver.ItemSummary{}
	}
	return items
}

func nonNilAnnotations(list []mcpserver.Annotation) []mcpserver.Annotation {
	if list == nil {
		return []mcpserver.Annotation{}
	}
	return list
}

func nonNilCollections(list []mcpserver.Collection) []mcpserver.Collection {
	if list == nil {
		return []mcpserver.Collection{}
	}
	return list
}
