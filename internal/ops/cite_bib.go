package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"gotero/internal/autobib"
	"gotero/internal/cite"
	"gotero/internal/citekey"
	"gotero/internal/csl"
	"gotero/internal/mdexport"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/web"
)

func init() {
	RegisterDefaults(registerCitationActions)
}

// registerCitationActions installs the citation-key, bibliography and Markdown
// export actions (PRD-0008 WP-1d, citation domain).
func registerCitationActions(r *Registry) {
	r.Register(Action{
		Name:        "citekey.get",
		MCPName:     "get_citation_key",
		Description: "Read the citation key of an item; optionally assign missing keys first.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key":             StringProp("item key"),
			"assignIfMissing": BoolProp("assign citation keys when the item has none"),
		}, "key"),
		Run: runCitekeyGet,
	})

	r.Register(Action{
		Name:        "citekey.assign",
		MCPName:     "assign_citation_keys",
		Description: "Assign citation keys to every item that has none.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{}),
		Run:         runCitekeyAssign,
	})

	r.Register(Action{
		Name:        "bib.export",
		MCPName:     "export_bib",
		Description: "Export a .bib file (BibTeX or BibLaTeX), optionally limited to a collection.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"out":        StringProp("destination .bib path"),
			"collection": StringProp("collection key or name (optional)"),
			"format":     EnumStringProp("bibliography format", autobib.FormatBibTeX, autobib.FormatBibLaTeX),
		}, "out"),
		Run: runBibExport,
	})

	r.Register(Action{
		Name:        "md.export",
		MCPName:     "export_markdown",
		Description: "Export an item's PDF annotations as a Markdown file.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key": StringProp("item key"),
			"dir": StringProp("output directory"),
		}, "key", "dir"),
		Run: runMDExport,
	})

	r.Register(Action{
		Name:        "cite.styles",
		MCPName:     "list_citation_styles",
		Description: "List installed and bundled CSL citation styles.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run:         runCiteStyles,
	})

	r.Register(Action{
		Name:        "cite.format",
		MCPName:     "format_citation",
		Description: "Format a citation or bibliography for the given items with a CSL style.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"keys":   StringArrayProp("item keys, in order"),
			"style":  StringProp("CSL style id (defaults to the library preference)"),
			"locale": StringProp("CSL locale, e.g. en-US"),
			"mode":   EnumStringProp("output mode", "citation", "bibliography"),
		}, "keys"),
		Run: runCiteFormat,
	})
}

type citekeyGetInput struct {
	Key             string `json:"key"`
	AssignIfMissing bool   `json:"assignIfMissing"`
}

type citekeyGetOutput struct {
	Key         string `json:"key"`
	CitationKey string `json:"citationKey"`
}

