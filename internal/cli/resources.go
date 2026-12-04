package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func init() {
	register(&command{
		Name:  "item",
		Usage: "gotero item <list|search|get|fulltext|create|update|duplicate|trash|restore|erase|reindex|duplicates|merge|related> [选项]",
		Run:   runItemCmd,
	})
	register(&command{
		Name:  "collection",
		Usage: "gotero collection <list|items|create|rename|move|delete|add-items|remove-items> [选项]",
		Run:   runCollectionCmd,
	})
	register(&command{
		Name:  "tag",
		Usage: "gotero tag <list|add|remove|rename|merge|delete|delete-automatic> [选项]",
		Run:   runTagCmd,
	})
	register(&command{
		Name:  "note",
		Usage: "gotero note <list|get|create|update|backlinks> [选项]",
		Run:   runNoteCmd,
	})
	register(&command{
		Name:  "annotation",
		Usage: "gotero annotation <list|create|update|delete> [选项]",
		Run:   runAnnotationCmd,
	})
	register(&command{
		Name:  "attachment",
		Usage: "gotero attachment <add|rename> [选项]",
		Run:   runAttachmentCmd,
	})
	register(&command{
		Name:  "cite",
		Usage: "gotero cite <styles|format> [选项]",
		Run:   runCiteCmd,
	})
	register(&command{
		Name:  "matrix",
		Usage: "gotero matrix <columns|add-column|delete-column|get|set> [选项]",
		Run:   runMatrixCmd,
	})
	register(&command{
		Name:  "vocab",
		Usage: "gotero vocab <list|add|delete> [选项]",
		Run:   runVocabCmd,
	})
	register(&command{
		Name:  "term",
		Usage: "gotero term <list|add|delete> [选项]",
		Run:   runTermCmd,
	})
	register(&command{
		Name:  "prefs",
		Usage: "gotero prefs <get|set> [选项]",
		Run:   runPrefsCmd,
	})
	register(&command{
		Name:  "sync",
		Usage: "gotero sync <conflicts|resolve-conflict|run> [选项]",
		Run:   runSyncCmd,
	})
	register(&command{
		Name:  "trash",
		Usage: "gotero trash <empty> [--confirm] [--json]",
		Run:   runTrashCmd,
	})
	register(&command{
		Name:  "saved-search",
		Usage: "gotero saved-search <list|save|delete> [选项]",
		Run:   runSavedSearchCmd,
	})
	register(&command{
		Name:  "jrank",
		Usage: "gotero jrank list [--json]",
		Run:   runJRankCmd,
	})
	register(&command{
		Name:  "cited",
		Usage: "gotero cited list [--json]",
		Run:   runCitedCmd,
	})
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

type kvMap map[string]string

func (m *kvMap) String() string { return "" }
func (m *kvMap) Set(v string) error {
	k, val, ok := strings.Cut(v, "=")
	if !ok || strings.TrimSpace(k) == "" {
		return fmt.Errorf("expected key=value, got %q", v)
	}
	if *m == nil {
		*m = map[string]string{}
	}
	(*m)[strings.TrimSpace(k)] = val
	return nil
}

func runResourceAction(e *env, action string, asJSON bool, inputStr, inputFile string, overlay map[string]any) int {
	payload, err := mergeJSONInput(e, inputStr, inputFile, overlay)
	if err != nil {
		return e.failJSON(asJSON, err)
	}
	raw, _, err := execAction(e, action, payload)
	if err != nil {
		return e.failJSON(asJSON, err)
	}
	return e.printRawJSON(raw)
}

func mergeJSONInput(e *env, inputStr, inputFile string, overlay map[string]any) (json.RawMessage, error) {
	baseRaw, err := readJSONInput(e, inputStr, inputFile)
	if err != nil {
		return nil, err
	}
	base := map[string]any{}
	if len(baseRaw) > 0 && string(baseRaw) != "{}" {
		if err := json.Unmarshal(baseRaw, &base); err != nil {
			return nil, err
		}
	}
	for k, v := range overlay {
		base[k] = v
	}
	return json.Marshal(base)
}

func hasInputFlag(inputStr, inputFile string) bool {
	return strings.TrimSpace(inputStr) != "" || strings.TrimSpace(inputFile) != ""
}

// --- item ---

func runItemCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["item"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list":
		fs := flag.NewFlagSet("item list", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		scope := fs.String("scope", "", "all|unfiled|trash")
		sortBy := fs.String("sort", "", "title|date|added|modified|creator|type")
		desc := fs.Bool("desc", false, "sort descending")
		limit := fs.Int("limit", 0, "limit")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero item list [--scope all|unfiled|trash] [--sort title|date|added|modified|creator|type] [--desc] [--limit 50] [--json]")
		}
		overlay := map[string]any{}
		if *scope != "" {
			overlay["scope"] = *scope
		}
		if *sortBy != "" {
			overlay["sort"] = *sortBy
		}
		if *desc {
			overlay["desc"] = true
		}
		if *limit > 0 {
			overlay["limit"] = *limit
		}
		return runResourceAction(e, "item.list", *asJSON, *inputStr, *inputFile, overlay)

	case "search":
		fs := flag.NewFlagSet("item search", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		query := fs.String("query", "", "search query")
		limit := fs.Int("limit", 0, "limit")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero item search <query> [--limit 20] [--json]")
		}
		if *query == "" && fs.NArg() > 0 {
			*query = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero item search <query> [--limit 20] [--json]")
		}
		overlay := map[string]any{}
		if *query != "" {
			overlay["query"] = *query
		}
		if *limit > 0 {
			overlay["limit"] = *limit
		}
		if len(overlay) == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero item search <query> [--limit 20] [--json]")
		}
		return runResourceAction(e, "item.search", *asJSON, *inputStr, *inputFile, overlay)

	case "get":
		fs := flag.NewFlagSet("item get", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "item key")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero item get <key> [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero item get <key> [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if len(overlay) == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero item get <key> [--json]")
		}
		return runResourceAction(e, "item.get", *asJSON, *inputStr, *inputFile, overlay)

	case "fulltext":
		fs := flag.NewFlagSet("item fulltext", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "item or attachment key")
		offset := fs.Int("offset", 0, "character offset")
		length := fs.Int("length", 0, "character length")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero item fulltext <key> [--offset 0] [--length 20000] [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero item fulltext <key> [--offset 0] [--length 20000] [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *offset > 0 {
			overlay["offset"] = *offset
		}
		if *length > 0 {
			overlay["length"] = *length
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero item fulltext <key> [--offset 0] [--length 20000] [--json]")
		}
		return runResourceAction(e, "item.fulltext", *asJSON, *inputStr, *inputFile, overlay)

	case "create":
		fs := flag.NewFlagSet("item create", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		itemType := fs.String("type", "", "itemType (e.g. journalArticle, book)")
		itemTypeAlias := fs.String("item-type", "", "alias for --type")
		title := fs.String("title", "", "item title")
		coll := fs.String("collection", "", "collection key or name")
		var fields kvMap
		var creators, tags stringList
		fs.Var(&fields, "field", "field as key=value (repeatable)")
		fs.Var(&creators, "creator", "creator as 'Last, First' or 'Name' (repeatable)")
		fs.Var(&tags, "tag", "tag name (repeatable)")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero item create --type <itemType> [--title <title>] [--field k=v] [--creator ...] [--tag ...] [--collection <key>] [--input <json>] [--json]")
		}
		t := *itemType
		if t == "" {
			t = *itemTypeAlias
		}
		overlay := map[string]any{}
		if t != "" {
			overlay["itemType"] = t
		}
		if *title != "" {
			overlay["title"] = *title
		}
		if len(fields) > 0 {
			overlay["fields"] = map[string]string(fields)
		}
		if len(creators) > 0 {
			overlay["creators"] = []string(creators)
		}
		if len(tags) > 0 {
			overlay["tags"] = []string(tags)
		}
		if *coll != "" {
			overlay["collectionKey"] = *coll
		}
		if len(overlay) == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero item create --type <itemType> [--title <title>] [--json]")
		}
		return runResourceAction(e, "item.create", *asJSON, *inputStr, *inputFile, overlay)

	case "update":
		fs := flag.NewFlagSet("item update", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "item key")
		itemType := fs.String("type", "", "new itemType")
		itemTypeAlias := fs.String("item-type", "", "alias for --type")
		title := fs.String("title", "", "new title")
		var fields kvMap
		var creators, tags stringList
		fs.Var(&fields, "field", "field as key=value (repeatable)")
		fs.Var(&creators, "creator", "replacement creator (repeatable)")
		fs.Var(&tags, "tag", "replacement tag (repeatable)")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero item update <key> [--type <itemType>] [--title <title>] [--field k=v] [--creator ...] [--tag ...] [--input <json>] [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero item update <key> [选项]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		t := *itemType
		if t == "" {
			t = *itemTypeAlias
		}
		if t != "" {
			overlay["itemType"] = t
		}
		if *title != "" {
			if fields == nil {
				fields = kvMap{}
			}
			if _, exists := fields["title"]; !exists {
				fields["title"] = *title
			}
		}
		if len(fields) > 0 {
			overlay["fields"] = map[string]string(fields)
		}
		if len(creators) > 0 {
			overlay["creators"] = []string(creators)
		}
		if len(tags) > 0 {
			overlay["tags"] = []string(tags)
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero item update <key> [选项]")
		}
		return runResourceAction(e, "item.update", *asJSON, *inputStr, *inputFile, overlay)

	case "duplicate":
		fs := flag.NewFlagSet("item duplicate", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "item key")
		coll := fs.String("collection", "", "target collection key or name")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero item duplicate <key> [--collection <key>] [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero item duplicate <key> [--collection <key>] [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *coll != "" {
			overlay["collectionKey"] = *coll
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero item duplicate <key> [--collection <key>] [--json]")
		}
		return runResourceAction(e, "item.duplicate", *asJSON, *inputStr, *inputFile, overlay)

	case "trash":
		return runItemKeysAction(e, "item.trash", "gotero item trash <key>... [--json]", rest, false)
	case "restore":
		return runItemKeysAction(e, "item.restore", "gotero item restore <key>... [--json]", rest, false)
	case "erase":
		return runItemKeysAction(e, "item.erase", "gotero item erase <key>... --confirm [--json]", rest, true)

	case "reindex":
		fs := flag.NewFlagSet("item reindex", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "item key")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero item reindex <key> [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero item reindex <key> [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero item reindex <key> [--json]")
		}
		return runResourceAction(e, "item.reindex", *asJSON, *inputStr, *inputFile, overlay)

	case "duplicates":
		fs := flag.NewFlagSet("item duplicates", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero item duplicates [--json]")
		}
		return runResourceAction(e, "item.duplicates", *asJSON, *inputStr, *inputFile, nil)

	case "merge":
		fs := flag.NewFlagSet("item merge", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		master := fs.String("master", "", "master item key")
		var others stringList
		var fields kvMap
		fs.Var(&others, "other", "other item key to merge (repeatable)")
		fs.Var(&fields, "field", "field override as key=value (repeatable)")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero item merge <masterKey> <otherKey>... [--field k=v] [--json]")
		}
		pos := fs.Args()
		if *master == "" && len(pos) > 0 {
			*master = pos[0]
			pos = pos[1:]
		}
		if len(pos) > 0 {
			others = append(others, pos...)
		}
		overlay := map[string]any{}
		if *master != "" {
			overlay["masterKey"] = *master
		}
		if len(others) > 0 {
			overlay["otherKeys"] = []string(others)
		}
		if len(fields) > 0 {
			overlay["fields"] = map[string]string(fields)
		}
		if (*master == "" || len(others) == 0) && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero item merge <masterKey> <otherKey>... [--field k=v] [--json]")
		}
		return runResourceAction(e, "item.merge", *asJSON, *inputStr, *inputFile, overlay)

	case "related":
		return runItemRelatedCmd(e, rest)

	default:
		return e.usage(commands["item"])
	}
}

func runItemKeysAction(e *env, action, usage string, rest []string, hasConfirm bool) int {
	fs := flag.NewFlagSet(action, flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	var keys stringList
	fs.Var(&keys, "key", "item key (repeatable)")
	var confirm *bool
	if hasConfirm {
		confirm = fs.Bool("confirm", false, "confirm permanent deletion")
	}
	inputStr := fs.String("input", "", "JSON input")
	inputFile := fs.String("input-file", "", "JSON input file")
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, rest); err != nil {
		return e.usageMsg(usage)
	}
	keys = append(keys, fs.Args()...)
	overlay := map[string]any{}
	if len(keys) > 0 {
		overlay["keys"] = []string(keys)
	}
	if hasConfirm && *confirm {
		overlay["confirm"] = true
	}
	if len(keys) == 0 && !hasInputFlag(*inputStr, *inputFile) {
		return e.usageMsg(usage)
	}
	return runResourceAction(e, action, *asJSON, *inputStr, *inputFile, overlay)
}

func runItemRelatedCmd(e *env, args []string) int {
	const usage = "gotero item related <list|add|remove> <key> [relatedKey] [--json]"
	if len(args) == 0 {
		return e.usageMsg(usage)
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list":
		fs := flag.NewFlagSet("item related list", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "item key")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg(usage)
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg(usage)
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg(usage)
		}
		return runResourceAction(e, "item.related.list", *asJSON, *inputStr, *inputFile, overlay)

	case "add", "remove":
		action := "item.related." + verb
		fs := flag.NewFlagSet(action, flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "item key")
		rel := fs.String("related", "", "related item key")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg(usage)
		}
		pos := fs.Args()
		if *key == "" && len(pos) > 0 {
			*key = pos[0]
			pos = pos[1:]
		}
		if *rel == "" && len(pos) > 0 {
			*rel = pos[0]
			pos = pos[1:]
		}
		if len(pos) > 0 {
			return e.usageMsg(usage)
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *rel != "" {
			overlay["relatedKey"] = *rel
		}
		if (*key == "" || *rel == "") && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg(usage)
		}
		return runResourceAction(e, action, *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usageMsg(usage)
	}
}

// --- collection ---

func runCollectionCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["collection"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list":
		fs := flag.NewFlagSet("collection list", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero collection list [--json]")
		}
		return runResourceAction(e, "collection.list", *asJSON, *inputStr, *inputFile, nil)

	case "items":
		fs := flag.NewFlagSet("collection items", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		coll := fs.String("collection", "", "collection key or name")
		limit := fs.Int("limit", 0, "limit")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero collection items <collectionKeyOrName> [--limit 50] [--json]")
		}
		if *coll == "" && fs.NArg() == 1 {
			*coll = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero collection items <collectionKeyOrName> [--limit 50] [--json]")
		}
		overlay := map[string]any{}
		if *coll != "" {
			overlay["collectionKey"] = *coll
		}
		if *limit > 0 {
			overlay["limit"] = *limit
		}
		if *coll == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero collection items <collectionKeyOrName> [--limit 50] [--json]")
		}
		return runResourceAction(e, "collection.items", *asJSON, *inputStr, *inputFile, overlay)

	case "create":
		fs := flag.NewFlagSet("collection create", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		name := fs.String("name", "", "collection name")
		parent := fs.String("parent", "", "parent collection key or name")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero collection create <name> [--parent <keyOrName>] [--json]")
		}
		if *name == "" && fs.NArg() == 1 {
			*name = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero collection create <name> [--parent <keyOrName>] [--json]")
		}
		overlay := map[string]any{}
		if *name != "" {
			overlay["name"] = *name
		}
		if *parent != "" {
			overlay["parentKey"] = *parent
		}
		if *name == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero collection create <name> [--parent <keyOrName>] [--json]")
		}
		return runResourceAction(e, "collection.create", *asJSON, *inputStr, *inputFile, overlay)

	case "rename":
		fs := flag.NewFlagSet("collection rename", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		coll := fs.String("collection", "", "collection key or name")
		name := fs.String("name", "", "new name")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero collection rename <collectionKeyOrName> <newName> [--json]")
		}
		pos := fs.Args()
		if *coll == "" && len(pos) > 0 {
			*coll = pos[0]
			pos = pos[1:]
		}
		if *name == "" && len(pos) > 0 {
			*name = pos[0]
			pos = pos[1:]
		}
		if len(pos) > 0 {
			return e.usageMsg("gotero collection rename <collectionKeyOrName> <newName> [--json]")
		}
		overlay := map[string]any{}
		if *coll != "" {
			overlay["collectionKey"] = *coll
		}
		if *name != "" {
			overlay["name"] = *name
		}
		if (*coll == "" || *name == "") && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero collection rename <collectionKeyOrName> <newName> [--json]")
		}
		return runResourceAction(e, "collection.rename", *asJSON, *inputStr, *inputFile, overlay)

	case "move":
		fs := flag.NewFlagSet("collection move", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		coll := fs.String("collection", "", "collection key or name")
		parent := fs.String("parent", "", "new parent key or name (empty for top level)")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero collection move <collectionKeyOrName> [--parent <parentKeyOrName>] [--json]")
		}
		if *coll == "" && fs.NArg() == 1 {
			*coll = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero collection move <collectionKeyOrName> [--parent <parentKeyOrName>] [--json]")
		}
		overlay := map[string]any{}
		if *coll != "" {
			overlay["collectionKey"] = *coll
		}
		if *parent != "" {
			overlay["parentKey"] = *parent
		}
		if *coll == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero collection move <collectionKeyOrName> [--parent <parentKeyOrName>] [--json]")
		}
		return runResourceAction(e, "collection.move", *asJSON, *inputStr, *inputFile, overlay)

	case "delete":
		fs := flag.NewFlagSet("collection delete", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		coll := fs.String("collection", "", "collection key or name")
		withItems := fs.Bool("with-items", false, "also trash items in collection")
		confirm := fs.Bool("confirm", false, "confirm deletion")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero collection delete <collectionKeyOrName> [--with-items] --confirm [--json]")
		}
		if *coll == "" && fs.NArg() == 1 {
			*coll = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero collection delete <collectionKeyOrName> [--with-items] --confirm [--json]")
		}
		overlay := map[string]any{}
		if *coll != "" {
			overlay["collectionKey"] = *coll
		}
		if *withItems {
			overlay["withItems"] = true
		}
		if *confirm {
			overlay["confirm"] = true
		}
		if *coll == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero collection delete <collectionKeyOrName> [--with-items] --confirm [--json]")
		}
		return runResourceAction(e, "collection.delete", *asJSON, *inputStr, *inputFile, overlay)

	case "add-items", "remove-items":
		action := "collection.add_items"
		usage := "gotero collection add-items <collectionKeyOrName> <itemKey>... [--json]"
		if verb == "remove-items" {
			action = "collection.remove_items"
			usage = "gotero collection remove-items <collectionKeyOrName> <itemKey>... [--json]"
		}
		fs := flag.NewFlagSet(action, flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		coll := fs.String("collection", "", "collection key or name")
		var items stringList
		fs.Var(&items, "item", "item key (repeatable)")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg(usage)
		}
		pos := fs.Args()
		if *coll == "" && len(pos) > 0 {
			*coll = pos[0]
			pos = pos[1:]
		}
		items = append(items, pos...)
		overlay := map[string]any{}
		if *coll != "" {
			overlay["collectionKey"] = *coll
		}
		if len(items) > 0 {
			overlay["itemKeys"] = []string(items)
		}
		if (*coll == "" || len(items) == 0) && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg(usage)
		}
		return runResourceAction(e, action, *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["collection"])
	}
}

