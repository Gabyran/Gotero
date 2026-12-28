package aichat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPaperStillReachesModelWhenServiceDropsSystemPrompt(t *testing.T) {
	paper := Paper{
		Title:       "Droplet Impact on Heated Copper",
		Pages:       []Page{{Label: "7", Text: "rebound time shrinks with surface temperature"}},
		Annotations: []Annotation{{Page: "7", Text: "rebound time", Comment: "核对单位"}},
	}
	msgs := BuildMessagesWithOptions(paper, []Turn{{Role: "user", Text: "这篇主要解决什么问题？"}}, PromptOptions{})
	for _, proto := range []Protocol{ProtocolChat, ProtocolResponses, ProtocolAnthropic} {
		var body map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewDecoder(r.Body).Decode(&body)
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
		}))
		_, err := Stream(context.Background(), srv.Client(), Provider{ID: "p", BaseURL: srv.URL + "/v1", Protocol: proto, Models: []string{"m"}}, "m", msgs, nil)
		srv.Close()
		if err != nil {
			t.Fatalf("%s: %v", proto, err)
		}
		list, ok := body["messages"].([]any)
		if !ok {
			list, _ = body["input"].([]any)
		}
		var kept strings.Builder
		for _, m := range list {
			if m := m.(map[string]any); m["role"] != "system" {
				kept.WriteString(m["content"].(string) + "\n")
			}
		}
		for _, want := range []string{"Droplet Impact on Heated Copper", "[p.7]\nrebound time shrinks with surface temperature", "批：核对单位", "这篇主要解决什么问题？"} {
			if !strings.Contains(kept.String(), want) {
				t.Errorf("%s: 去掉系统提示词后少了 %q，剩下 %q", proto, want, kept.String())
			}
		}
	}
}

func TestPaperIsSentOnceAheadOfTheConversation(t *testing.T) {
	paper := Paper{Title: "Droplet", FullText: "rebound"}
	msgs := BuildMessages(paper, []Turn{
		{Role: "user", Text: "问一"},
		{Role: "assistant", Text: "答一"},
		{Role: "user", Text: "问二"},
	}, 0)
	if len(msgs) != 4 || msgs[1].Role != "user" || !strings.HasSuffix(msgs[1].Content, "问一") || msgs[2].Content != "答一" || msgs[3].Content != "问二" {
		t.Fatalf("msgs = %+v", msgs)
	}
	total := 0
	for _, m := range msgs {
		total += strings.Count(m.Content, "rebound")
	}
	if total != 1 || !strings.Contains(msgs[1].Content, "rebound") {
		t.Fatalf("正文出现 %d 次：%+v", total, msgs)
	}

	msgs = BuildMessages(paper, []Turn{{Role: "assistant", Text: "旧回答"}, {Role: "user", Text: "接着问"}}, 0)
	if len(msgs) != 4 || msgs[1].Role != "user" || !strings.Contains(msgs[1].Content, "rebound") || msgs[2].Content != "旧回答" || msgs[3].Content != "接着问" {
		t.Fatalf("以回答开头的旧对话：%+v", msgs)
	}
}