func runCitekeyGet(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	var in citekeyGetInput
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	id, err := ResolveItemID(st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	ck, err := itemCitationKey(st, id)
	if err != nil {
		return Result{}, err
	}
	assigned := false
	if ck == "" && in.AssignIfMissing {
		assigned = true
		if _, err := citekey.Assign(ctx, st); err != nil {
			return Result{}, err
		}
		if ck, err = itemCitationKey(st, id); err != nil {
			return Result{}, err
		}
	}
	res := Result{Data: citekeyGetOutput{Key: in.Key, CitationKey: ck}, Summary: "citation key " + ck}
	if assigned {
		res.Changes = ChangeSet{ItemKeys: []string{in.Key}, AutoBibDirty: true}
	}
	return res, nil
}

// itemCitationKey reads the citationKey field of an item.
func itemCitationKey(st *store.Store, id int64) (string, error) {
	r, err := st.Query(`SELECT val FROM fields WHERE item=? AND name='citationKey'`, id)
	if err != nil {
		return "", err
	}
	if !r.Next() {
		return "", nil
	}
	return strings.TrimSpace(r.Str("val")), nil
}

func runCitekeyAssign(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	if err := DecodeArgs(raw, &struct{}{}); err != nil {
		return Result{}, err
	}
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	assigned, err := citekey.Assign(ctx, st)
	if err != nil {
		return Result{}, err
	}
	// Contract: key assignment always invalidates the auto-export snippet.
	return Result{
		Data:    map[string]any{"assigned": assigned},
		Changes: ChangeSet{LibraryDirty: true, AutoBibDirty: true},
		Summary: fmt.Sprintf("assigned %d citation keys", assigned),
	}, nil
}

type bibExportInput struct {
	Out        string `json:"out"`
	Collection string `json:"collection"`
	Format     string `json:"format"`
}

type bibExportOutput struct {
	Path    string `json:"path"`
	Count   int    `json:"count"`
	Changed bool   `json:"changed"`
}

func runBibExport(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	var in bibExportInput
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	out := strings.TrimSpace(in.Out)
	if out == "" {
		return Result{}, fmt.Errorf("%w: out is required", ErrInvalidInput)
	}
	format := strings.TrimSpace(in.Format)
	if format == "" {
		format = autobib.FormatBibTeX
	}
	if format != autobib.FormatBibTeX && format != autobib.FormatBibLaTeX {
		return Result{}, fmt.Errorf("%w: unsupported format %q", ErrInvalidInput, format)
	}
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	target := autobib.Target{Path: out, Format: format, LibraryID: lib}
	if coll := strings.TrimSpace(in.Collection); coll != "" {
		_, collKey, err := ResolveCollectionID(ctx, st, lib, coll)
		if err != nil {
			return Result{}, err
		}
		target.CollectionKey = collKey
		target.ScopeName = collKey
		if colls, err := st.Collections(ctx, lib); err == nil {
			for _, c := range colls {
				if c.Key == collKey && c.Name != "" {
					target.ScopeName = c.Name
					break
				}
			}
		}
	}
	if _, err := citekey.Assign(ctx, st); err != nil {
		return Result{}, err
	}
	res := autobib.SyncOne(ctx, st, target)
	if res.Err != nil {
		return Result{}, res.Err
	}
	path := res.Target.Path
	if path == "" {
		path = out
	}
	return Result{
		Data:    bibExportOutput{Path: path, Count: res.Count, Changed: res.Changed},
		Changes: ChangeSet{AutoBibDirty: true},
		Summary: fmt.Sprintf("exported %d entries to %s", res.Count, path),
	}, nil
}

type mdExportInput struct {
	Key string `json:"key"`
	Dir string `json:"dir"`
}

type mdExportOutput struct {
	Path        string `json:"path"`
	Annotations int    `json:"annotations"`
}

func runMDExport(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	var in mdExportInput
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	key := strings.TrimSpace(in.Key)
	dir := strings.TrimSpace(in.Dir)
	if key == "" || dir == "" {
		return Result{}, fmt.Errorf("%w: key and dir are required", ErrInvalidInput)
	}
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	id, err := ResolveItemID(st, lib, key)
	if err != nil {
		return Result{}, err
	}
	detail, err := st.Detail(id)
	if err != nil {
		return Result{}, err
	}
	creators := make([]string, 0, len(detail.Creators))
	for _, c := range detail.Creators {
		if name := strings.TrimSpace(c.Display()); name != "" {
			creators = append(creators, name)
		}
	}
	meta := mdexport.Meta{
		Title:    detail.Title,
		Creators: creators,
		Year:     opsYear(detail.Date),
		DOI:      fieldValue(detail, "DOI"),
		URL:      fieldValue(detail, "url"),
		ItemKey:  detail.Key,
		Tags:     detail.Tags,
	}
	var anns []reader.Annotation
	for _, att := range detail.Attachments {
		if att.Type != "attachment" || (att.Subtype != "" && att.Subtype != "application/pdf") {
			continue
		}
		attKey, err := st.ItemKey(att.ID)
		if err != nil {
			return Result{}, err
		}
		list, err := st.Annotations(ctx, attKey)
		if err != nil {
			return Result{}, err
		}
		anns = append(anns, list...)
	}
	if len(anns) == 0 {
		return Result{Data: mdExportOutput{Path: "", Annotations: 0}, Summary: "no annotations"}, nil
	}
	path, err := mdexport.Export(dir, meta, anns, nil)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data:    mdExportOutput{Path: path, Annotations: len(anns)},
		Summary: fmt.Sprintf("exported %d annotations to %s", len(anns), path),
	}, nil
}