// --- tag ---

func runTagCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["tag"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list":
		fs := flag.NewFlagSet("tag list", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero tag list [--json]")
		}
		return runResourceAction(e, "tag.list", *asJSON, *inputStr, *inputFile, nil)

	case "add", "remove":
		action := "tag." + verb
		usage := "gotero tag " + verb + " <itemKey> <tag>... [--json]"
		fs := flag.NewFlagSet(action, flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		var itemKeys, tagNames stringList
		fs.Var(&itemKeys, "item", "item key (repeatable)")
		fs.Var(&tagNames, "tag", "tag name (repeatable)")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg(usage)
		}
		pos := fs.Args()
		if len(itemKeys) == 0 && len(pos) > 0 {
			itemKeys = append(itemKeys, pos[0])
			pos = pos[1:]
		}
		tagNames = append(tagNames, pos...)
		overlay := map[string]any{}
		if len(itemKeys) > 0 {
			overlay["itemKeys"] = []string(itemKeys)
		}
		if len(tagNames) > 0 {
			overlay["tags"] = []string(tagNames)
		}
		if (len(itemKeys) == 0 || len(tagNames) == 0) && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg(usage)
		}
		return runResourceAction(e, action, *asJSON, *inputStr, *inputFile, overlay)

	case "rename":
		fs := flag.NewFlagSet("tag rename", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		oldName := fs.String("old", "", "old tag name")
		newName := fs.String("new", "", "new tag name")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero tag rename <oldName> <newName> [--json]")
		}
		pos := fs.Args()
		if *oldName == "" && len(pos) > 0 {
			*oldName = pos[0]
			pos = pos[1:]
		}
		if *newName == "" && len(pos) > 0 {
			*newName = pos[0]
			pos = pos[1:]
		}
		if len(pos) > 0 {
			return e.usageMsg("gotero tag rename <oldName> <newName> [--json]")
		}
		overlay := map[string]any{}
		if *oldName != "" {
			overlay["oldName"] = *oldName
		}
		if *newName != "" {
			overlay["newName"] = *newName
		}
		if (*oldName == "" || *newName == "") && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero tag rename <oldName> <newName> [--json]")
		}
		return runResourceAction(e, "tag.rename", *asJSON, *inputStr, *inputFile, overlay)

	case "merge":
		fs := flag.NewFlagSet("tag merge", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		from := fs.String("from", "", "source tag name")
		into := fs.String("into", "", "target tag name")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero tag merge <from> <into> [--json]")
		}
		pos := fs.Args()
		if *from == "" && len(pos) > 0 {
			*from = pos[0]
			pos = pos[1:]
		}
		if *into == "" && len(pos) > 0 {
			*into = pos[0]
			pos = pos[1:]
		}
		if len(pos) > 0 {
			return e.usageMsg("gotero tag merge <from> <into> [--json]")
		}
		overlay := map[string]any{}
		if *from != "" {
			overlay["from"] = *from
		}
		if *into != "" {
			overlay["into"] = *into
		}
		if (*from == "" || *into == "") && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero tag merge <from> <into> [--json]")
		}
		return runResourceAction(e, "tag.merge", *asJSON, *inputStr, *inputFile, overlay)

	case "delete":
		fs := flag.NewFlagSet("tag delete", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		var names stringList
		fs.Var(&names, "name", "tag name (repeatable)")
		confirm := fs.Bool("confirm", false, "confirm deletion")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero tag delete <name>... --confirm [--json]")
		}
		names = append(names, fs.Args()...)
		overlay := map[string]any{}
		if len(names) > 0 {
			overlay["names"] = []string(names)
		}
		if *confirm {
			overlay["confirm"] = true
		}
		if len(names) == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero tag delete <name>... --confirm [--json]")
		}
		return runResourceAction(e, "tag.delete", *asJSON, *inputStr, *inputFile, overlay)

	case "delete-automatic":
		fs := flag.NewFlagSet("tag delete-automatic", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero tag delete-automatic [--json]")
		}
		return runResourceAction(e, "tag.delete_automatic", *asJSON, *inputStr, *inputFile, nil)

	default:
		return e.usage(commands["tag"])
	}
}

