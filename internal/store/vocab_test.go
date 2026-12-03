package store

import (
	"testing"
	"time"

	"gotero/internal/termbase"
	"gotero/internal/vocab"
)

func vocabNow() time.Time {
	return time.Date(2026, 11, 10, 9, 30, 0, 0, time.Local)
}

func TestVocabAddListSearchAndFilter(t *testing.T) {
	st, _ := libStore(t)
	book := libItem(t, st, "ITEMVOC01", "book", "雾中的拱门", 0, 1)
	now := vocabNow()

	first, err := st.AddVocab(vocab.Entry{
		Term: "hablábamos", Context: "Hablábamos del mar.", Translation: "我们当时在说海",
		Item: book, AttachmentKey: "ATTAAAAA", Pos: "page:3", PosLabel: "第 4 页",
		Added: vocab.Stamp(now), Due: vocab.Today(now),
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.AddVocab(vocab.Entry{
		Term: "realismo mágico", Context: "El realismo mágico.", Translation: "魔幻现实主义",
		Item: book, AttachmentKey: "ATTAAAAA", Pos: "chapter:2", PosLabel: "第三章",
		Added: vocab.Stamp(now.Add(-time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if first == 0 || second == 0 || first == second {
		t.Fatalf("id %d %d", first, second)
	}

	list, err := st.VocabList(VocabFilter{Mastery: -1})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("生词 %d 条", len(list))
	}
	if list[0].ID != first || list[0].ItemTitle != "雾中的拱门" {
		t.Fatalf("最新的应该排前面：%+v", list[0])
	}
	if list[1].Mastery != vocab.MasteryLearning || list[1].Step != 1 {
		t.Fatalf("第二条 %+v", list[1])
	}

	got, err := st.VocabList(VocabFilter{Mastery: -1, Query: "habl"})
	if err != nil || len(got) != 1 || got[0].ID != first {
		t.Fatalf("搜索 habl：%+v %v", got, err)
	}
	if got, _ := st.VocabList(VocabFilter{Mastery: -1, Query: "魔幻"}); len(got) != 1 || got[0].ID != second {
		t.Fatalf("按译文搜：%+v", got)
	}
	if got, _ := st.VocabList(VocabFilter{Mastery: vocab.MasteryLearning}); len(got) != 1 {
		t.Fatalf("按掌握程度筛：%+v", got)
	}
	if got, _ := st.VocabList(VocabFilter{Mastery: -1, Item: book}); len(got) != 2 {
		t.Fatalf("按条目筛：%+v", got)
	}
	if got, _ := st.VocabList(VocabFilter{Mastery: -1, Item: book + 1}); len(got) != 0 {
		t.Fatalf("别的条目：%+v", got)
	}
	if ok, err := st.VocabHas("HABLÁBAMOS", "ATTAAAAA"); err != nil || !ok {
		t.Fatalf("查重 %v %v", ok, err)
	}
	if ok, _ := st.VocabHas("hablábamos", "OTHER"); ok {
		t.Fatal("别的附件不该算重复")
	}

	items, err := st.VocabItems()
	if err != nil || len(items) != 1 || items[0].ID != book || items[0].Count != 2 {
		t.Fatalf("条目汇总 %+v %v", items, err)
	}
}

func TestVocabReviewLadderInStore(t *testing.T) {
	st, _ := libStore(t)
	now := vocabNow()
	id, err := st.AddVocab(vocab.Entry{Term: "hablar", Added: vocab.Stamp(now), Due: vocab.Today(now)})
	if err != nil {
		t.Fatal(err)
	}
	e, err := st.VocabGet(id)
	if err != nil || e.Step != -1 || e.Mastery != vocab.MasteryNew {
		t.Fatalf("新词 %+v %v", e, err)
	}
	if !vocab.Due(e, now) {
		t.Fatal("新词今天应该可以复习")
	}

	want := []string{"2026-11-11", "2026-11-13", "2026-11-17", "2026-11-24", "2026-12-10"}
	for i, w := range want {
		e, err = st.VocabReview(id, true, now)
		if err != nil {
			t.Fatal(err)
		}
		if e.Due != w {
			t.Fatalf("第 %d 次复习后的日期 %s，想要 %s", i+1, e.Due, w)
		}
		if e.Reviewed == "" {
			t.Fatal("没记复习时间")
		}
	}
	if e.Mastery != vocab.MasteryKnown {
		t.Fatalf("走完了还不是已掌握：%d", e.Mastery)
	}
	e, err = st.VocabReview(id, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if e.Step != -1 || e.Due != "2026-11-11" || e.Mastery != vocab.MasteryLearning {
		t.Fatalf("忘了以后 %+v", e)
	}
}

func TestVocabMasteryEditAndDelete(t *testing.T) {
	st, _ := libStore(t)
	now := vocabNow()
	a, _ := st.AddVocab(vocab.Entry{Term: "uno", Due: vocab.Today(now)})
	b, _ := st.AddVocab(vocab.Entry{Term: "dos", Due: vocab.Today(now)})

	if err := st.VocabSetMastery([]int64{a, b}, vocab.MasteryKnown, now); err != nil {
		t.Fatal(err)
	}
	list, _ := st.VocabList(VocabFilter{Mastery: vocab.MasteryKnown})
	if len(list) != 2 {
		t.Fatalf("批量改掌握程度 %+v", list)
	}
	if err := st.VocabSetMastery([]int64{a}, vocab.MasteryNew, now); err != nil {
		t.Fatal(err)
	}
	e, _ := st.VocabGet(a)
	if e.Mastery != vocab.MasteryNew || e.Step != -1 || e.Reviewed != "" {
		t.Fatalf("改回新词 %+v", e)
	}

	if err := st.VocabSetTranslation(b, "二"); err != nil {
		t.Fatal(err)
	}
	e, _ = st.VocabGet(b)
	if e.Translation != "二" {
		t.Fatalf("改译文 %q", e.Translation)
	}
	e.Term, e.Translation = "dos!", "二！"
	if err := st.VocabUpdate(e); err != nil {
		t.Fatal(err)
	}
	e, _ = st.VocabGet(b)
	if e.Term != "dos!" || e.Translation != "二！" {
		t.Fatalf("整体更新 %+v", e)
	}

	if err := st.VocabDelete([]int64{a}); err != nil {
		t.Fatal(err)
	}
	list, _ = st.VocabList(VocabFilter{Mastery: -1})
	if len(list) != 1 || list[0].ID != b {
		t.Fatalf("删除后 %+v", list)
	}
	if err := st.VocabSetMastery([]int64{b}, 9, now); err == nil {
		t.Fatal("非法的掌握程度应该报错")
	}
}

func TestVocabDueFilter(t *testing.T) {
	st, _ := libStore(t)
	now := vocabNow()
	if _, err := st.AddVocab(vocab.Entry{Term: "hoy", Due: "2026-11-10"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddVocab(vocab.Entry{Term: "manana", Due: "2026-11-11"}); err != nil {
		t.Fatal(err)
	}
	due, err := st.VocabList(VocabFilter{Mastery: -1, DueOnly: true, Now: now})
	if err != nil || len(due) != 1 || due[0].Term != "hoy" {
		t.Fatalf("到期 %+v %v", due, err)
	}
}

func TestTermsCRUDAndImport(t *testing.T) {
	st, _ := libStore(t)
	if list, err := st.Terms(); err != nil || len(list) != 0 {
		t.Fatalf("空表 %+v %v", list, err)
	}
	id, err := st.AddTerm(termbase.Term{Src: "realismo mágico", Dst: "魔幻现实主义", Pair: "es→zh"})
	if err != nil || id == 0 {
		t.Fatalf("添加 %d %v", id, err)
	}
	if _, err := st.AddTerm(termbase.Term{Src: "El Dorado", Dst: "黄金国"}); err != nil {
		t.Fatal(err)
	}
	list, err := st.Terms()
	if err != nil || len(list) != 2 {
		t.Fatalf("列表 %+v %v", list, err)
	}
	if list[0].Src != "El Dorado" {
		t.Fatalf("按原文排序 %+v", list[0])
	}

	list[1].Dst = "魔幻现实"
	list[1].Note = "文学流派"
	if err := st.UpdateTerm(list[1]); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Terms()
	found := false
	for _, term := range got {
		if term.ID == id && term.Dst == "魔幻现实" && term.Note == "文学流派" {
			found = true
		}
	}
	if !found {
		t.Fatalf("更新没生效 %+v", got)
	}

	n, err := st.ImportTerms([]termbase.Term{
		{Src: "REALISMO MÁGICO", Dst: "魔幻现实主义", Pair: "es→zh"},
		{Src: "coronel", Dst: "上校", Pair: "es→zh"},
	})
	if err != nil || n != 2 {
		t.Fatalf("导入 %d %v", n, err)
	}
	got, _ = st.Terms()
	if len(got) != 3 {
		t.Fatalf("导入后 %d 条：%+v", len(got), got)
	}
	for _, term := range got {
		if term.ID == id && term.Dst != "魔幻现实主义" {
			t.Fatalf("同一条应该更新译文 %+v", term)
		}
	}

	if err := st.DeleteTerm(id); err != nil {
		t.Fatal(err)
	}
	got, _ = st.Terms()
	if len(got) != 2 {
		t.Fatalf("删除后 %d 条", len(got))
	}
}
