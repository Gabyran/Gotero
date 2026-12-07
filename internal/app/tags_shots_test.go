package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func tagsShotsApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(key, title, date string, tags ...string) {
		t.Helper()
		list := make([]any, 0, len(tags))
		for _, tg := range tags {
			list = append(list, map[string]any{"tag": tg})
		}
		now := time.Now().UTC().Format("2006-01-02 15:04:05")
		data := map[string]any{"itemType": "book", "title": title, "date": date, "key": key,
			"creators": []any{map[string]any{"creatorType": "author", "lastName": "加西亚·马尔克斯", "firstName": "加夫列尔"}},
			"tags":     list, "dateAdded": now, "dateModified": now}
		if err := st.PutObject(ctx, wp2bTestLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMAAAA", "百年孤独", "1967", "小说/拉美/魔幻现实主义", "已读")
	put("ITEMBBBB", "霍乱时期的爱情", "1985", "小说/拉美/魔幻现实主义", "小说/拉美/爱情")
	put("ITEMCCCC", "活着", "1993", "小说/中国/当代", "已读")
	put("ITEMDDDD", "许三观卖血记", "1995", "小说/中国/当代")
	put("ITEMEEEE", "杜甫诗选", "1979", "诗歌/中国/唐代")
	put("ITEMFFFF", "恶之花", "1857", "诗歌/法国/象征主义")
	if err := st.SetTagColors([]store.TagColor{{Name: "小说/拉美/魔幻现实主义", Color: "#FF6666"}, {Name: "已读", Color: "#5FB236"}}); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	wp2bInitApp(a)
	return a
}

func tagsShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wp2bWriteShot(t, tt, filepath.Join(dir, name))
}

func TestTagPanelScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_TAG_SHOTS") == "" {
		t.Skip("set GOTERO_TAG_SHOTS=1 to write screenshots")
	}
	a := tagsShotsApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 800)
	tt.Frame()
	tagsShot(t, tt, "tags-tree.png")

	a.setTagOrder(tagSortCount)
	a.toggleTagPin("已读")
	a.tagFoldToggle("诗歌/法国")
	tt.Frame()
	tagsShot(t, tt, "tags-pinned.png")

	a.toggleTagPin("已读")
	a.setTagOrder(tagSortName)
	a.setTagNested(false)
	tt.Frame()
	tagsShot(t, tt, "tags-flat.png")

	a.setTagNested(true)
	if err := tt.Click("百年孤独"); err != nil {
		t.Fatalf("select item: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	tt.Frame()
	tt.Type("xs")
	tt.Frame()
	tagsShot(t, tt, "tags-quickdialog.png")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	assertTesterClean(t, tt)

	a.set.pane = paneTags
	a.toggleTagPin("精读")
	a.toggleTagPin("方法/基线")
	a.toggleTagPin("待引用")
	st := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16)).Children(a.settingsTags)
		})
	}, 760, 560)
	st.SetScale(2)
	st.Frame()
	tagsShot(t, st, "tags-settings.png")
	st.SetDark(true)
	st.Frame()
	tagsShot(t, st, "tags-settings-dark.png")
}

func TestTagSettingsScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_TAG_SHOTS") == "" {
		t.Skip("set GOTERO_TAG_SHOTS=1 to write screenshots")
	}
	a := tagsShotsApp(t)
	a.set.pane = paneTags
	a.toggleTagPin("精读")
	a.toggleTagPin("方法/基线")
	a.toggleTagPin("待引用")
	st := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16)).Children(a.settingsTags)
		})
	}, 760, 560)
	st.SetScale(2)
	st.Frame()
	tagsShot(t, st, "tags-settings.png")
	st.SetDark(true)
	st.Frame()
	tagsShot(t, st, "tags-settings-dark.png")
}