// --- note ---

func runNoteCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["note"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list":
		fs := flag.NewFlagSet("note list", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		query := fs.String("query", "", "search query")
		limit := fs.Int("limit", 0, "limit")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero note list [--query <q>] [--limit 50] [--json]")
		}
		overlay := map[string]any{}
		if *query != "" {
			overlay["query"] = *query
		}
		if *limit > 0 {
			overlay["limit"] = *limit
		}
		return runResourceAction(e, "note.list", *asJSON, *inputStr, *inputFile, overlay)

	case "get", "backlinks":
		action := "note." + verb
		usage := "gotero note " + verb + " <key> [--json]"
		fs := flag.NewFlagSet(action, flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "note/item key")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg(usage)
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg(usage)
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg(usage)
		}
		return runResourceAction(e, action, *asJSON, *inputStr, *inputFile, overlay)

	case "create":
		fs := flag.NewFlagSet("note create", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		parent := fs.String("parent", "", "parent item key")
		coll := fs.String("collection", "", "collection key or name")
		html := fs.String("html", "", "note HTML")
		htmlFile := fs.String("html-file", "", "read note HTML from file")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero note create [--parent <itemKey>] [--collection <key>] [--html <html> | --html-file <path>] [--json]")
		}
		htmlSet := *html != ""
		if !htmlSet && *htmlFile != "" {
			raw, err := os.ReadFile(*htmlFile)
			if err != nil {
				return e.failJSON(*asJSON, err)
			}
			*html = string(raw)
			htmlSet = true
		}
		if !htmlSet && fs.NArg() == 1 {
			*html = fs.Arg(0)
			htmlSet = true
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero note create [--parent <itemKey>] [--collection <key>] [--html <html> | --html-file <path>] [--json]")
		}
		overlay := map[string]any{}
		if *parent != "" {
			overlay["parentKey"] = *parent
		}
		if *coll != "" {
			overlay["collectionKey"] = *coll
		}
		if htmlSet {
			overlay["html"] = *html
		}
		if !htmlSet && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero note create [--parent <itemKey>] [--collection <key>] --html <html> [--json]")
		}
		return runResourceAction(e, "note.create", *asJSON, *inputStr, *inputFile, overlay)

	case "update":
		fs := flag.NewFlagSet("note update", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "note key")
		html := fs.String("html", "", "updated note HTML")
		htmlFile := fs.String("html-file", "", "read note HTML from file")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero note update <key> [--html <html> | --html-file <path>] [--json]")
		}
		pos := fs.Args()
		if *key == "" && len(pos) > 0 {
			*key = pos[0]
			pos = pos[1:]
		}
		htmlSet := *html != ""
		if !htmlSet && *htmlFile != "" {
			raw, err := os.ReadFile(*htmlFile)
			if err != nil {
				return e.failJSON(*asJSON, err)
			}
			*html = string(raw)
			htmlSet = true
		}
		if !htmlSet && len(pos) > 0 {
			*html = pos[0]
			pos = pos[1:]
			htmlSet = true
		}
		if len(pos) > 0 {
			return e.usageMsg("gotero note update <key> [--html <html> | --html-file <path>] [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if htmlSet {
			overlay["html"] = *html
		}
		if (*key == "" || !htmlSet) && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero note update <key> --html <html> [--json]")
		}
		return runResourceAction(e, "note.update", *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["note"])
	}
}

