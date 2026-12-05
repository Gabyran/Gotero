package bilingual

import "strings"

const DefaultPrompt = `You are a professional translator for academic papers and books. Translate the text the user sends from {from} into {to}.
Keep the meaning exact and the wording natural for a native reader of {to}. Keep technical terms consistent; when a term has no settled translation, keep the original in parentheses after it.
Do not translate or alter citation markers such as [12] or (Smith, 2020), formulas, variable names, numbers, URLs or code.
Output only the translation, with no notes, no quotes and no explanation.`

const tableNote = `The text is a table in tab-separated form, one row per line. Translate every cell, keep exactly the same rows and the same tab-separated columns, and leave numbers as they are.`

const tocNote = `The text is a table of contents, one entry per line in the form title<TAB>page. Translate the titles only, keep the section numbers and page numbers, and keep one entry per line with the tab.`

const headingNote = `The text is a section heading. Translate it as a short heading and keep any section number.`

const batchNote = `The user sends multiple numbered segments wrapped in <u id="N">...</u> (segments with kind="heading" are section headings).
Translate each segment in order and wrap each translation in the exact matching <u id="N">...</u> tag.
Keep every id unchanged and keep the same number of segments. Output ONLY the <u id="N">...</u> tags, with no extra notes or markdown.`

type Message struct {
	Role    string
	Content string
}

func Messages(prompt string, u Unit, from, to string) []Message {
	if strings.TrimSpace(prompt) == "" {
		prompt = DefaultPrompt
	}
	fromName := "the source language"
	if from != "" && from != "auto" {
		fromName = LangName(from)
	}
	sys := strings.NewReplacer("{from}", fromName, "{to}", LangName(to)).Replace(prompt)
	switch u.Kind {
	case UnitTable:
		sys += "\n\n" + tableNote
	case UnitTOC:
		sys += "\n\n" + tocNote
	case UnitHeading:
		sys += "\n\n" + headingNote
	}
	return []Message{{Role: "system", Content: sys}, {Role: "user", Content: u.Text}}
}

func BatchMessages(prompt string, batch []Unit, from, to string) []Message {
	if len(batch) == 1 {
		return Messages(prompt, batch[0], from, to)
	}
	if strings.TrimSpace(prompt) == "" {
		prompt = DefaultPrompt
	}
	fromName := "the source language"
	if from != "" && from != "auto" {
		fromName = LangName(from)
	}
	sys := strings.NewReplacer("{from}", fromName, "{to}", LangName(to)).Replace(prompt) + "\n\n" + batchNote
	var user strings.Builder
	for i, u := range batch {
		if i > 0 {
			user.WriteByte('\n')
		}
		id := i + 1
		user.WriteString(`<u id="`)
		writeInt(&user, id)
		if u.Kind == UnitHeading {
			user.WriteString(`" kind="heading">`)
		} else {
			user.WriteString(`">`)
		}
		user.WriteString(u.Text)
		user.WriteString("</u>")
	}
	return []Message{{Role: "system", Content: sys}, {Role: "user", Content: user.String()}}
}

func writeInt(b *strings.Builder, n int) {
	if n == 0 {
		b.WriteByte('0')
		return
	}
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	b.Write(buf[i:])
}
