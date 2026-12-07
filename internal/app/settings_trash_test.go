package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gotero/internal/connector"
	"gotero/internal/store"
	"gotero/internal/translate"
)

func TestSaveTranslatedKeepsImportedTagsWhenAutomaticTagsOff(t *testing.T) {
	t.Skip("WP-4b: 抓取结果保存还没迁")
	a := prefsTestApp(t)
	ctx := context.Background()
	item := translate.Item{
		"itemType": "book",
		"title":    "Un libro",
		"tags": []any{
			map[string]any{"tag": "materia", "type": 1},
			map[string]any{"tag": "propia", "type": 0},
		},
	}
	if _, err := a.saveTranslated(ctx, []translate.Item{item}); err != nil {
		t.Fatal(err)
	}
	if got := itemTagNames(t, a.st); len(got) != 2 {
		t.Fatalf("tags with automaticTags on = %v", got)
	}

	if err := a.st.SetPref(prefAutomaticTags, "false"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.saveTranslated(ctx, []translate.Item{item}); err != nil {
		t.Fatal(err)
	}
	tags, err := a.st.ItemTags()
	if err != nil {
		t.Fatal(err)
	}
	fresh := map[string]int{}
	for _, tag := range tags {
		fresh[tag.Name]++
	}
	if fresh["materia"] != 2 || fresh["propia"] != 2 {
		t.Fatalf("imported tags lost while automaticTags is off: %v", fresh)
	}
	if auto, err := a.st.AutomaticTags(); err != nil || len(auto) != 0 {
		t.Fatalf("automatic tags %v %v, want none", auto, err)
	}
}

func itemTagNames(t *testing.T, st *store.Store) []string {
	t.Helper()
	tags, err := st.ItemTags()
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		out = append(out, tag.Name)
	}
	return out
}

func backdateTrashed(t *testing.T, st *store.Store, key string, when time.Time) {
	t.Helper()
	if err := st.Exec(`UPDATE deleted SET date=? WHERE object='item' AND id=(SELECT id FROM items WHERE key=?)`,
		when.UTC().Format("2006-01-02 15:04:05"), key); err != nil {
		t.Fatal(err)
	}
}

func trashTestItems(t *testing.T, a *App) (oldKey, freshKey, file string) {
	t.Helper()
	ctx := context.Background()
	saved, err := a.st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "book", Title: "Viejo"},
		{ItemType: "book", Title: "Nuevo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	oldKey, freshKey = saved[0].Key, saved[1].Key
	oldID, err := a.st.ItemIDByKey(1, oldKey)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "paper.pdf")
	if err := os.WriteFile(src, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	att, err := a.st.AddAttachment(oldID, src, false)
	if err != nil {
		t.Fatal(err)
	}
	name, err := a.st.AttachmentFile(att)
	if err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(a.dir, "storage", name)
	attKey, err := a.st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.TrashItems([]int64{oldID}); err != nil {
		t.Fatal(err)
	}
	backdateTrashed(t, a.st, oldKey, time.Now().AddDate(0, 0, -40))
	backdateTrashed(t, a.st, attKey, time.Now().AddDate(0, 0, -40))
	freshID, err := a.st.ItemIDByKey(1, freshKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.TrashItems([]int64{freshID}); err != nil {
		t.Fatal(err)
	}
	backdateTrashed(t, a.st, freshKey, time.Now().AddDate(0, 0, -1))
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	return oldKey, freshKey, file
}

func TestEmptyExpiredTrashOnStartup(t *testing.T) {
	t.Skip("WP-2a: 过期回收站清理还没迁")
	a := prefsTestApp(t)
	oldKey, freshKey, file := trashTestItems(t, a)

	a.emptyExpiredTrash()
	if id, err := a.st.ItemIDByKey(1, freshKey); err != nil || id == 0 {
		t.Fatalf("unexpired item removed from the trash: %d %v", id, err)
	}
	if id, _ := a.st.ItemIDByKey(1, oldKey); id != 0 {
		t.Fatal("expired item kept in the trash")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("attachment file kept: %v", err)
	}
}

func TestEmptyExpiredTrashZeroDaysKeepsItems(t *testing.T) {
	t.Skip("WP-2a: 过期回收站清理还没迁")
	a := prefsTestApp(t)
	oldKey, _, file := trashTestItems(t, a)
	if err := a.st.SetPref(store.TrashAutoEmptyDaysPref, "0"); err != nil {
		t.Fatal(err)
	}
	a.emptyExpiredTrash()
	if id, _ := a.st.ItemIDByKey(1, oldKey); id == 0 {
		t.Fatal("item removed from the trash with trashAutoEmptyDays 0")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("attachment file removed with trashAutoEmptyDays 0: %v", err)
	}
}