// --- annotation ---

func runAnnotationCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["annotation"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list":
		fs := flag.NewFlagSet("annotation list", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "item or attachment key")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero annotation list <key> [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero annotation list <key> [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero annotation list <key> [--json]")
		}
		return runResourceAction(e, "annotation.list", *asJSON, *inputStr, *inputFile, overlay)

	case "create":
		fs := flag.NewFlagSet("annotation create", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		att := fs.String("attachment", "", "attachment key")
		annType := fs.String("type", "", "annotation type")
		text := fs.String("text", "", "highlighted text")
		comment := fs.String("comment", "", "comment")
		color := fs.String("color", "", "hex color")
		page := fs.String("page", "", "page label")
		position := fs.String("position", "", "position JSON")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero annotation create <attachmentKey> [--type highlight] [--text <t>] [--comment <c>] [--color <#ffd400>] [--page <label>] [--json]")
		}
		if *att == "" && fs.NArg() == 1 {
			*att = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero annotation create <attachmentKey> [选项]")
		}
		overlay := map[string]any{}
		if *att != "" {
			overlay["attachmentKey"] = *att
		}
		if *annType != "" {
			overlay["type"] = *annType
		}
		if *text != "" {
			overlay["text"] = *text
		}
		if *comment != "" {
			overlay["comment"] = *comment
		}
		if *color != "" {
			overlay["color"] = *color
		}
		if *page != "" {
			overlay["pageLabel"] = *page
		}
		if *position != "" {
			overlay["position"] = *position
		}
		if *att == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero annotation create <attachmentKey> [选项]")
		}
		return runResourceAction(e, "annotation.create", *asJSON, *inputStr, *inputFile, overlay)

	case "update":
		fs := flag.NewFlagSet("annotation update", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "annotation key")
		text := fs.String("text", "", "updated text")
		comment := fs.String("comment", "", "updated comment")
		color := fs.String("color", "", "updated color")
		page := fs.String("page", "", "updated page label")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero annotation update <key> [--text <t>] [--comment <c>] [--color <hex>] [--page <label>] [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero annotation update <key> [选项]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "text":
				overlay["text"] = *text
			case "comment":
				overlay["comment"] = *comment
			case "color":
				overlay["color"] = *color
			case "page":
				overlay["pageLabel"] = *page
			}
		})
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero annotation update <key> [选项]")
		}
		return runResourceAction(e, "annotation.update", *asJSON, *inputStr, *inputFile, overlay)

	case "delete":
		fs := flag.NewFlagSet("annotation delete", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "annotation key")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero annotation delete <key> [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero annotation delete <key> [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero annotation delete <key> [--json]")
		}
		return runResourceAction(e, "annotation.delete", *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["annotation"])
	}
}

