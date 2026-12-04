package store

import (
	"path/filepath"
	"testing"
)

func TestAIConversationRoundTrip(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id, err := s.NewAIConversation(42, "方法部分")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddAIMessage(AIMessage{Conv: id, Role: "user", Text: "样本量多大？", Quote: "n = 120"}); err != nil {
		t.Fatal(err)
	}
	mid, err := s.AddAIMessage(AIMessage{Conv: id, Role: "assistant", Model: "gpt-5.4"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateAIMessageText(mid, "120 人"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddAIMessage(AIMessage{Conv: id, Role: "system"}); err == nil {
		t.Fatal("不该接受 system 角色")
	}
	msgs, err := s.AIMessages(id)
	if err != nil || len(msgs) != 2 || msgs[0].Quote != "n = 120" || msgs[1].Text != "120 人" {
		t.Fatalf("msgs = %+v, %v", msgs, err)
	}
	convs, _ := s.AIConversations(42)
	if len(convs) != 1 || convs[0].Title != "方法部分" || convs[0].Updated < convs[0].Created {
		t.Fatalf("convs = %+v", convs)
	}

	ok, err := s.ImportAIConversation("llm-for-zotero", "7", AIConversation{Item: 42, Created: 1, Updated: 2}, []AIMessage{{Role: "user", Text: "hola", Created: 1}, {Role: "assistant", Text: "buenas", Created: 2}})
	if err != nil || !ok {
		t.Fatalf("import = %v, %v", ok, err)
	}
	again, err := s.ImportAIConversation("llm-for-zotero", "7", AIConversation{Item: 42}, nil)
	if err != nil || again {
		t.Fatalf("重复导入应跳过：%v, %v", again, err)
	}
	if convs, _ := s.AIConversations(42); len(convs) != 2 {
		t.Fatalf("convs = %d", len(convs))
	}
	imported, _ := s.AIConversations(42)
	if err := s.RestoreAIConversation(AIConversation{Item: 42, Source: "llm-for-zotero", SourceKey: "7", Title: "con más"}, []AIMessage{{Role: "user", Text: "hola"}, {Role: "assistant", Text: "buenas"}, {Role: "user", Text: "otra"}}); err != nil {
		t.Fatal(err)
	}
	all, _ := s.AllAIConversations()
	if len(all) != 2 || len(imported) != 2 {
		t.Fatalf("恢复同来源对话要替换不叠加：%d", len(all))
	}
	for _, c := range all {
		if c.Source == "llm-for-zotero" {
			if m, _ := s.AIMessages(c.ID); len(m) != 3 || c.Title != "con más" {
				t.Fatalf("restored = %+v %d", c, len(m))
			}
		}
	}
	if err := s.DeleteAIConversation(id); err != nil {
		t.Fatal(err)
	}
	if msgs, _ := s.AIMessages(id); len(msgs) != 0 {
		t.Fatal("删对话要连消息一起删")
	}
}
