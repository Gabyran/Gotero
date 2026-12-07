package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"testing"

	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/web"
)

type fakeCiteRuntime struct {
	mu    sync.Mutex
	loc   map[string]string
	items map[string]map[string]map[string]any
}

func newFakeCiteRuntime() *fakeCiteRuntime {
	return &fakeCiteRuntime{loc: map[string]string{}, items: map[string]map[string]map[string]any{}}
}

func (f *fakeCiteRuntime) Call(ctx context.Context, req map[string]any) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	handle, _ := req["handle"].(string)
	op, _ := req["op"].(string)
	switch op {
	case "acquire":
		loc, _ := req["locale"].(string)
		f.loc[handle] = loc
		return json.Marshal(map[string]any{"created": true, "styleClass": "in-text", "hasBibliography": true})
	case "put":
		raw, _ := req["items"].([]any)
		if f.items[handle] == nil {
			f.items[handle] = map[string]map[string]any{}
		}
		for _, value := range raw {
			item, ok := value.(map[string]any)
			if !ok {
				continue
			}
			id, _ := item["id"].(string)
			f.items[handle][id] = item
		}
		return json.Marshal(map[string]any{})
	case "bibliography":
		raw, _ := req["ids"].([]any)
		format, _ := req["format"].(string)
		parts := make([]string, 0, len(raw))
		for _, value := range raw {
			id, _ := value.(string)
			parts = append(parts, f.entry(handle, id))
		}
		out := strings.Join(parts, "")
		if format == "html" {
			out = `<div class="csl-entry">` + out + `</div>`
		}
		return json.Marshal(map[string]any{"kind": "bibliography", "format": format, "out": out})
	}
	return nil, fmt.Errorf("fake runtime: unknown op %q", op)
}

func (f *fakeCiteRuntime) entry(handle, id string) string {
	item := f.items[handle][id]
	title, _ := item["title"].(string)
	names := make([]string, 0)
	if authors, ok := item["author"].([]any); ok {
		for _, a := range authors {
			if m, ok := a.(map[string]any); ok {
				if family, ok := m["family"].(string); ok {
					names = append(names, family)
				}
			}
		}
	}
	sep := "和"
	if f.loc[handle] == "en-US" {
		sep = " & "
	}
	year := "s.f."
	if issued, ok := item["issued"].(map[string]any); ok {
		if parts, ok := issued["date-parts"].([]any); ok && len(parts) > 0 {
			if first, ok := parts[0].([]any); ok && len(first) > 0 {
				year = fmt.Sprint(first[0])
			}
		}
	}
	return strings.Join(names, sep) + " (" + year + "). " + title + ". "
}

func quickCopyTestService(a *App) *cite.Service {
	return cite.NewService(cite.NewStyleManager(a.st), cite.EmbeddedLocales{}, newFakeCiteRuntime())
}