// --- attachment ---

func runAttachmentCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["attachment"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "add":
		fs := flag.NewFlagSet("attachment add", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		path := fs.String("path", "", "local file path")
		parent := fs.String("parent", "", "parent item key")
		link := fs.Bool("link", false, "link file in place instead of importing")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero attachment add <path> [--parent <itemKey>] [--link] [--json]")
		}
		if *path == "" && fs.NArg() == 1 {
			*path = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero attachment add <path> [--parent <itemKey>] [--link] [--json]")
		}
		overlay := map[string]any{}
		if *path != "" {
			overlay["path"] = *path
		}
		if *parent != "" {
			overlay["parentKey"] = *parent
		}
		if *link {
			overlay["link"] = true
		}
		if *path == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero attachment add <path> [--parent <itemKey>] [--link] [--json]")
		}
		return runResourceAction(e, "attachment.add", *asJSON, *inputStr, *inputFile, overlay)

	case "rename":
		fs := flag.NewFlagSet("attachment rename", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "attachment key")
		name := fs.String("name", "", "new filename")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero attachment rename <key> <newName> [--json]")
		}
		pos := fs.Args()
		if *key == "" && len(pos) > 0 {
			*key = pos[0]
			pos = pos[1:]
		}
		if *name == "" && len(pos) > 0 {
			*name = pos[0]
			pos = pos[1:]
		}
		if len(pos) > 0 {
			return e.usageMsg("gotero attachment rename <key> <newName> [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *name != "" {
			overlay["name"] = *name
		}
		if (*key == "" || *name == "") && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero attachment rename <key> <newName> [--json]")
		}
		return runResourceAction(e, "attachment.rename", *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["attachment"])
	}
}

