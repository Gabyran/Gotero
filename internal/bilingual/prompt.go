package bilingual

import "strings"

const DefaultPrompt = `You are a professional translator for academic papers and books. Translate the text the user sends from {from} into {to}.
Keep the meaning exact and the wording natural for a native reader of {to}. Keep technical terms consistent; when a term has no settled translation, keep the original in parentheses after it.
Do not translate or alter citation markers such as [12] or (Smith, 2020), formulas, variable names, numbers, URLs or code.
Output only the translation, with no notes, no quotes and no explanation.`

const tableNote = `The text is a table in tab-separated form, one row per line. Translate every cell, keep exactly the same rows and the same tab-separated columns, and leave numbers as they are.`

const tocNote = `The text is a table of contents, one entry per line in the form title<TAB>page. Translate the titles only, keep the section numbers and page numbers, and keep one entry per line with the tab.`

const headingNote = `The text is a section heading. Translate it as a short heading and keep any section number.`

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
