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
	Pages       []Page
	Annotations []Annotation
}

type Page struct {
	Label string
	Text  string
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

const systemPrompt = "你是学术阅读助手，帮读者理解他们正在读的这篇文献，文献内容在读者的第一条消息里。回答以文献内容为准，文献里找不到的就直说没写，不要编。用读者提问的语言回答，说人话，先给结论；可以用 Markdown 的小标题、列表、加粗和代码块，大段引用原文用 > 引用块。正文按页标了 [p.页码]，引用或依据某一页时在句末照样写上 [p.页码]，只写正文里出现过的页码。"

const paperIntro = "这是我正在读的文献，后面的问题都是问它：\n\n"

const questionIntro = "\n我的问题：\n\n"

const followUpMarker = "【追问】"

const followUpPrompt = "回答写完后另起一行写「" + followUpMarker + "」，下面三行各写一个读者可能接着问这篇文献的短问题，每个不超过 20 个字，不加编号。"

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
	full := p.FullText
	if len(p.Pages) > 0 {
		full = pagedText(p.Pages)
	}
	if text, cut := clip(full, budget); text != "" {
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

func pagedText(ps []Page) string {
	var b strings.Builder
	for _, pg := range ps {
		t := strings.TrimSpace(pg.Text)
		if t == "" {
			continue
		}
		b.WriteString("[p." + strings.TrimSpace(pg.Label) + "]\n" + t + "\n\n")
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

type PromptOptions struct {
	TextBudget   int
	SystemPrompt string
	Language     string
	NoFollowUps  bool
}

func languageDirective(code string) string {
	switch strings.TrimSpace(code) {
	case "", "auto":
		return ""
	case "zh-CN", "zh", "zh-Hans":
		return "请始终使用简体中文回答。"
	case "zh-TW", "zh-Hant":
		return "請始終使用繁體中文回答。"
	case "en", "en-US", "en-GB":
		return "Always reply in English."
	case "ja", "ja-JP":
		return "常に日本語で回答してください。"
	default:
		return "请使用 " + strings.TrimSpace(code) + " 回答。"
	}
}

func BuildMessages(p Paper, history []Turn, budget int) []Message {
	return BuildMessagesWithOptions(p, history, PromptOptions{TextBudget: budget})
}

func BuildMessagesWithOptions(p Paper, history []Turn, opts PromptOptions) []Message {
	budget := opts.TextBudget
	if budget <= 0 {
		budget = DefaultTextBudget
	}
	var sys strings.Builder
	sys.WriteString(systemPrompt)
	if dir := languageDirective(opts.Language); dir != "" {
		sys.WriteString(dir)
	}
	if !opts.NoFollowUps {
		sys.WriteString(followUpPrompt)
	}
	if extra := strings.TrimSpace(opts.SystemPrompt); extra != "" {
		sys.WriteString("\n\n用户附加要求：\n")
		sys.WriteString(extra)
	}
	intro := paperIntro + paperBlock(p, budget)
	if len(history) > 0 && history[0].Role == "user" {
		intro += questionIntro + userContent(history[0])
		history = history[1:]
	}
	msgs := []Message{{Role: "system", Content: sys.String()}, {Role: "user", Content: intro}}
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

func SplitFollowUps(text string) (string, []string) {
	i := strings.LastIndex(text, followUpMarker)
	if i < 0 {
		if j := strings.LastIndex(text, "【"); j >= 0 && strings.HasPrefix(followUpMarker, text[j:]) {
			return strings.TrimRight(text[:j], " \n"), nil
		}
		return text, nil
	}
	var qs []string
	for _, l := range strings.Split(text[i+len(followUpMarker):], "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-*•0123456789.、） "))
		if l != "" && len(qs) < 3 {
			qs = append(qs, l)
		}
	}
	return strings.TrimRight(text[:i], " \n"), qs
}
