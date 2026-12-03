package aichat

import (
	"strings"
	"unicode/utf8"
)

const DefaultTextBudget = 60000

type Paper struct {
	Title       string
	Authors     string
	Year        string
	Publication string
	Abstract    string
	FullText    string
	Annotations []Annotation
}

type Annotation struct {
	Page    string
	Text    string
	Comment string
}

const annotationBudget = 8000

type Turn struct {
	Role  string
	Text  string
	Quote string
}

const systemPrompt = "你是学术阅读助手，帮读者理解下面这篇文献。回答以文献内容为准，引用原文时标出大概位置；文献里找不到的就直说没写，不要编。用读者提问的语言回答，说人话，先给结论。"

func clip(s string, budget int) (string, bool) {
	s = strings.TrimSpace(s)
	if budget <= 0 || utf8.RuneCountInString(s) <= budget {
		return s, false
	}
	r := []rune(s)
	return string(r[:budget]), true
}

func paperBlock(p Paper, budget int) string {
	var b strings.Builder
	line := func(label, v string) {
		if v = strings.TrimSpace(v); v != "" {
			b.WriteString(label + "：" + v + "\n")
		}
	}
	line("标题", p.Title)
	line("作者", p.Authors)
	line("年份", p.Year)
	line("刊物", p.Publication)
	line("摘要", p.Abstract)
	if text, cut := clip(p.FullText, budget); text != "" {
		b.WriteString("\n正文：\n" + text + "\n")
		if cut {
			b.WriteString("（正文太长，后面截掉了）\n")
		}
	} else {
		b.WriteString("\n（这篇文献还没有可用的正文，只能根据题录信息回答）\n")
	}
	if notes, cut := annotationBlock(p.Annotations, annotationBudget); notes != "" {
		b.WriteString("\n读者的批注：\n" + notes)
		if cut {
			b.WriteString("（批注太多，后面截掉了）\n")
		}
	}
	return b.String()
}

func annotationBlock(as []Annotation, budget int) (string, bool) {
	var b strings.Builder
	used := 0
	for _, a := range as {
		text, comment := strings.TrimSpace(a.Text), strings.TrimSpace(a.Comment)
		if text == "" && comment == "" {
			continue
		}
		line := "-"
		if p := strings.TrimSpace(a.Page); p != "" {
			line += " 第 " + p + " 页"
		}
		if text != "" {
			line += " 「" + strings.Join(strings.Fields(text), " ") + "」"
		}
		if comment != "" {
			line += " 批：" + strings.Join(strings.Fields(comment), " ")
		}
		n := utf8.RuneCountInString(line)
		if used+n > budget {
			return b.String(), true
		}
		used += n
		b.WriteString(line + "\n")
	}
	return b.String(), false
}

func userContent(t Turn) string {
	q := strings.TrimSpace(t.Quote)
	if q == "" {
		return t.Text
	}
	var b strings.Builder
	for _, l := range strings.Split(q, "\n") {
		b.WriteString("> " + l + "\n")
	}
	b.WriteString("\n" + t.Text)
	return b.String()
}

func BuildMessages(p Paper, history []Turn, budget int) []Message {
	if budget == 0 {
		budget = DefaultTextBudget
	}
	msgs := []Message{{Role: "system", Content: systemPrompt + "\n\n" + paperBlock(p, budget)}}
	for _, t := range history {
		switch t.Role {
		case "user":
			msgs = append(msgs, Message{Role: "user", Content: userContent(t)})
		case "assistant":
			if strings.TrimSpace(t.Text) != "" {
				msgs = append(msgs, Message{Role: "assistant", Content: t.Text})
			}
		}
	}
	return msgs
}
