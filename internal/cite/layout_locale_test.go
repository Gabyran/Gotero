package cite

import (
	"context"
	"testing"

	"gotero/internal/csl"
)

const frenchLayoutStyle = `<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0" default-locale="zh-CN">
  <info><id>http://example.org/french-layout</id><title>french layout</title><updated>2020-01-01T00:00:00+00:00</updated></info>
  <citation><layout><text variable="title"/></layout></citation>
  <bibliography>
    <layout locale="fr"><text variable="title"/><text term="accessed" prefix=" | "/></layout>
    <layout><text variable="title"/><text term="accessed" prefix=" | "/></layout>
  </bibliography>
</style>`

func TestLayoutLocaleLoadsTermsBeyondStyleLanguage(t *testing.T) {
	ctx := context.Background()
	style, err := ParseStyle(frenchLayoutStyle)
	if err != nil {
		t.Fatal(err)
	}
	store := NewMemoryStyleStore()
	if err := store.Put(ctx, style); err != nil {
		t.Fatal(err)
	}
	service := NewService(NewStyleManager(store), EmbeddedLocales{}, csl.New())
	engine, err := service.Acquire(ctx, style.ID, "zh-CN", "text")
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Put(ctx,
		map[string]any{"id": "fr", "type": "book", "language": "fr", "title": "Réseaux"},
		map[string]any{"id": "zh", "type": "book", "language": "zh-CN", "title": "网络"},
	); err != nil {
		t.Fatal(err)
	}
	result, err := engine.Bibliography(ctx, nil, "text")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Réseaux | consulté le\n网络 | 见于\n"; result.Output != want {
		t.Fatalf("got %q want %q", result.Output, want)
	}
}
