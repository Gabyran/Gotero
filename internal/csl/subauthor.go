package csl

import (
	"strings"
)

func (e *engine) subsequentAuthorRule() string {
	if e.style == nil || e.style.bibliography == nil {
		return ""
	}
	if v := e.style.bibliography.attr("subsequent-author-substitute-rule"); v != "" {
		return v
	}
	return "complete-all"
}

func (e *engine) itemAuthorText(it *item, layout *node, area string) (string, string) {
	c := e.newCtx(it, area)
	rt := joinRT(c.renderKids(layout), "")
	if rt == nil {
		return "", ""
	}
	full := rt.plain()
	c2 := e.newCtx(it, area)
	e.strictNoNames = true
	rest := joinRT(c2.renderKids(layout), "")
	e.strictNoNames = false
	if rest == nil {
		return full, ""
	}
	na := rest.plain()
	if na == "" || full == na {
		return full, ""
	}
	if strings.HasSuffix(full, na) {
		return full, full[:len(full)-len(na)]
	}
	return full, ""
}

func replaceSubtreeText(r *rt, target, repl string) bool {
	if r == nil || target == "" {
		return false
	}
	if r.text != "" {
		return false
	}
	for i, k := range r.kids {
		if k.plain() == target {
			r.kids[i] = &rt{text: repl}
			return true
		}
	}
	for _, k := range r.kids {
		if replaceSubtreeText(k, target, repl) {
			return true
		}
	}
	return false
}

func (e *engine) substituteAuthorText(it *item, author, prevAuthor, rule, substitute string) string {
	if author == "" || author != prevAuthor {
		return author
	}
	switch rule {
	case "complete-each", "partial-each", "partial-first":
		names := it.names["author"]
		if len(names) == 0 {
			for _, v := range []string{"editor", "translator"} {
				if len(it.names[v]) > 0 {
					names = it.names[v]
					break
				}
			}
		}
		if len(names) == 0 {
			return substitute
		}
		if rule == "partial-first" {
			return substitute
		}
		parts := make([]string, len(names))
		for i := range parts {
			parts[i] = substitute
		}
		return strings.Join(parts, ", ")
	}
	return substitute
}

func (e *engine) etAlSuffix(author string) string {
	if e.loc == nil {
		return ""
	}
	term, ok := e.loc.term("et-al", "long", false)
	if !ok || term == "" {
		return ""
	}
	trimmed := strings.TrimRight(author, " .,;:")
	for _, sep := range []string{" ", ", "} {
		suffix := sep + term
		if strings.HasSuffix(trimmed, suffix) {
			return author[len(trimmed)-len(suffix):]
		}
	}
	return ""
}

func (e *engine) applySubsequentAuthor(r *rt, layout *node, it *item, substitute, prevAuthor string) *rt {
	if r == nil || prevAuthor == "" {
		return r
	}
	_, author := e.itemAuthorText(it, layout, "bibliography")
	if author == "" || author != prevAuthor {
		return r
	}
	keep := e.etAlSuffix(author)
	if keep != "" {
		names := strings.TrimRight(author[:len(author)-len(keep)], " .,;:")
		if names != "" && replaceSubtreeText(r, names, substitute) {
			return r
		}
	}
	if rule := e.subsequentAuthorRule(); rule != "" && rule != "complete-all" {
		if repl := e.substituteAuthorText(it, author, prevAuthor, rule, substitute); repl != substitute {
			core0 := strings.TrimRight(author, " .,;:")
			if core0 != "" && replaceSubtreeText(r, core0, repl+keep) {
				return r
			}
		}
	}
	core := strings.TrimRight(author, " .,;:")
	if core != "" {
		if replaceSubtreeText(r, core, substitute+keep) {
			return r
		}
	}
	trimmed := strings.TrimRight(author, " ")
	trailing := author[len(trimmed):]
	if replaceSubtreeText(r, trimmed, substitute+trailing+keep) {
		return r
	}
	if replaceSubtreeText(r, author, substitute+keep) {
		return r
	}
	return r
}
