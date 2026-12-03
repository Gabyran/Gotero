package cli

import (
	"flag"
	"fmt"
	"strings"

	"gotero/internal/autobib"
	"gotero/internal/citekey"
	"gotero/internal/store"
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
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *out == "" || fs.NArg() > 0 {
		return e.usage(c)
	}
	if *format != autobib.FormatBibTeX && *format != autobib.FormatBibLaTeX {
		return e.usage(c)
	}

	st, lib, err := e.openRW()
	if err != nil {
		return e.fail(err)
	}
	defer st.Close()

	target := autobib.Target{Path: *out, Format: *format, LibraryID: lib}
	if *collName != "" {
		coll, err := bibcliFindCollection(st, *collName)
		if err != nil {
			return e.fail(err)
		}
		key, err := bibcliCollectionKey(st, coll)
		if err != nil {
			return e.fail(err)
		}
		target.CollectionKey = key
		target.ScopeName = coll.Name
	}

	if _, err := citekey.Assign(e.Ctx, st); err != nil {
		return e.fail(err)
	}
	res := autobib.SyncOne(e.Ctx, st, target)
	if res.Err != nil {
		return e.fail(res.Err)
	}
	path := res.Target.Path
	if path == "" {
		path = *out
	}
	if *asJSON {
		return e.printJSON(exportBibResult{Path: path, Count: res.Count, Changed: res.Changed})
	}
	if res.Changed {
		fmt.Fprintf(e.Stdout, "已导出 %d 条到 %s\n", res.Count, path)
	} else {
		fmt.Fprintf(e.Stdout, "没有变化，%d 条\n", res.Count)
	}
	return 0
}

func runCiteKey(e *env, c *command, args []string) int {
	if len(args) == 0 {
		return e.usage(c)
	}
	key := args[0]
	fs := flag.NewFlagSet("citekey", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if key == "" || fs.NArg() > 0 {
		return e.usage(c)
	}

	ck, err := bibcliCiteKey(e, key)
	if err != nil {
		return e.fail(err)
	}
	if *asJSON {
		return e.printJSON(citeKeyResult{Key: key, CitationKey: ck})
	}
	fmt.Fprintln(e.Stdout, ck)
	return 0
}

func bibcliCiteKey(e *env, key string) (string, error) {
	st, lib, err := e.openRO()
	if err != nil {
		return "", err
	}
	id, err := bibcliItemID(st, lib, key)
	if err != nil {
		st.Close()
		return "", err
	}
	ck, err := bibcliItemCiteKey(st, id)
	st.Close()
	if err != nil || ck != "" {
		return ck, err
	}

	st, lib, err = e.openRW()
	if err != nil {
		return "", err
	}
	defer st.Close()
	if _, err := citekey.Assign(e.Ctx, st); err != nil {
		return "", err
	}
	id, err = bibcliItemID(st, lib, key)
	if err != nil {
		return "", err
	}
	return bibcliItemCiteKey(st, id)
}

func bibcliItemID(st *store.Store, lib int, key string) (int64, error) {
	id, err := st.ItemIDByKey(lib, key)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, fmt.Errorf("找不到条目 %s", key)
	}
	return id, nil
}

func bibcliItemCiteKey(st *store.Store, id int64) (string, error) {
	d, err := st.Detail(id)
	if err != nil {
		return "", err
	}
	for _, f := range d.Fields {
		if f.Name == "citationKey" {
			return f.Value, nil
		}
	}
	return "", nil
}

func bibcliFindCollection(st *store.Store, name string) (store.Collection, error) {
	colls, err := st.ListCollections()
	if err != nil {
		return store.Collection{}, err
	}
	var found []store.Collection
	for _, c := range colls {
		if strings.EqualFold(c.Name, name) {
			found = append(found, c)
		}
	}
	switch len(found) {
	case 0:
		return store.Collection{}, fmt.Errorf("找不到分类 %s", name)
	case 1:
		return found[0], nil
	}
	names := make([]string, 0, len(found))
	for _, c := range found {
		key, err := bibcliCollectionKey(st, c)
		if err != nil {
			return store.Collection{}, err
		}
		names = append(names, fmt.Sprintf("%s（%s）", c.Name, key))
	}
	return store.Collection{}, fmt.Errorf("分类名 %s 有 %d 个，请改名区分：%s", name, len(found), strings.Join(names, "、"))
}

func bibcliCollectionKey(st *store.Store, c store.Collection) (string, error) {
	_, key, err := st.CollectionRef(c.ID)
	if err != nil {
		return "", err
	}
	return key, nil
}
