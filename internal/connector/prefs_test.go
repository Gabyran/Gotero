package connector

import (
	"context"
	"net/http"
	"testing"
)

type stubPrefs map[string]bool

func (p stubPrefs) PrefBool(key string, fallback bool) bool {
	if v, ok := p[key]; ok {
		return v
	}
	return fallback
}

func TestSaveSingleFileSkippedWhenAutomaticSnapshotsOff(t *testing.T) {
	e := newTestEnv(t, func(cfg *Config) {
		cfg.Prefs = stubPrefs{PrefAutomaticSnapshots: false}
	})
	resp, _ := e.postJSONFile("/connector/saveSnapshot", "saveSnapshot.json")
	expectStatus(t, resp, 201)

	resp, _ = e.postJSONFile("/connector/saveSingleFile", "saveSingleFile_snapshot.json")
	expectStatus(t, resp, 201)

	items := e.items()
	if len(items) != 1 {
		t.Fatalf("expected only the webpage item, got %d: %s", len(items), itemTitles(items))
	}
	if items[0].Data.ItemType != "webpage" {
		t.Fatalf("saved item type = %q", items[0].Data.ItemType)
	}
	if children := findChild(t, items, items[0].Key); len(children) != 0 {
		t.Fatalf("snapshot saved with automaticSnapshots off: %s", itemTitles(children))
	}
}

func TestSaveAttachmentPDFSavedWhenDownloadAssociatedFilesOff(t *testing.T) {
	e := newTestEnv(t, func(cfg *Config) {
		cfg.Prefs = stubPrefs{PrefDownloadAssociatedFiles: false}
	})
	resp, _ := e.postJSONFile("/connector/saveItems", "saveItems_article.json")
	expectStatus(t, resp, 201)

	pdf := readFixture(t, "test.pdf")
	metadata := readFixture(t, "metadata_saveAttachment.json")
	resp, _ = e.request(http.MethodPost, "/connector/saveAttachment?sessionID="+fixtureSessionID(t, "saveItems_article.json"), pdf, "application/pdf",
		map[string]string{"X-Metadata": string(metadata)})
	expectStatus(t, resp, 201)

	items := e.items()
	parent := findItem(t, items, "The Political Economy of Coffee Trade in Andalusia")
	if parent.Data.ItemType != "journalArticle" {
		t.Fatalf("parent item type = %q", parent.Data.ItemType)
	}
	children := findChild(t, items, parent.Key)
	if len(children) != 1 || children[0].Data.ContentType != "application/pdf" {
		t.Fatalf("pdf dropped with downloadAssociatedFiles off: %s", itemTitles(children))
	}
}

func TestSaveAttachmentFromResolverOffWhenDownloadAssociatedFilesOff(t *testing.T) {
	e := newTestEnv(t, func(cfg *Config) {
		cfg.Prefs = stubPrefs{PrefDownloadAssociatedFiles: false}
	})
	resp, _ := e.postJSONFile("/connector/saveItems", "saveItems_article.json")
	expectStatus(t, resp, 201)

	payload := `{"sessionID":"` + fixtureSessionID(t, "saveItems_article.json") + `","itemID":"WEBITEM1"}`
	resp, body := e.postJSON("/connector/saveAttachmentFromResolver", []byte(payload))
	expectStatus(t, resp, 200)
	expectContains(t, body, "Downloading associated files is turned off")
}

func TestSaveItemsDropsAutomaticTagsWhenOff(t *testing.T) {
	e := newTestEnv(t, func(cfg *Config) {
		cfg.Prefs = stubPrefs{PrefAutomaticTags: false}
	})
	resp, _ := e.postJSONFile("/connector/saveItems", "saveItems_tags.json")
	expectStatus(t, resp, 201)

	item := findItem(t, e.items(), "Field Notes on Coastal Weather")
	if len(item.Data.Tags) != 0 {
		t.Fatalf("tags saved with automaticTags off: %+v", item.Data.Tags)
	}
}

func TestSaveItemsTagsAreAutomaticByDefault(t *testing.T) {
	e := newTestEnv(t)
	resp, _ := e.postJSONFile("/connector/saveItems", "saveItems_tags.json")
	expectStatus(t, resp, 201)

	item := findItem(t, e.items(), "Field Notes on Coastal Weather")
	if len(item.Data.Tags) != 2 {
		t.Fatalf("tags = %+v", item.Data.Tags)
	}
	for _, tag := range item.Data.Tags {
		if tag.Type != 1 {
			t.Fatalf("tag %q type = %d, want 1", tag.Tag, tag.Type)
		}
	}
}

type stubImporter struct {
	items []ItemData
}

func (s stubImporter) Import(context.Context, string) ([]ItemData, error) {
	return s.items, nil
}