// --- cite ---

func runCiteCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["cite"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "styles":
		fs := flag.NewFlagSet("cite styles", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero cite styles [--json]")
		}
		return runResourceAction(e, "cite.styles", *asJSON, *inputStr, *inputFile, nil)

	case "format":
		fs := flag.NewFlagSet("cite format", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		var keys stringList
		fs.Var(&keys, "key", "item key (repeatable)")
		style := fs.String("style", "", "CSL style id")
		locale := fs.String("locale", "", "CSL locale")
		mode := fs.String("mode", "", "citation|bibliography")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero cite format <key>... [--style <id>] [--locale <loc>] [--mode citation|bibliography] [--json]")
		}
		keys = append(keys, fs.Args()...)
		overlay := map[string]any{}
		if len(keys) > 0 {
			overlay["keys"] = []string(keys)
		}
		if *style != "" {
			overlay["style"] = *style
		}
		if *locale != "" {
			overlay["locale"] = *locale
		}
		if *mode != "" {
			overlay["mode"] = *mode
		}
		if len(keys) == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero cite format <key>... [--style <id>] [--locale <loc>] [--mode citation|bibliography] [--json]")
		}
		return runResourceAction(e, "cite.format", *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["cite"])
	}
}

// --- matrix ---

func runMatrixCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["matrix"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "columns":
		fs := flag.NewFlagSet("matrix columns", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero matrix columns [--json]")
		}
		return runResourceAction(e, "matrix.columns", *asJSON, *inputStr, *inputFile, nil)

	case "add-column":
		fs := flag.NewFlagSet("matrix add-column", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		name := fs.String("name", "", "column name")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero matrix add-column <name> [--json]")
		}
		if *name == "" && fs.NArg() == 1 {
			*name = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero matrix add-column <name> [--json]")
		}
		overlay := map[string]any{}
		if *name != "" {
			overlay["name"] = *name
		}
		if *name == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero matrix add-column <name> [--json]")
		}
		return runResourceAction(e, "matrix.column.add", *asJSON, *inputStr, *inputFile, overlay)

	case "delete-column":
		fs := flag.NewFlagSet("matrix delete-column", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		id := fs.Int64("id", 0, "column id")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero matrix delete-column <id> [--json]")
		}
		if *id == 0 && fs.NArg() == 1 {
			parsed, err := strconv.ParseInt(fs.Arg(0), 10, 64)
			if err != nil {
				return e.usageMsg("gotero matrix delete-column <id> [--json]")
			}
			*id = parsed
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero matrix delete-column <id> [--json]")
		}
		overlay := map[string]any{}
		if *id != 0 {
			overlay["id"] = *id
		}
		if *id == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero matrix delete-column <id> [--json]")
		}
		return runResourceAction(e, "matrix.column.delete", *asJSON, *inputStr, *inputFile, overlay)

	case "get":
		fs := flag.NewFlagSet("matrix get", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		var items stringList
		fs.Var(&items, "item", "item key (repeatable)")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero matrix get <itemKey>... [--json]")
		}
		items = append(items, fs.Args()...)
		overlay := map[string]any{}
		if len(items) > 0 {
			overlay["itemKeys"] = []string(items)
		}
		if len(items) == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero matrix get <itemKey>... [--json]")
		}
		return runResourceAction(e, "matrix.get", *asJSON, *inputStr, *inputFile, overlay)

	case "set":
		fs := flag.NewFlagSet("matrix set", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		item := fs.String("item", "", "item key")
		colID := fs.Int64("column", 0, "column id")
		val := fs.String("value", "", "cell value")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero matrix set <itemKey> <columnId> <value> [--json]")
		}
		pos := fs.Args()
		if *item == "" && len(pos) > 0 {
			*item = pos[0]
			pos = pos[1:]
		}
		if *colID == 0 && len(pos) > 0 {
			parsed, err := strconv.ParseInt(pos[0], 10, 64)
			if err != nil {
				return e.usageMsg("gotero matrix set <itemKey> <columnId> <value> [--json]")
			}
			*colID = parsed
			pos = pos[1:]
		}
		valSet := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "value" {
				valSet = true
			}
		})
		if !valSet && len(pos) > 0 {
			*val = pos[0]
			pos = pos[1:]
			valSet = true
		}
		if len(pos) > 0 {
			return e.usageMsg("gotero matrix set <itemKey> <columnId> <value> [--json]")
		}
		overlay := map[string]any{}
		if *item != "" {
			overlay["itemKey"] = *item
		}
		if *colID != 0 {
			overlay["columnId"] = *colID
		}
		if valSet {
			overlay["value"] = *val
		}
		if (*item == "" || *colID == 0 || !valSet) && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero matrix set <itemKey> <columnId> <value> [--json]")
		}
		return runResourceAction(e, "matrix.set", *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["matrix"])
	}
}