func wp2bInstallBundledStyles(t *testing.T, a *App) {
	t.Helper()
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if list, err := a.st.List(ctx); err == nil && len(list) > 0 {
		return
	}
	names, err := fs.Glob(web.CiteStyles, "*.csl")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		raw, err := fs.ReadFile(web.CiteStyles, name)
		if err != nil {
			t.Fatal(err)
		}
		st, err := cite.ParseStyle(string(raw))
		if err != nil {
			continue
		}
		st.FileName = name
		if err := a.st.Put(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
}

func wp2bSetQuickCopyFormat(a *App, f quickCopyFormat) error {
	if err := a.setQuickCopyFormat(f); err != nil {
		return err
	}
	setting := "export=" + f.translator
	if f.translator == "" {
		head := "bibliography"
		if f.html {
			head += "/html"
		}
		setting = head + "=" + f.style
	}
	if a.st.Pref(prefQuickCopy, "") == setting && a.st.Pref(prefQuickCopyLang, "") == f.locale {
		return nil
	}
	if err := a.st.SetPref(prefQuickCopy, setting); err != nil {
		return err
	}
	return a.st.SetPref(prefQuickCopyLang, f.locale)
}

func bundledStyleID(t *testing.T, a *App, suffix string) string {
	t.Helper()
	styles, err := a.st.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range styles {
		if strings.HasSuffix(s.ID, suffix) {
			return s.ID
		}
	}
	t.Fatalf("bundled style %q not installed", suffix)
	return ""
}

func savedItemID(t *testing.T, a *App, key string) int64 {
	t.Helper()
	id, err := a.st.ItemIDByKey(1, key)
	if err != nil || id == 0 {
		t.Fatalf("item %q id %d %v", key, id, err)
	}
	return id
}

func saveArticle(t *testing.T, a *App) int64 {
	t.Helper()
	creators := []connector.Creator{
		{CreatorType: "author", FirstName: "Tomás", LastName: "Elguera"},
		{CreatorType: "author", FirstName: "Olvido", LastName: "Bermúdez Soto"},
		{CreatorType: "author", FirstName: "Pere", LastName: "Casal"},
		{CreatorType: "author", FirstName: "Clara", LastName: "Arriaga"},
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "journalArticle",
		Title:    "Cuatro voces del frío",
		Creators: creators,
		Extra:    map[string]any{"date": "2020", "publicationTitle": "Revista de Poesía"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return savedItemID(t, a, saved[0].Key)
}

func TestQuickCopyUsesStyleLocalePreference(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	ctx := context.Background()
	wp2bInstallBundledStyles(t, a)
	id := saveArticle(t, a)
	items, err := a.copyItems(ctx, []int64{id})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items %d", len(items))
	}
	svc := quickCopyTestService(a)
	style := bundledStyleID(t, a, "/apa")
	if err := wp2bSetQuickCopyFormat(a, quickCopyFormat{style: style, locale: "en-US"}); err != nil {
		t.Fatal(err)
	}
	en, err := a.quickCopyContent(ctx, svc, items, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(en.Text, "&") {
		t.Fatalf("en-US bibliography lacks &: %q", en.Text)
	}
	if err := wp2bSetQuickCopyFormat(a, quickCopyFormat{style: style, locale: "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	zh, err := a.quickCopyContent(ctx, svc, items, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(zh.Text, "&") || !strings.Contains(zh.Text, "和") {
		t.Fatalf("zh-CN bibliography keeps the latin delimiter: %q", zh.Text)
	}
}

func TestQuickCopyIncludesEveryChosenItem(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	ctx := context.Background()
	wp2bInstallBundledStyles(t, a)
	first := wp2bAddBook(t, a, "Lienzos de sombra", "Elguera", "1986")
	second := wp2bAddBook(t, a, "Arco de la niebla", "Casal", "1966")
	note, err := a.st.SaveItems(ctx, 1, []connector.ItemData{{ItemType: "note", Note: "<p>hola</p>"}})
	if err != nil {
		t.Fatal(err)
	}
	a.wp2bRefreshLibrary(0)
	firstID := savedItemID(t, a, first.Key)
	secondID := savedItemID(t, a, second.Key)
	set := a.wp2bChosenSet(true)
	set.Clear()
	set.Add(firstID)
	set.Add(secondID)
	set.Add(savedItemID(t, a, note[0].Key))
	ids := a.quickCopyIDs()
	if len(ids) != 3 {
		t.Fatalf("quickCopyIDs %v", ids)
	}
	items, err := a.copyItems(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("note copied as an item: %d", len(items))
	}
	style := bundledStyleID(t, a, "/apa")
	if err := wp2bSetQuickCopyFormat(a, quickCopyFormat{style: style, locale: "en-US"}); err != nil {
		t.Fatal(err)
	}
	content, err := a.quickCopyContent(ctx, quickCopyTestService(a), items, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Lienzos de sombra", "Arco de la niebla"} {
		if !strings.Contains(content.Text, want) {
			t.Fatalf("bibliography lacks %q: %q", want, content.Text)
		}
	}
}
