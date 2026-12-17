package app

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"gotero/internal/store"
)

func wp4aSettle(a *App) {
	for {
		if wg := reflect.ValueOf(&a.imp.wg).Elem().FieldByName("WaitGroup"); wg.IsValid() {
			wg.Addr().MethodByName("Wait").Call(nil)
		} else {
			a.imp.wg.Wait()
		}
		a.imp.mu.Lock()
		q := a.imp.queue
		a.imp.queue = nil
		a.imp.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, fn := range q {
			fn()
		}
	}
}

func xbridgeWaitText(t *testing.T, a *App, tt interface{ Frame(); HasText(string) bool }, want string) bool {
	t.Helper()
	for i := 0; i < 20; i++ {
		drainV1UI(a)
		tt.Frame()
		if tt.HasText(want) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func xbridgeWaitQueued(t *testing.T, a *App) bool {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		b := &a.xpiBridge
		b.mu.Lock()
		queued := len(b.queue) > 0 || b.cur != nil
		b.mu.Unlock()
		if queued {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func xbridgeWaitSelection(t *testing.T, a *App) bool {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		wp4aSettle(a)
		if a.xpiBridge.selTries > 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func TestXBridgeConfirmBlocksUntilAnswered(t *testing.T) {
	a := xpiTestApp(t)
	hook := a.xpiBridge.ui
	if hook == nil {
		t.Fatal("xpi bridge ui 没接上")
	}
	tt := newV1Tester(t, func() { a.xpiFrame(); a.mainTestView() }, 1240, 780)
	tt.Frame()
	got := make(chan bool, 1)
	go func() { got <- hook.Confirm("测试插件", "删除条目", "确定要删除这个条目吗") }()
	if !xbridgeWaitText(t, a, tt, "确定要删除这个条目吗") {
		t.Fatalf("对话框没出现：%v", tt.Texts())
	}
	select {
	case v := <-got:
		t.Fatalf("还没回答 Confirm 就返回了 %v", v)
	case <-time.After(50 * time.Millisecond):
	}
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case v := <-got:
		if !v {
			t.Fatal("点了确定，Confirm 却返回 false")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("点了确定，Confirm 还在等")
	}
}

func TestXBridgeStopReleasesWaiters(t *testing.T) {
	a := xpiTestApp(t)
	hook := a.xpiBridge.ui
	got := make(chan bool, 1)
	go func() { got <- hook.Confirm("测试插件", "标题", "等一个回答") }()
	if !xbridgeWaitQueued(t, a) {
		t.Fatal("Confirm 没进队列")
	}
	a.stopXPIBridge()
	select {
	case v := <-got:
		if v {
			t.Fatal("停下之后 Confirm 返回了 true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("停下之后 Confirm 还在等")
	}
	if hook.Confirm("测试插件", "标题", "之后才来") {
		t.Fatal("停下之后新来的 Confirm 返回了 true")
	}
	if v, ok := hook.Prompt("测试插件", "标题", "之后才来", "初值"); ok || v != "" {
		t.Fatalf("停下之后新来的 Prompt 返回 %q %v", v, ok)
	}
}

func TestXBridgePromptReturnsValue(t *testing.T) {
	a := xpiTestApp(t)
	hook := a.xpiBridge.ui
	tt := newV1Tester(t, func() { a.xpiFrame(); a.mainTestView() }, 1240, 780)
	tt.Frame()
	type answer struct {
		value string
		ok    bool
	}
	got := make(chan answer, 1)
	go func() {
		value, ok := hook.Prompt("测试插件", "", "标题留空用插件名", "初值")
		got <- answer{value, ok}
	}()
	if !xbridgeWaitText(t, a, tt, "标题留空用插件名") {
		t.Fatalf("Prompt 没出现：%v", tt.Texts())
	}
	if !tt.HasText("测试插件") {
		t.Fatalf("没拿插件名当标题：%v", tt.Texts())
	}
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case res := <-got:
		if !res.ok || res.value != "初值" {
			t.Fatalf("Prompt 返回 %q %v", res.value, res.ok)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("点了确定，Prompt 还在等")
	}
}

func TestXBridgeSelectionSkippedWhenSignatureStable(t *testing.T) {
	a := xpiTestApp(t)
	tt := newV1Tester(t, func() { a.xpiFrame(); a.mainTestView() }, 1240, 780)
	tt.Frame()
	if !xbridgeWaitSelection(t, a) {
		t.Fatal("选中项没同步过去")
	}
	sel := a.xpiBridge.lastSel
	if sel.LibraryID != 1 {
		t.Fatalf("LibraryID %d", sel.LibraryID)
	}
	if len(sel.ItemIDs) != 0 {
		t.Fatalf("ItemIDs %v", sel.ItemIDs)
	}
	sent := a.xpiBridge.selTries
	tt.Frame()
	time.Sleep(200 * time.Millisecond)
	wp4aSettle(a)
	tt.Frame()
	wp4aSettle(a)
	if a.xpiBridge.selTries != sent {
		t.Fatalf("签名没变却又发了一次：%d -> %d", sent, a.xpiBridge.selTries)
	}
}

func TestXBridgeSelectionFollowsChosenItems(t *testing.T) {
	a := xpiTestApp(t)
	first := xbridgeAddBook(t, a, "第一位")
	second := xbridgeAddBook(t, a, "第二位")
	tt := newV1Tester(t, func() { a.xpiFrame(); a.mainTestView() }, 1240, 780)
	tt.Frame()
	a.lv().chosen.Add(first)
	a.lv().chosen.Add(second)
	tt.Frame()
	if !xbridgeWaitSelection(t, a) {
		t.Fatal("多选没同步过去")
	}
	sel := a.xpiBridge.lastSel
	if len(sel.ItemIDs) != 2 {
		t.Fatalf("ItemIDs %v", sel.ItemIDs)
	}
	seen := map[int64]bool{sel.ItemIDs[0]: true, sel.ItemIDs[1]: true}
	if !seen[first] || !seen[second] {
		t.Fatalf("ItemIDs %v", sel.ItemIDs)
	}
	if sel.CollectionID != 0 || sel.ReaderItemID != 0 {
		t.Fatalf("selection %+v", sel)
	}
}

func TestXBridgeStampEventsClassify(t *testing.T) {
	prev := map[int64]store.ItemStamp{
		1: {Modified: "a", Version: 1},
		2: {Modified: "b", Version: 1},
		3: {Modified: "c", Version: 1},
		4: {Modified: "d", Version: 1},
		5: {Modified: "e", Version: 1, Deleted: true},
	}
	next := map[int64]store.ItemStamp{
		1: {Modified: "a", Version: 1},
		2: {Modified: "b2", Version: 2},
		3: {Modified: "c", Version: 1, Deleted: true},
		5: {Modified: "e", Version: 1, Deleted: true},
		6: {Modified: "f", Version: 1},
	}
	events := xbridgeStampEvents(prev, next)
	if got := events["add"]; len(got) != 1 || got[0] != 6 {
		t.Fatalf("add %v", got)
	}
	if got := events["modify"]; len(got) != 1 || got[0] != 2 {
		t.Fatalf("modify %v", got)
	}
	if got := events["trash"]; len(got) != 1 || got[0] != 3 {
		t.Fatalf("trash %v", got)
	}
	if got := events["delete"]; len(got) != 1 || got[0] != 4 {
		t.Fatalf("delete %v", got)
	}
}

func TestXBridgeCollectionEventsClassify(t *testing.T) {
	prev := map[int64]string{1: "甲", 2: "乙"}
	next := map[int64]string{2: "乙改", 3: "丙"}
	events := xbridgeCollectionEvents(prev, next)
	if got := events["add"]; len(got) != 1 || got[0] != 3 {
		t.Fatalf("add %v", got)
	}
	if got := events["modify"]; len(got) != 1 || got[0] != 2 {
		t.Fatalf("modify %v", got)
	}
	if got := events["delete"]; len(got) != 1 || got[0] != 1 {
		t.Fatalf("delete %v", got)
	}
}

func xbridgeAddBook(t *testing.T, a *App, title string) int64 {
	t.Helper()
	item := putBook(t, a, title, "Autor", "2001")
	id, err := a.st.ItemIDByKey(1, item.Key)
	if err != nil {
		t.Fatal(err)
	}
	if id == 0 {
		t.Fatalf("没拿到条目 %q 的 id", title)
	}
	return id
}

func TestXBridgeModifyExtraAnnotationColor(t *testing.T) {
	prev := map[int64]store.ItemStamp{
		7: {Modified: "a", Version: 1, Color: "#ffd400"},
		8: {Modified: "b", Version: 1, Color: "#ff6666"},
	}
	next := map[int64]store.ItemStamp{
		7: {Modified: "a", Version: 1, Color: "#5fb236"},
		8: {Modified: "b2", Version: 2, Color: "#ff6666"},
	}
	events := xbridgeStampEvents(prev, next)
	if got := events["modify"]; len(got) != 2 {
		t.Fatalf("modify %v", got)
	}
	extra := xbridgeModifyExtra(prev, next, events["modify"])
	raw, _ := json.Marshal(extra)
	if string(raw) != `{"7":{"changed":{"annotationColor":"#ffd400"}}}` {
		t.Fatalf("extra = %s", raw)
	}
}

func TestXBridgeSkipsStampScanWithoutRunningPlugins(t *testing.T) {
	a := xpiTestApp(t)
	_ = xbridgeAddBook(t, a, "无插件书")
	a.xpiPollChanges()
	a.xpiBridge.mu.Lock()
	hasBase := a.xpiBridge.hasBase
	a.xpiBridge.mu.Unlock()
	if hasBase {
		t.Fatal("xpiPollChanges scanned item/collection stamps even though no XPI plugins are running")
	}
}