// --- vocab ---

func runVocabCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["vocab"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list":
		fs := flag.NewFlagSet("vocab list", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		query := fs.String("query", "", "search query")
		mastery := fs.Int("mastery", -1, "0=new, 1=learning, 2=known")
		limit := fs.Int("limit", 0, "limit")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero vocab list [--query <q>] [--mastery 0|1|2] [--limit 200] [--json]")
		}
		overlay := map[string]any{}
		if *query != "" {
			overlay["query"] = *query
		}
		if *mastery >= 0 {
			overlay["mastery"] = *mastery
		}
		if *limit > 0 {
			overlay["limit"] = *limit
		}
		return runResourceAction(e, "vocab.list", *asJSON, *inputStr, *inputFile, overlay)

	case "add":
		fs := flag.NewFlagSet("vocab add", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		term := fs.String("term", "", "term")
		trans := fs.String("translation", "", "translation")
		ctxText := fs.String("context", "", "context")
		att := fs.String("attachment", "", "attachment key")
		page := fs.Int("page", 0, "1-based page number")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero vocab add <term> [--translation <t>] [--context <c>] [--attachment <key>] [--page <n>] [--json]")
		}
		if *term == "" && fs.NArg() == 1 {
			*term = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero vocab add <term> [选项]")
		}
		overlay := map[string]any{}
		if *term != "" {
			overlay["term"] = *term
		}
		if *trans != "" {
			overlay["translation"] = *trans
		}
		if *ctxText != "" {
			overlay["context"] = *ctxText
		}
		if *att != "" {
			overlay["attachmentKey"] = *att
		}
		if *page > 0 {
			overlay["page"] = *page
		}
		if *term == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero vocab add <term> [选项]")
		}
		return runResourceAction(e, "vocab.add", *asJSON, *inputStr, *inputFile, overlay)

	case "delete":
		fs := flag.NewFlagSet("vocab delete", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		var idStrs stringList
		fs.Var(&idStrs, "id", "vocab id (repeatable)")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero vocab delete <id>... [--json]")
		}
		idStrs = append(idStrs, fs.Args()...)
		var ids []int64
		for _, s := range idStrs {
			v, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return e.usageMsg("gotero vocab delete <id>... [--json]")
			}
			ids = append(ids, v)
		}
		overlay := map[string]any{}
		if len(ids) > 0 {
			overlay["ids"] = ids
		}
		if len(ids) == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero vocab delete <id>... [--json]")
		}
		return runResourceAction(e, "vocab.delete", *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["vocab"])
	}
}

// --- term ---

func runTermCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["term"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list":
		fs := flag.NewFlagSet("term list", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero term list [--json]")
		}
		return runResourceAction(e, "term.list", *asJSON, *inputStr, *inputFile, nil)

	case "add":
		fs := flag.NewFlagSet("term add", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		src := fs.String("source", "", "source term")
		dst := fs.String("target", "", "target term")
		note := fs.String("note", "", "optional note")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero term add <source> <target> [--note <n>] [--json]")
		}
		pos := fs.Args()
		if *src == "" && len(pos) > 0 {
			*src = pos[0]
			pos = pos[1:]
		}
		if *dst == "" && len(pos) > 0 {
			*dst = pos[0]
			pos = pos[1:]
		}
		if len(pos) > 0 {
			return e.usageMsg("gotero term add <source> <target> [--note <n>] [--json]")
		}
		overlay := map[string]any{}
		if *src != "" {
			overlay["source"] = *src
		}
		if *dst != "" {
			overlay["target"] = *dst
		}
		if *note != "" {
			overlay["note"] = *note
		}
		if (*src == "" || *dst == "") && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero term add <source> <target> [--note <n>] [--json]")
		}
		return runResourceAction(e, "term.add", *asJSON, *inputStr, *inputFile, overlay)

	case "delete":
		fs := flag.NewFlagSet("term delete", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		id := fs.Int64("id", 0, "term id")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero term delete <id> [--json]")
		}
		if *id == 0 && fs.NArg() == 1 {
			v, err := strconv.ParseInt(fs.Arg(0), 10, 64)
			if err != nil {
				return e.usageMsg("gotero term delete <id> [--json]")
			}
			*id = v
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero term delete <id> [--json]")
		}
		overlay := map[string]any{}
		if *id != 0 {
			overlay["id"] = *id
		}
		if *id == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero term delete <id> [--json]")
		}
		return runResourceAction(e, "term.delete", *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["term"])
	}
}

// --- prefs ---

func runPrefsCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["prefs"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "get":
		fs := flag.NewFlagSet("prefs get", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "preference key")
		fallback := fs.String("fallback", "", "fallback value")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero prefs get <key> [--fallback <val>] [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero prefs get <key> [--fallback <val>] [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *fallback != "" {
			overlay["fallback"] = *fallback
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero prefs get <key> [--fallback <val>] [--json]")
		}
		return runResourceAction(e, "prefs.get", *asJSON, *inputStr, *inputFile, overlay)

	case "set":
		fs := flag.NewFlagSet("prefs set", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "preference key")
		val := fs.String("value", "", "preference value")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero prefs set <key> <value> [--json]")
		}
		pos := fs.Args()
		if *key == "" && len(pos) > 0 {
			*key = pos[0]
			pos = pos[1:]
		}
		valSet := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "value" {
				valSet = true
			}
		})
		if !valSet && len(pos) > 0 {
			*val = pos[0]
			pos = pos[1:]
			valSet = true
		}
		if len(pos) > 0 {
			return e.usageMsg("gotero prefs set <key> <value> [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if valSet {
			overlay["value"] = *val
		}
		if (*key == "" || !valSet) && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero prefs set <key> <value> [--json]")
		}
		return runResourceAction(e, "prefs.set", *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["prefs"])
	}
}

// --- sync ---

func runSyncCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["sync"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "conflicts":
		fs := flag.NewFlagSet("sync conflicts", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		all := fs.Bool("all", false, "include resolved conflicts")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero sync conflicts [--all] [--json]")
		}
		overlay := map[string]any{}
		if *all {
			overlay["unresolvedOnly"] = false
		}
		return runResourceAction(e, "sync.conflicts", *asJSON, *inputStr, *inputFile, overlay)

	case "resolve-conflict":
		fs := flag.NewFlagSet("sync resolve-conflict", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		id := fs.Int64("id", 0, "conflict id")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero sync resolve-conflict <id> [--json]")
		}
		if *id == 0 && fs.NArg() == 1 {
			v, err := strconv.ParseInt(fs.Arg(0), 10, 64)
			if err != nil {
				return e.usageMsg("gotero sync resolve-conflict <id> [--json]")
			}
			*id = v
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero sync resolve-conflict <id> [--json]")
		}
		overlay := map[string]any{}
		if *id != 0 {
			overlay["id"] = *id
		}
		if *id == 0 && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero sync resolve-conflict <id> [--json]")
		}
		return runResourceAction(e, "sync.resolve_conflict", *asJSON, *inputStr, *inputFile, overlay)

	case "run":
		fs := flag.NewFlagSet("sync run", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero sync run [--json]")
		}
		return runResourceAction(e, "sync.run", *asJSON, *inputStr, *inputFile, nil)

	default:
		return e.usage(commands["sync"])
	}
}

// --- trash ---

func runTrashCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["trash"])
	}
	verb, rest := args[0], args[1:]
	if verb != "empty" {
		return e.usage(commands["trash"])
	}
	fs := flag.NewFlagSet("trash empty", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	confirm := fs.Bool("confirm", false, "confirm emptying trash")
	inputStr := fs.String("input", "", "JSON input")
	inputFile := fs.String("input-file", "", "JSON input file")
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
		return e.usageMsg("gotero trash empty --confirm [--json]")
	}
	overlay := map[string]any{}
	if *confirm {
		overlay["confirm"] = true
	}
	return runResourceAction(e, "trash.empty", *asJSON, *inputStr, *inputFile, overlay)
}

// --- saved-search / jrank / cited ---

func runSavedSearchCmd(e *env, args []string) int {
	if len(args) == 0 {
		return e.usage(commands["saved-search"])
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list":
		fs := flag.NewFlagSet("saved-search list", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero saved-search list [--json]")
		}
		return runResourceAction(e, "search.saved.list", *asJSON, *inputStr, *inputFile, nil)

	case "save":
		fs := flag.NewFlagSet("saved-search save", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "saved search key")
		name := fs.String("name", "", "saved search name")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return e.usageMsg("gotero saved-search save [--key <key>] --name <name> --input <json> [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *name != "" {
			overlay["name"] = *name
		}
		if !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero saved-search save --input '<json>' [--json]")
		}
		return runResourceAction(e, "search.saved.save", *asJSON, *inputStr, *inputFile, overlay)

	case "delete":
		fs := flag.NewFlagSet("saved-search delete", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		key := fs.String("key", "", "saved search key")
		inputStr := fs.String("input", "", "JSON input")
		inputFile := fs.String("input-file", "", "JSON input file")
		asJSON := fs.Bool("json", e.JSON, "print JSON")
		if err := parseFlagsPermissive(fs, rest); err != nil {
			return e.usageMsg("gotero saved-search delete <key> [--json]")
		}
		if *key == "" && fs.NArg() == 1 {
			*key = fs.Arg(0)
		} else if fs.NArg() > 0 {
			return e.usageMsg("gotero saved-search delete <key> [--json]")
		}
		overlay := map[string]any{}
		if *key != "" {
			overlay["key"] = *key
		}
		if *key == "" && !hasInputFlag(*inputStr, *inputFile) {
			return e.usageMsg("gotero saved-search delete <key> [--json]")
		}
		return runResourceAction(e, "search.saved.delete", *asJSON, *inputStr, *inputFile, overlay)

	default:
		return e.usage(commands["saved-search"])
	}
}

func runJRankCmd(e *env, args []string) int {
	if len(args) == 0 || args[0] != "list" {
		return e.usage(commands["jrank"])
	}
	fs := flag.NewFlagSet("jrank list", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	inputStr := fs.String("input", "", "JSON input")
	inputFile := fs.String("input-file", "", "JSON input file")
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args[1:]); err != nil || fs.NArg() > 0 {
		return e.usage(commands["jrank"])
	}
	return runResourceAction(e, "jrank.list", *asJSON, *inputStr, *inputFile, nil)
}

func runCitedCmd(e *env, args []string) int {
	if len(args) == 0 || args[0] != "list" {
		return e.usage(commands["cited"])
	}
	fs := flag.NewFlagSet("cited list", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	inputStr := fs.String("input", "", "JSON input")
	inputFile := fs.String("input-file", "", "JSON input file")
	asJSON := fs.Bool("json", e.JSON, "print JSON")
	if err := parseFlagsPermissive(fs, args[1:]); err != nil || fs.NArg() > 0 {
		return e.usage(commands["cited"])
	}
	return runResourceAction(e, "cited.list", *asJSON, *inputStr, *inputFile, nil)
}