func fieldValue(d *store.Detail, name string) string {
	for _, f := range d.Fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

// opsYear extracts a four-digit year from a stored (possibly multipart) date.
func opsYear(date string) string {
	s := cite.MultipartToStr(date)
	for i := 0; i+4 <= len(s); i++ {
		digits := true
		for j := i; j < i+4; j++ {
			if s[j] < '0' || s[j] > '9' {
				digits = false
				break
			}
		}
		if digits {
			return s[i : i+4]
		}
	}
	return ""
}

// citationStyleStore layers the bundled CSL styles (compiled into the binary)
// under the styles installed in the library, so formatting works on a fresh DB.
type citationStyleStore struct {
	st      *store.Store
	bundled map[string]*cite.Style
	order   []string
}

var (
	bundledStylesOnce sync.Once
	bundledStylesMap  map[string]*cite.Style
	bundledStylesSeq  []string
	bundledStylesErr  error
)

func loadBundledStyles() (map[string]*cite.Style, []string, error) {
	bundledStylesOnce.Do(func() {
		bundledStylesMap = map[string]*cite.Style{}
		names, err := fs.Glob(web.CiteStyles, "*.csl")
		if err != nil {
			bundledStylesErr = err
			return
		}
		sort.Strings(names)
		for _, name := range names {
			raw, err := fs.ReadFile(web.CiteStyles, name)
			if err != nil {
				bundledStylesErr = err
				return
			}
			style, err := cite.ParseStyle(string(raw))
			if err != nil {
				continue
			}
			if _, dup := bundledStylesMap[style.ID]; dup {
				continue
			}
			style.FileName = name
			bundledStylesMap[style.ID] = style
			bundledStylesSeq = append(bundledStylesSeq, style.ID)
		}
	})
	return bundledStylesMap, bundledStylesSeq, bundledStylesErr
}

func newCitationStyleStore(st *store.Store) *citationStyleStore {
	bundled, order, _ := loadBundledStyles()
	return &citationStyleStore{st: st, bundled: bundled, order: order}
}

func (s *citationStyleStore) List(ctx context.Context) ([]*cite.Style, error) {
	installed, err := s.st.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*cite.Style, 0, len(installed)+len(s.bundled))
	seen := map[string]bool{}
	for _, style := range installed {
		if style.Hidden {
			continue
		}
		seen[style.ID] = true
		out = append(out, style)
	}
	for _, id := range s.order {
		if seen[id] {
			continue
		}
		style := s.bundled[id]
		if style == nil || style.Hidden {
			continue
		}
		seen[id] = true
		out = append(out, style)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	return out, nil
}

func (s *citationStyleStore) Get(ctx context.Context, id string) (*cite.Style, error) {
	style, err := s.st.Get(ctx, id)
	if err == nil {
		return style, nil
	}
	if bundled, ok := s.bundled[id]; ok {
		return bundled, nil
	}
	return nil, cite.ErrStyleNotFound
}

func (s *citationStyleStore) Put(ctx context.Context, style *cite.Style) error {
	return s.st.Put(ctx, style)
}

func (s *citationStyleStore) Delete(ctx context.Context, id string) error {
	return s.st.Delete(ctx, id)
}

func runCiteStyles(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	if err := DecodeArgs(raw, &struct{}{}); err != nil {
		return Result{}, err
	}
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	list, err := newCitationStyleStore(st).List(ctx)
	if err != nil {
		return Result{}, err
	}
	styles := make([]map[string]any, 0, len(list))
	for _, style := range list {
		styles = append(styles, map[string]any{"id": style.ID, "title": style.Title})
	}
	return Result{Data: map[string]any{"styles": styles}, Summary: fmt.Sprintf("%d styles", len(styles))}, nil
}

type citeFormatInput struct {
	Keys   []string `json:"keys"`
	Style  string   `json:"style"`
	Locale string   `json:"locale"`
	Mode   string   `json:"mode"`
}

func runCiteFormat(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	var in citeFormatInput
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	if len(in.Keys) == 0 {
		return Result{}, fmt.Errorf("%w: keys is required", ErrInvalidInput)
	}
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = "citation"
	}
	if mode != "citation" && mode != "bibliography" {
		return Result{}, fmt.Errorf("%w: unsupported mode %q", ErrInvalidInput, mode)
	}
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	ids, err := ResolveItemIDs(st, lib, in.Keys)
	if err != nil {
		return Result{}, err
	}
	items := make([]map[string]any, 0, len(ids))
	for i, id := range ids {
		data, err := st.ItemData(id)
		if err != nil {
			return Result{}, err
		}
		if typ, _ := data["itemType"].(string); typ == "note" || typ == "attachment" || typ == "annotation" {
			return Result{}, fmt.Errorf("%w: item %s is not citable (%s)", ErrInvalidInput, in.Keys[i], typ)
		}
		items = append(items, map[string]any{"key": in.Keys[i], "data": data})
	}

	store := newCitationStyleStore(st)
	styleID := strings.TrimSpace(in.Style)
	if styleID == "" {
		styleID = strings.TrimSpace(st.Pref("cite.style", ""))
	}
	if styleID == "" {
		list, err := store.List(ctx)
		if err != nil {
			return Result{}, err
		}
		if len(list) == 0 {
			return Result{}, fmt.Errorf("%w: no citation styles available", ErrNotFound)
		}
		styleID = list[0].ID
	}
	if _, err := store.Get(ctx, styleID); err != nil {
		return Result{}, fmt.Errorf("%w: style %s", ErrNotFound, styleID)
	}
	conv, err := cite.NewConverter(in.Locale)
	if err != nil {
		return Result{}, err
	}
	svc := cite.NewService(cite.NewStyleManager(store), cite.EmbeddedLocales{}, csl.New())
	qc := cite.NewQuickCopy(svc, conv)
	qc.DefaultLocale = in.Locale
	content, err := qc.Content(ctx, "bibliography/html="+styleID, items, mode == "citation")
	if err != nil {
		return Result{}, err
	}
	if content.Text == "" && content.HTML == "" {
		return Result{}, fmt.Errorf("%w: style produced no output", ErrInvalidInput)
	}
	return Result{
		Data: map[string]any{
			"text":  content.Text,
			"html":  content.HTML,
			"style": styleID,
			"mode":  mode,
		},
		Summary: content.Text,
	}, nil
}
