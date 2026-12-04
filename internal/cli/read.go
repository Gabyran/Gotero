package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"strings"

	"gotero/internal/ops"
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

type annotationView struct {
	Key           string `json:"key,omitempty"`
	Type          string `json:"type"`
	Text          string `json:"text"`
	Comment       string `json:"comment"`
	Color         string `json:"color"`
	PageLabel     string `json:"pageLabel"`
	AttachmentKey string `json:"attachmentKey"`
}

type collectionView struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	ParentKey string `json:"parentKey"`
	ItemCount int    `json:"itemCount"`
}

func runSearch(e *env, args []string) int {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	limit := fs.Int("limit", 20, "maximum number of results")
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(searchCmd)
	}
	if fs.NArg() != 1 {
		return e.usage(searchCmd)
	}
	query := fs.Arg(0)

	raw, _, err := execAction(e, "item.search", map[string]any{
		"query": query,
		"limit": *limit,
	})
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	var res struct {
		Items []ops.ItemSummary `json:"items"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return e.failJSON(*asJSON, err)
	}
	items := nonNilItems(res.Items)
	if *asJSON {
		return e.printJSON(items)
	}
	for _, it := range items {
		fmt.Fprintf(e.Stdout, "%s\t%s\t%s\t%s\n", it.Key, it.Date, strings.Join(it.Creators, ";"), it.Title)
	}
	return 0
}

func runShow(e *env, args []string) int {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(showCmd)
	}
	if fs.NArg() != 1 {
		return e.usage(showCmd)
	}
	key := fs.Arg(0)

	raw, _, err := execAction(e, "item.get", map[string]any{"key": key})
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	var item ops.ItemDetail
	if err := json.Unmarshal(raw, &item); err != nil {
		return e.failJSON(*asJSON, err)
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
	fs := flag.NewFlagSet("text", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	offset := fs.Int("offset", 0, "character offset")
	length := fs.Int("length", 20000, "number of characters")
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(textCmd)
	}
	if fs.NArg() != 1 {
		return e.usage(textCmd)
	}
	key := fs.Arg(0)

	raw, _, err := execAction(e, "item.fulltext", map[string]any{
		"key":    key,
		"offset": *offset,
		"length": *length,
	})
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	var res struct {
		Text  string `json:"text"`
		Total int    `json:"total"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return e.failJSON(*asJSON, err)
	}
	if *asJSON {
		return e.printJSON(res)
	}
	fmt.Fprint(e.Stdout, res.Text)
	if !strings.HasSuffix(res.Text, "\n") {
		fmt.Fprintln(e.Stdout)
	}
	return 0
}

func runAnnotations(e *env, args []string) int {
	fs := flag.NewFlagSet("annotations", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(annotationsCmd)
	}
	if fs.NArg() != 1 {
		return e.usage(annotationsCmd)
	}
	key := fs.Arg(0)

	raw, _, err := execAction(e, "annotation.list", map[string]any{"key": key})
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	var res struct {
		Annotations []annotationView `json:"annotations"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return e.failJSON(*asJSON, err)
	}
	list := nonNilAnnotations(res.Annotations)
	if *asJSON {
		return e.printJSON(list)
	}
	for _, a := range list {
		fmt.Fprintf(e.Stdout, "%s\t%s\t%s\t%s\n", oneLine(a.PageLabel), oneLine(a.Type), oneLine(a.Text), oneLine(a.Comment))
	}
	return 0
}

func runCollections(e *env, args []string) int {
	fs := flag.NewFlagSet("collections", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	limit := fs.Int("limit", 50, "maximum number of items")
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return e.usage(collectionsCmd)
	}
	if fs.NArg() > 1 {
		return e.usage(collectionsCmd)
	}
	key := ""
	if fs.NArg() == 1 {
		key = fs.Arg(0)
	}

	if key == "" {
		raw, _, err := execAction(e, "collection.list", map[string]any{})
		if err != nil {
			return e.failJSON(*asJSON, err)
		}
		var res struct {
			Collections []collectionView `json:"collections"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return e.failJSON(*asJSON, err)
		}
		list := nonNilCollections(res.Collections)
		if *asJSON {
			return e.printJSON(list)
		}
		for _, c := range list {
			fmt.Fprintf(e.Stdout, "%s\t%d\t%s\n", c.Key, c.ItemCount, c.Name)
		}
		return 0
	}

	raw, _, err := execAction(e, "collection.items", map[string]any{
		"collectionKey": key,
		"limit":         *limit,
	})
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	var res struct {
		Items []ops.ItemSummary `json:"items"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return e.failJSON(*asJSON, err)
	}
	items := nonNilItems(res.Items)
	if *asJSON {
		return e.printJSON(items)
	}
	for _, it := range items {
		fmt.Fprintf(e.Stdout, "%s\t%s\t%s\t%s\n", it.Key, it.Date, strings.Join(it.Creators, ";"), it.Title)
	}
	return 0
}

func oneLine(s string) string {
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

func nonNilItems(items []ops.ItemSummary) []ops.ItemSummary {
	if items == nil {
		return []ops.ItemSummary{}
	}
	return items
}

func nonNilAnnotations(list []annotationView) []annotationView {
	if list == nil {
		return []annotationView{}
	}
	return list
}

func nonNilCollections(list []collectionView) []collectionView {
	if list == nil {
		return []collectionView{}
	}
	return list
}
