package wordint

import (
	"strings"
	"testing"
)

type winPropMap map[string]string

func (m winPropMap) Get(name string) (string, bool) {
	v, ok := m[name]
	return v, ok
}

func (m winPropMap) Set(name, value string) error {
	m[name] = value
	return nil
}

func (m winPropMap) Delete(name string) error {
	delete(m, name)
	return nil
}

func TestWinPropChunks(t *testing.T) {
	if got := winPropChunks(""); len(got) != 0 {
		t.Fatalf("空数据不该切块：%v", got)
	}
	long := strings.Repeat("a", winPropChunk*2+7)
	chunks := winPropChunks(long)
	if len(chunks) != 3 {
		t.Fatalf("应切成 3 块，实际 %d", len(chunks))
	}
	if len(chunks[0]) != winPropChunk || len(chunks[1]) != winPropChunk || len(chunks[2]) != 7 {
		t.Fatalf("块长度不对：%d %d %d", len(chunks[0]), len(chunks[1]), len(chunks[2]))
	}
	if strings.Join(chunks, "") != long {
		t.Fatal("拼回去和原文不一致")
	}
}

func TestWinPropChunksCountsRunes(t *testing.T) {
	chunks := winPropChunks(strings.Repeat("文", winPropChunk+1))
	if len(chunks) != 2 {
		t.Fatalf("中文应按字符数切块，实际 %d 块", len(chunks))
	}
	if len([]rune(chunks[0])) != winPropChunk || len([]rune(chunks[1])) != 1 {
		t.Fatalf("中文块长度不对：%d %d", len([]rune(chunks[0])), len([]rune(chunks[1])))
	}
}

func TestWinPropName(t *testing.T) {
	if winPropName("ZOTERO_PREF", 1) != "ZOTERO_PREF_1" {
		t.Fatalf("属性名是 %q", winPropName("ZOTERO_PREF", 1))
	}
}

func TestWinPropWriteRead(t *testing.T) {
	store := winPropMap{}
	data := `{"style":"test"}` + strings.Repeat("x", winPropChunk*2)
	if err := winPropWrite(store, winPropPref, data); err != nil {
		t.Fatal(err)
	}
	if len(store) != 3 {
		t.Fatalf("应写入 3 个属性，实际 %d：%v", len(store), store)
	}
	got, err := winPropRead(store, winPropPref)
	if err != nil {
		t.Fatal(err)
	}
	if got != data {
		t.Fatalf("读回来的数据不完整：%d 字节，应为 %d 字节", len(got), len(data))
	}
}

func TestWinPropWriteShrinks(t *testing.T) {
	store := winPropMap{}
	if err := winPropWrite(store, winPropPref, strings.Repeat("a", winPropChunk*3)); err != nil {
		t.Fatal(err)
	}
	if err := winPropWrite(store, winPropPref, "short"); err != nil {
		t.Fatal(err)
	}
	if len(store) != 1 {
		t.Fatalf("变短后应只剩 1 个属性，实际 %d", len(store))
	}
	if store[winPropName(winPropPref, 1)] != "short" {
		t.Fatalf("第一块内容是 %q", store[winPropName(winPropPref, 1)])
	}
}

func TestWinPropWriteEmptyClears(t *testing.T) {
	store := winPropMap{winPropName(winPropPref, 1): "old", winPropName(winPropPref, 2): "old"}
	if err := winPropWrite(store, winPropPref, ""); err != nil {
		t.Fatal(err)
	}
	if len(store) != 0 {
		t.Fatalf("写空应当清掉所有属性，实际 %v", store)
	}
	got, err := winPropRead(store, winPropPref)
	if err != nil || got != "" {
		t.Fatalf("清掉后读出的是 %q/%v", got, err)
	}
}

func TestWinPropWriteSkipsIdentical(t *testing.T) {
	store := winPropMap{winPropName(winPropPref, 1): "same"}
	counting := &winPropCount{store: store}
	if err := winPropWrite(counting, winPropPref, "same"); err != nil {
		t.Fatal(err)
	}
	if counting.sets != 0 {
		t.Fatalf("内容没变时不该重写，实际写了 %d 次", counting.sets)
	}
}

type winPropCount struct {
	store winPropMap
	sets  int
}

func (c *winPropCount) Get(name string) (string, bool) { return c.store.Get(name) }

func (c *winPropCount) Set(name, value string) error {
	c.sets++
	return c.store.Set(name, value)
}

func (c *winPropCount) Delete(name string) error { return c.store.Delete(name) }

func TestWinPropReadStopsAtGap(t *testing.T) {
	store := winPropMap{
		winPropName(winPropPref, 1): "a",
		winPropName(winPropPref, 3): "c",
	}
	got, err := winPropRead(store, winPropPref)
	if err != nil {
		t.Fatal(err)
	}
	if got != "a" {
		t.Fatalf("缺块时应读到断点为止，实际 %q", got)
	}
}
